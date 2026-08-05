package main

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"business_data_view/internal/config"
	"business_data_view/internal/tallywire"
	"business_data_view/internal/tallyxml"
	"github.com/kardianos/service"
)

var (
	cloudURL          string
	tallyURL          string
	apiKey            string
	pollInterval      time.Duration
	syncStateMu       sync.RWMutex
	lastActiveCompany string
	lastBooksStart    string = "01-Apr-2024"
	lastCursors       = make(map[string]int64)
)

func getCloudURL() string {
	syncStateMu.RLock()
	defer syncStateMu.RUnlock()
	return cloudURL
}

func getTallyURL() string {
	syncStateMu.RLock()
	defer syncStateMu.RUnlock()
	return tallyURL
}

func getAPIKey() string {
	syncStateMu.RLock()
	defer syncStateMu.RUnlock()
	return apiKey
}


func loadConnectorEnv() {
	if _, err := os.Stat("cmd/tally_connector/.env"); err == nil {
		_ = config.LoadEnv("cmd/tally_connector/.env")
		return
	}
	// If running from repository root, do not fall back to root .env
	if _, err := os.Stat("go.mod"); err == nil {
		return
	}
	// Otherwise (e.g. running directly inside cmd/tally_connector or standalone directory), load local .env
	if _, err := os.Stat(".env"); err == nil {
		_ = config.LoadEnv(".env")
	}
}

func main() {
	loadConnectorEnv()

	var flagCloudURL, flagTallyURL, flagAPIKey string
	flag.StringVar(&flagCloudURL, "cloud-url", os.Getenv("CLOUD_URL"), "Cloud Server Core URL (e.g. http://localhost:8080)")
	flag.StringVar(&flagTallyURL, "tally-url", os.Getenv("TALLY_URL"), "Local Tally Prime XML HTTP URL (e.g. http://localhost:9000)")
	flag.StringVar(&flagAPIKey, "api-key", os.Getenv("CONNECTOR_API_KEY"), "Connector Authentication API Key")
	intervalSec := flag.Int("interval", 300, "Sync polling interval in seconds")
	flag.Parse()

	if flagCloudURL == "" {
		flagCloudURL = "http://localhost:8080"
	}
	if flagTallyURL == "" {
		flagTallyURL = "http://localhost:9000"
	}
	if flagAPIKey == "" {
		log.Fatalf("FATAL: CONNECTOR_API_KEY environment variable or -api-key flag is required to run connector service.")
	}

	syncStateMu.Lock()
	cloudURL = flagCloudURL
	tallyURL = flagTallyURL
	apiKey = flagAPIKey
	pollInterval = time.Duration(*intervalSec) * time.Second
	syncStateMu.Unlock()

	svcConfig := &service.Config{
		Name:        "TallyConnector",
		DisplayName: "Tally Data Sync Service",
		Description: "Stateless ETL courier synchronizing local Tally Prime records with Cloud Core.",
	}

	prg := &program{}
	s, err := service.New(prg, svcConfig)
	if err != nil {
		log.Fatal(err)
	}

	if len(os.Args) > 1 && (os.Args[1] == "install" || os.Args[1] == "uninstall" || os.Args[1] == "start" || os.Args[1] == "stop") {
		err = service.Control(s, os.Args[1])
		if err != nil {
			log.Fatalf("Control error: %v", err)
		}
		return
	}

	log.Println("[Tally Connector]: Starting Desktop Courier Daemon & Local Control Panel...")
	go func() {
		if err := StartControlPanelServer("9090"); err != nil {
			log.Printf("[Control Panel Error]: %v", err)
		}
	}()

	ctx := context.Background()
	startConnectorDaemon(ctx)
}

func startConnectorDaemon(ctx context.Context) {
	ticker := time.NewTicker(pollInterval)
	defer ticker.Stop()

	// Initial sync run on startup
	if err := runSyncCycle(ctx); err != nil {
		handleSyncErrorWithBackoff(ctx, err)
		ticker.Reset(pollInterval)
	}

	for {
		select {
		case <-ctx.Done():
			log.Println("[Tally Connector]: Shutting down daemon...")
			return
		case <-ticker.C:
			if err := runSyncCycle(ctx); err != nil {
				handleSyncErrorWithBackoff(ctx, err)
				ticker.Reset(pollInterval)
			}
		}
	}
}

func getTargetCompanyNames(discovered []tallywire.CompanyEntry) []string {
	if envName := os.Getenv("TALLY_COMPANY_NAME"); envName != "" {
		return []string{envName}
	}
	var names []string
	for _, c := range discovered {
		if c.CurrentlyOpen && c.DisplayName != "" {
			names = append(names, c.DisplayName)
		}
	}
	return names
}

func runSyncCycle(ctx context.Context) error {
	discovered, err := syncCompanies(ctx)
	if err != nil {
		log.Printf("[Sync Cycle Warning]: company discovery failed: %v", err)
	}

	guidByName := make(map[string]string)
	for _, c := range discovered {
		if c.DisplayName != "" && c.TallyGUID != "" {
			guidByName[c.DisplayName] = c.TallyGUID
		}
	}

	companyNames := getTargetCompanyNames(discovered)
	if len(companyNames) == 0 {
		log.Println("[Sync Cycle]: No open companies discovered in Tally Prime. Skipping sync cycle.")
		return nil
	}
	for _, cName := range companyNames {
		cGUID := guidByName[cName]

		syncStateMu.Lock()
		lastActiveCompany = cName
		syncStateMu.Unlock()

		masterTypes := []string{"group", "ledger", "stock_item", "godown"}
		for _, mType := range masterTypes {
			cursor, err := fetchCloudCursor(ctx, mType, cGUID)
			if err != nil {
				log.Printf("[Sync Cycle Warning]: failed to fetch cloud cursor for master %s: %v", mType, err)
				continue
			}
			syncStateMu.Lock()
			lastCursors[mType] = cursor
			syncStateMu.Unlock()

			log.Printf("[Sync Cycle]: Checked master %s cursor watermark AlterID %d for company %q.", mType, cursor, cName)
			if err := syncMaster(ctx, cName, cGUID, mType, cursor); err != nil {
				log.Printf("[Sync Cycle Warning]: failed to sync master %s for company %q: %v", mType, cName, err)
			}
		}

		if vchCursor, err := fetchCloudCursor(ctx, "voucher", cGUID); err == nil {
			syncStateMu.Lock()
			lastCursors["voucher"] = vchCursor
			syncStateMu.Unlock()
		}

		if err := syncVouchers(ctx, cName, cGUID); err != nil {
			log.Printf("[Sync Cycle Error]: voucher sync failed for company %q: %v", cName, err)
			return err
		}

		if err := syncTombstones(ctx, cName, cGUID); err != nil {
			log.Printf("[Sync Cycle Warning]: tombstone deletion sweep failed for company %q: %v", cName, err)
		}
	}

	return nil
}

func syncTombstones(ctx context.Context, companyName, companyGUID string) error {
	now := time.Now()
	currentFY, err := tallyxml.DeriveIndiaFiscalYear(now.Format("2006-01-02"))
	if err != nil {
		currentFY = "FY2027"
	}

	var currFYYear int
	if _, err := fmt.Sscanf(currentFY, "FY%d", &currFYYear); err != nil {
		currFYYear = 2027
	}

	tallyClient := &http.Client{Timeout: 30 * time.Second}
	cloudClient := &http.Client{Timeout: 30 * time.Second}

	// 1. Multi-FY Voucher Tombstone Sweeps (past 5 fiscal years)
	for yr := currFYYear - 4; yr <= currFYYear; yr++ {
		fyStr := fmt.Sprintf("FY%d", yr)
		fromDate := fmt.Sprintf("%d0401", yr-1)
		toDate := fmt.Sprintf("%d0331", yr)

		reqXML, err := tallyxml.BuildVoucherKeysExport(companyName, fromDate, toDate)
		if err != nil {
			log.Printf("[Tombstone Warning]: failed to build voucher keys request for %s: %v", fyStr, err)
			continue
		}

		tReq, err := http.NewRequestWithContext(ctx, "POST", getTallyURL(), bytes.NewBufferString(reqXML))
		if err != nil {
			continue
		}
		tReq.Header.Set("Content-Type", "text/xml")

		resp, err := tallyClient.Do(tReq)
		if err != nil {
			log.Printf("[Tombstone Warning]: failed to query Tally for voucher keys (%s): %v", fyStr, err)
			continue
		}

		body, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil || resp.StatusCode != http.StatusOK {
			continue
		}

		activeGUIDs, err := tallyxml.ParseVoucherKeys(body)
		if err != nil {
			continue
		}

		if err := postTombstonePayload(ctx, cloudClient, companyGUID, "voucher", fyStr, activeGUIDs); err != nil {
			log.Printf("[Tombstone Warning]: failed to post voucher tombstones for %s: %v", fyStr, err)
		}
	}

	// 2. Master Entity Tombstone Sweeps (ledger, stock_item, group, godown)
	masterTypes := []struct {
		recordType string
		collType   string
	}{
		{"ledger", "Ledger"},
		{"stock_item", "StockItem"},
		{"group", "Group"},
		{"godown", "Godown"},
	}

	for _, m := range masterTypes {
		reqXML := tallyxml.BuildTDLEnvelope(companyName, m.collType, 0)
		tReq, err := http.NewRequestWithContext(ctx, "POST", getTallyURL(), bytes.NewBufferString(reqXML))
		if err != nil {
			continue
		}
		tReq.Header.Set("Content-Type", "text/xml")

		resp, err := tallyClient.Do(tReq)
		if err != nil {
			log.Printf("[Tombstone Warning]: failed to query Tally for %s keys: %v", m.recordType, err)
			continue
		}

		body, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil || resp.StatusCode != http.StatusOK {
			continue
		}

		activeGUIDs, err := parseMasterKeys(body, m.collType)
		if err != nil {
			log.Printf("[Tombstone Warning]: failed to parse %s keys: %v", m.recordType, err)
			continue
		}

		if err := postTombstonePayload(ctx, cloudClient, companyGUID, m.recordType, "", activeGUIDs); err != nil {
			log.Printf("[Tombstone Warning]: failed to post %s tombstones: %v", m.recordType, err)
		}
	}

	log.Printf("[Sync Cycle]: Successfully completed multi-year voucher and master entity tombstone sweep for %s.", companyName)
	return nil
}

func postTombstonePayload(ctx context.Context, client *http.Client, companyGUID, recordType, fiscalYear string, activeGUIDs []string) error {
	url := getCloudURL() + "/api/v1/sync/tombstones"
	payload := map[string]any{
		"record_type":  recordType,
		"fiscal_year":  fiscalYear,
		"active_guids": activeGUIDs,
	}
	jsonBytes, err := json.Marshal(payload)
	if err != nil {
		return err
	}

	req, err := http.NewRequestWithContext(ctx, "POST", url, bytes.NewBuffer(jsonBytes))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	if key := getAPIKey(); key != "" {
		req.Header.Set("X-Connector-API-Key", key)
	}
	if companyGUID != "" {
		req.Header.Set("X-Company-GUID", companyGUID)
	}

	cResp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("cloud tombstone ingestion API error: %w", err)
	}
	defer cResp.Body.Close()

	if cResp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(cResp.Body)
		return fmt.Errorf("cloud tombstone API HTTP %d: %s", cResp.StatusCode, string(body))
	}
	return nil
}

func parseMasterKeys(body []byte, collType string) ([]string, error) {
	if err := tallyxml.CheckTallyError(body); err != nil {
		return nil, err
	}
	normalized := tallyxml.NormalizeTallyXML(body)

	type masterItemXML struct {
		GUID     string   `xml:"GUID"`
		Name     string   `xml:"NAME"`
		NameList []string `xml:"NAME.LIST>NAME"`
		LangName []string `xml:"LANGUAGENAME.LIST>NAME.LIST>NAME"`
	}

	var guids []string

	switch collType {
	case "Ledger":
		var env struct {
			Items []masterItemXML `xml:"BODY>DATA>COLLECTION>LEDGER"`
		}
		if err := xml.Unmarshal(normalized, &env); err != nil {
			return nil, fmt.Errorf("failed to parse Ledger keys XML: %w", err)
		}
		for _, item := range env.Items {
			g := extractMasterIdentifier(item.GUID, item.Name, item.NameList, item.LangName)
			if g != "" {
				guids = append(guids, g)
			}
		}
	case "Group":
		var env struct {
			Items []masterItemXML `xml:"BODY>DATA>COLLECTION>GROUP"`
		}
		if err := xml.Unmarshal(normalized, &env); err != nil {
			return nil, fmt.Errorf("failed to parse Group keys XML: %w", err)
		}
		for _, item := range env.Items {
			g := extractMasterIdentifier(item.GUID, item.Name, item.NameList, item.LangName)
			if g != "" {
				guids = append(guids, g)
			}
		}
	case "StockItem":
		var env struct {
			Items []masterItemXML `xml:"BODY>DATA>COLLECTION>STOCKITEM"`
		}
		if err := xml.Unmarshal(normalized, &env); err != nil {
			return nil, fmt.Errorf("failed to parse StockItem keys XML: %w", err)
		}
		for _, item := range env.Items {
			g := extractMasterIdentifier(item.GUID, item.Name, item.NameList, item.LangName)
			if g != "" {
				guids = append(guids, g)
			}
		}
	case "Godown":
		var env struct {
			Items []masterItemXML `xml:"BODY>DATA>COLLECTION>GODOWN"`
		}
		if err := xml.Unmarshal(normalized, &env); err != nil {
			return nil, fmt.Errorf("failed to parse Godown keys XML: %w", err)
		}
		for _, item := range env.Items {
			g := extractMasterIdentifier(item.GUID, item.Name, item.NameList, item.LangName)
			if g != "" {
				guids = append(guids, g)
			}
		}
	default:
		return nil, fmt.Errorf("unsupported collection type for master keys: %s", collType)
	}

	return guids, nil
}

func extractMasterIdentifier(guid, name string, nameList, langName []string) string {
	g := strings.TrimSpace(guid)
	if g != "" {
		return g
	}
	n := strings.TrimSpace(name)
	if n == "" && len(nameList) > 0 {
		n = strings.TrimSpace(nameList[0])
	}
	if n == "" && len(langName) > 0 {
		n = strings.TrimSpace(langName[0])
	}
	return n
}


func syncCompanies(ctx context.Context) ([]tallywire.CompanyEntry, error) {
	reqBytes, err := tallyxml.BuildCompanyDiscoveryExport()
	if err != nil {
		return nil, fmt.Errorf("failed to build company discovery export: %w", err)
	}

	tallyClient := &http.Client{Timeout: 30 * time.Second}
	tReq, err := http.NewRequestWithContext(ctx, "POST", getTallyURL(), bytes.NewBuffer(reqBytes))
	if err != nil {
		return nil, fmt.Errorf("failed to create tally request for company discovery: %w", err)
	}
	tReq.Header.Set("Content-Type", "text/xml")

	resp, err := tallyClient.Do(tReq)
	if err != nil {
		return nil, fmt.Errorf("failed to query local Tally Prime for company discovery at %s: %w", getTallyURL(), err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("tally returned HTTP status %d for company discovery: %s", resp.StatusCode, string(body))
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("failed to read company discovery XML body: %w", err)
	}

	discovered, err := tallyxml.ParseCompanyDiscovery(body)
	if err != nil {
		return nil, fmt.Errorf("failed to parse company discovery XML: %w", err)
	}

	if len(discovered) == 0 {
		log.Println("[Sync Cycle Warning]: No open companies discovered in Tally Prime.")
		return nil, nil
	}

	var entries []tallywire.CompanyEntry
	for _, c := range discovered {
		entries = append(entries, tallywire.CompanyEntry{
			TallyGUID:     c.GUID,
			DisplayName:   c.Name,
			CompanyNumber: c.CompanyNumber,
			GSTIN:         c.GSTIN,
			PAN:           c.PAN,
			CurrentlyOpen: true,
		})
		log.Printf("[Sync Cycle]: Discovered open Tally company %q (GUID: %s, Number: %s, GSTIN: %s, PAN: %s)", c.Name, c.GUID, c.CompanyNumber, c.GSTIN, c.PAN)
	}

	jsonBytes, err := json.Marshal(map[string]any{"companies": entries})
	if err != nil {
		return entries, fmt.Errorf("failed to marshal companies json: %w", err)
	}

	url := getCloudURL() + "/api/v1/masters/companies"
	req, err := http.NewRequestWithContext(ctx, "POST", url, bytes.NewBuffer(jsonBytes))
	if err != nil {
		return entries, err
	}
	req.Header.Set("Content-Type", "application/json")
	if key := getAPIKey(); key != "" {
		req.Header.Set("X-Connector-API-Key", key)
	}

	client := &http.Client{Timeout: 30 * time.Second}
	cResp, err := client.Do(req)
	if err != nil {
		return entries, fmt.Errorf("cloud company ingestion API error: %w", err)
	}
	defer cResp.Body.Close()

	if cResp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(cResp.Body)
		return entries, fmt.Errorf("cloud company ingestion API returned HTTP %d: %s", cResp.StatusCode, string(body))
	}

	log.Printf("[Sync Cycle]: Successfully synced %d open companies to Cloud Core.", len(entries))
	return entries, nil
}


func syncMaster(ctx context.Context, companyName, companyGUID string, mType string, cursor int64) error {
	var tdlType, endpoint string
	switch mType {
	case "group":
		tdlType = "Group"
		endpoint = "/api/v1/masters/groups"
	case "ledger":
		tdlType = "Ledger"
		endpoint = "/api/v1/masters/ledgers"
	case "stock_item":
		tdlType = "StockItem"
		endpoint = "/api/v1/masters/stock-items"
	case "godown":
		tdlType = "Godown"
		endpoint = "/api/v1/masters/godowns"
	default:
		return fmt.Errorf("unknown master type: %s", mType)
	}

	if companyName == "" {
		return fmt.Errorf("cannot sync master %s: company name is empty", mType)
	}

	reqXML := tallyxml.BuildTDLEnvelope(companyName, tdlType, cursor)
	tallyClient := &http.Client{Timeout: 30 * time.Second}
	tReq, err := http.NewRequestWithContext(ctx, "POST", getTallyURL(), bytes.NewBufferString(reqXML))
	if err != nil {
		return fmt.Errorf("failed to create tally request for %s: %w", mType, err)
	}
	tReq.Header.Set("Content-Type", "text/xml")
	resp, err := tallyClient.Do(tReq)
	if err != nil {
		return fmt.Errorf("failed to query local Tally Prime for %s master: %w", mType, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("tally returned HTTP status %d for master %s: %s", resp.StatusCode, mType, string(body))
	}

	xmlDecoder := xml.NewDecoder(tallyxml.NewXMLSanitizingReader(resp.Body))
	var jsonBytes []byte
	switch mType {
	case "ledger":
		type tallyLedgerXML struct {
			GUID       string   `xml:"GUID"`
			Name       string   `xml:"NAME"`
			NameList   []string `xml:"NAME.LIST>NAME"`
			LangName   []string `xml:"LANGUAGENAME.LIST>NAME.LIST>NAME"`
			Parent     string   `xml:"PARENT"`
			AlterID    int64    `xml:"ALTERID"`
			OpeningBal string   `xml:"OPENINGBALANCE"`
			IsBillwise string   `xml:"ISBILLWISE"`
			GSTIN      string   `xml:"PARTYGSTIN"`
			PAN        string   `xml:"INCOMETAXNUMBER"`
			State      string   `xml:"LEDSTATENAME"`
		}
		type envelope struct {
			Ledgers []tallyLedgerXML `xml:"BODY>DATA>COLLECTION>LEDGER"`
		}
		var env envelope
		if err := xmlDecoder.Decode(&env); err != nil {
			return fmt.Errorf("failed to decode tally ledger XML: %w", err)
		}
		var entries []tallywire.LedgerEntry
		for _, l := range env.Ledgers {
			name := strings.TrimSpace(l.Name)
			if name == "" && len(l.NameList) > 0 {
				name = strings.TrimSpace(l.NameList[0])
			}
			if name == "" && len(l.LangName) > 0 {
				name = strings.TrimSpace(l.LangName[0])
			}
			entries = append(entries, tallywire.LedgerEntry{
				TallyGUID:      l.GUID,
				Name:           name,
				ParentGroup:    l.Parent,
				AlterID:        l.AlterID,
				OpeningBalance: l.OpeningBal,
				IsBillwise:     l.IsBillwise == "Yes" || l.IsBillwise == "1",
				GSTIN:          l.GSTIN,
				PAN:            l.PAN,
				State:          strings.TrimSpace(l.State),
				DataSource:     "tally",
			})
		}
		jsonBytes, err = json.Marshal(map[string]any{"ledgers": entries})
		if err != nil {
			return fmt.Errorf("failed to marshal ledgers json: %w", err)
		}
		if len(entries) == 0 {
			log.Printf("[Sync Cycle]: No new ledger entries to sync for %s.", companyName)
			return nil
		}
	case "group":
		type tallyGroupXML struct {
			GUID      string   `xml:"GUID"`
			Name      string   `xml:"NAME"`
			NameList  []string `xml:"NAME.LIST>NAME"`
			LangName  []string `xml:"LANGUAGENAME.LIST>NAME.LIST>NAME"`
			Parent    string   `xml:"PARENT"`
			AlterID   int64    `xml:"ALTERID"`
			IsRevenue string   `xml:"ISREVENUE"`
		}
		type envelope struct {
			Groups []tallyGroupXML `xml:"BODY>DATA>COLLECTION>GROUP"`
		}
		var env envelope
		if err := xmlDecoder.Decode(&env); err != nil {
			return fmt.Errorf("failed to decode tally group XML: %w", err)
		}
		var entries []tallywire.GroupEntry
		for _, g := range env.Groups {
			name := strings.TrimSpace(g.Name)
			if name == "" && len(g.NameList) > 0 {
				name = strings.TrimSpace(g.NameList[0])
			}
			if name == "" && len(g.LangName) > 0 {
				name = strings.TrimSpace(g.LangName[0])
			}
			entries = append(entries, tallywire.GroupEntry{
				TallyGUID: g.GUID,
				Name:      name,
				Parent:    g.Parent,
				AlterID:   g.AlterID,
				IsRevenue: g.IsRevenue == "Yes" || g.IsRevenue == "1",
			})
		}
		jsonBytes, err = json.Marshal(map[string]any{"groups": entries})
		if err != nil {
			return fmt.Errorf("failed to marshal groups json: %w", err)
		}
		if len(entries) == 0 {
			log.Printf("[Sync Cycle]: No new group entries to sync for %s.", companyName)
			return nil
		}
	case "stock_item":
		type tallyStockItemXML struct {
			GUID       string   `xml:"GUID"`
			Name       string   `xml:"NAME"`
			NameList   []string `xml:"NAME.LIST>NAME"`
			LangName   []string `xml:"LANGUAGENAME.LIST>NAME.LIST>NAME"`
			Parent     string   `xml:"PARENT"`
			BaseUnits  string   `xml:"BASEUNITS"`
			AlterID    int64    `xml:"ALTERID"`
			OpeningBal string   `xml:"OPENINGBALANCE"`
			OpeningVal string   `xml:"OPENINGVALUE"`
			ClosingBal string   `xml:"CLOSINGBALANCE"`
			ClosingVal string   `xml:"CLOSINGVALUE"`
		}
		type envelope struct {
			StockItems []tallyStockItemXML `xml:"BODY>DATA>COLLECTION>STOCKITEM"`
		}
		var env envelope
		if err := xmlDecoder.Decode(&env); err != nil {
			return fmt.Errorf("failed to decode tally stock_item XML: %w", err)
		}
		var entries []tallywire.StockItemEntry
		for _, s := range env.StockItems {
			name := strings.TrimSpace(s.Name)
			if name == "" && len(s.NameList) > 0 {
				name = strings.TrimSpace(s.NameList[0])
			}
			if name == "" && len(s.LangName) > 0 {
				name = strings.TrimSpace(s.LangName[0])
			}
			entries = append(entries, tallywire.StockItemEntry{
				TallyGUID:      s.GUID,
				Name:           name,
				ParentGroup:    s.Parent,
				BaseUnits:      s.BaseUnits,
				AlterID:        s.AlterID,
				OpeningBalance: s.OpeningBal,
				OpeningValue:   s.OpeningVal,
				ClosingBalance: s.ClosingBal,
				ClosingValue:   s.ClosingVal,
				DataSource:     "tally",
			})
		}
		jsonBytes, err = json.Marshal(map[string]any{"stock_items": entries})
		if err != nil {
			return fmt.Errorf("failed to marshal stock_items json: %w", err)
		}
		if len(entries) == 0 {
			log.Printf("[Sync Cycle]: No new stock_item entries to sync for %s.", companyName)
			return nil
		}
	case "godown":
		type tallyGodownXML struct {
			GUID    string `xml:"GUID"`
			Name    string `xml:"NAME"`
			Parent  string `xml:"PARENT"`
			AlterID int64  `xml:"ALTERID"`
		}
		type envelope struct {
			Godowns []tallyGodownXML `xml:"BODY>DATA>COLLECTION>GODOWN"`
		}
		var env envelope
		if err := xmlDecoder.Decode(&env); err != nil {
			return fmt.Errorf("failed to decode tally godown XML: %w", err)
		}
		var entries []tallywire.GodownEntry
		for _, g := range env.Godowns {
			entries = append(entries, tallywire.GodownEntry{
				TallyGUID: g.GUID,
				Name:      g.Name,
				Parent:    g.Parent,
				AlterID:   g.AlterID,
			})
		}
		jsonBytes, err = json.Marshal(map[string]any{"godowns": entries})
		if err != nil {
			return fmt.Errorf("failed to marshal godowns json: %w", err)
		}
		if len(entries) == 0 {
			log.Printf("[Sync Cycle]: No new godown entries to sync for %s.", companyName)
			return nil
		}
	}

	url := getCloudURL() + endpoint
	req, err := http.NewRequestWithContext(ctx, "POST", url, bytes.NewBuffer(jsonBytes))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	if key := getAPIKey(); key != "" {
		req.Header.Set("X-Connector-API-Key", key)
	}
	if companyGUID != "" {
		req.Header.Set("X-Company-GUID", companyGUID)
	}

	client := &http.Client{Timeout: 30 * time.Second}
	cResp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("cloud master ingestion API error for %s: %w", mType, err)
	}
	defer cResp.Body.Close()

	if cResp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(cResp.Body)
		return fmt.Errorf("cloud master ingestion API returned HTTP %d for %s: %s", cResp.StatusCode, mType, string(body))
	}

	log.Printf("[Sync Cycle]: Successfully synced master %s for %s to Cloud Core.", mType, companyName)
	return nil
}

func syncVouchers(ctx context.Context, companyName, companyGUID string) error {
	cursor, err := fetchCloudCursor(ctx, "voucher", companyGUID)
	if err != nil {
		return fmt.Errorf("failed to fetch cloud cursor for voucher: %w", err)
	}

	log.Printf("[Sync Cycle]: Starting voucher sync for %s from watermark AlterID %d...", companyName, cursor)

	if companyName == "" {
		return fmt.Errorf("cannot sync vouchers: company name is empty")
	}

	reqXML := tallyxml.BuildTDLEnvelope(companyName, "Voucher", cursor)
	tallyClient := &http.Client{Timeout: 30 * time.Second}
	tReq, err := http.NewRequestWithContext(ctx, "POST", getTallyURL(), bytes.NewBufferString(reqXML))
	if err != nil {
		return fmt.Errorf("failed to create tally request for vouchers: %w", err)
	}
	tReq.Header.Set("Content-Type", "text/xml")
	resp, err := tallyClient.Do(tReq)
	if err != nil {
		return fmt.Errorf("failed to query local Tally Prime at %s: %w", getTallyURL(), err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("tally returned HTTP status %d: %s", resp.StatusCode, string(body))
	}

	const batchSize = 250
	batch := make([]tallywire.VoucherEntry, 0, batchSize)

	flush := func() error {
		if len(batch) == 0 {
			return nil
		}
		if err := postVoucherBatch(ctx, batch, companyGUID); err != nil {
			return err
		}
		log.Printf("[Sync Batch]: Successfully posted batch of %d vouchers to Cloud Core.", len(batch))
		batch = batch[:0]
		return nil
	}

	err = tallyxml.StreamParseVouchers(resp.Body, func(v tallywire.VoucherEntry) error {
		batch = append(batch, v)
		if len(batch) >= batchSize {
			return flush()
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("error streaming XML vouchers: %w", err)
	}

	return flush()
}

func fetchCloudCursor(ctx context.Context, recordType, companyGUID string) (int64, error) {
	url := fmt.Sprintf("%s/api/v1/sync/status?record_type=%s", getCloudURL(), recordType)
	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return 0, err
	}
	if key := getAPIKey(); key != "" {
		req.Header.Set("X-Connector-API-Key", key)
	}
	if companyGUID != "" {
		req.Header.Set("X-Company-GUID", companyGUID)
	}

	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return 0, fmt.Errorf("cloud status endpoint returned HTTP status %d", resp.StatusCode)
	}

	var res struct {
		LastAlterID int64 `json:"last_alter_id"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&res); err != nil {
		return 0, err
	}
	return res.LastAlterID, nil
}

func postVoucherBatch(ctx context.Context, batch []tallywire.VoucherEntry, companyGUID string) error {
	url := fmt.Sprintf("%s/api/v1/vouchers", getCloudURL())
	payload := map[string]any{
		"vouchers": batch,
	}
	jsonBytes, err := json.Marshal(payload)
	if err != nil {
		return err
	}

	req, err := http.NewRequestWithContext(ctx, "POST", url, bytes.NewBuffer(jsonBytes))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	if key := getAPIKey(); key != "" {
		req.Header.Set("X-Connector-API-Key", key)
	}
	if companyGUID != "" {
		req.Header.Set("X-Company-GUID", companyGUID)
	}

	client := &http.Client{Timeout: 30 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("cloud ingestion API returned HTTP %d: %s", resp.StatusCode, string(body))
	}
	return nil
}

func handleSyncErrorWithBackoff(ctx context.Context, err error) {
	log.Printf("[Sync Error]: %v. Retrying with exponential backoff...", err)
	backoff := 5 * time.Second
	maxBackoff := 10 * time.Minute

	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(backoff):
			if err := runSyncCycle(ctx); err == nil {
				log.Println("[Sync Restored]: Connection restored, cycle completed successfully.")
				return
			}
			backoff *= 2
			if backoff > maxBackoff {
				backoff = maxBackoff
			}
			log.Printf("[Sync Retry]: Failed. Next attempt in %v...", backoff)
		}
	}
}
