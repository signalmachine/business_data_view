//go:build integration
// +build integration

package live_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"business_data_view/migrations"
	"business_data_view/internal/store"
	"business_data_view/internal/tallywire"
	"business_data_view/internal/tallyxml"
	"github.com/cockroachdb/apd/v3"
	"github.com/golang-migrate/migrate/v4"
	_ "github.com/golang-migrate/migrate/v4/database/pgx/v5"
	"github.com/golang-migrate/migrate/v4/source/iofs"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	defaultTallyURL = "http://localhost:9000"
	defaultCloudURL = "http://localhost:8080"
	defaultDBDSN    = "postgres://appuser:Electron167@localhost:5433/datadev"
	testAPIKey      = "test_connector_key_123"
)

func getEnvOrDefault(key, defaultValue string) string {
	if val := os.Getenv(key); val != "" {
		return val
	}
	return defaultValue
}

// TestLiveTally_ComprehensiveSync runs end-to-end integration tests against live Tally Prime and PostgreSQL.
func TestLiveTally_ComprehensiveSync(t *testing.T) {
	if os.Getenv("RUN_LIVE_TALLY") != "true" {
		t.Skip("Skipping live Tally integration tests. Set RUN_LIVE_TALLY=true to execute.")
	}

	tallyURL := getEnvOrDefault("TALLY_URL", defaultTallyURL)
	dbDSN := getEnvOrDefault("TEST_DATABASE_URL", getEnvOrDefault("DATABASE_URL", defaultDBDSN))

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()

	// 1. Probe Tally Prime Availability
	t.Logf("[Probe]: Checking live Tally Prime availability at %s...", tallyURL)
	if !isTallyAvailable(ctx, tallyURL) {
		t.Logf("[Abort]: Live Tally Prime instance is not accessible at %s. Skipping live test.", tallyURL)
		t.Skip("Live Tally Prime not reachable.")
	}

	// 2. Probe PostgreSQL Test Database Availability
	t.Logf("[Probe]: Checking PostgreSQL database availability at %s...", dbDSN)
	pool, err := pgxpool.New(ctx, dbDSN)
	if err != nil {
		t.Logf("[Abort]: Unable to connect to PostgreSQL test database: %v. Skipping live test.", err)
		t.Skip("PostgreSQL database not reachable.")
	}
	defer pool.Close()

	if err := pool.Ping(ctx); err != nil {
		t.Logf("[Abort]: PostgreSQL database ping failed: %v. Skipping live test.", err)
		t.Skip("PostgreSQL database ping failed.")
	}

	t.Log("[Probe]: Both Live Tally Prime and PostgreSQL database are available. Proceeding with sync tests...")

	// 3. Scenario 1: Clean Database Reset & Initial Ingestion
	t.Run("Scenario_1_CleanDatabaseResetAndFullSync", func(t *testing.T) {
		resetDatabaseSchemas(t, pool, dbDSN)

		// Discover open Tally companies
		companies, err := discoverTallyCompanies(ctx, tallyURL)
		if err != nil {
			t.Fatalf("Failed to discover Tally companies: %v", err)
		}
		if len(companies) == 0 {
			t.Fatalf("No open companies found in Tally Prime. Please open a company in Tally Prime.")
		}

		targetCompany := companies[0]
		t.Logf("Testing live sync for company %q (GUID: %s)", targetCompany.Name, targetCompany.GUID)

		// Register company and connector API key in PostgreSQL
		companyID := setupTenantCredentials(t, pool, targetCompany)

		// Run master sync for Groups, Ledgers, Stock Items, Godowns
		syncMasterDirect(t, ctx, pool, tallyURL, targetCompany.Name, companyID, "group")
		syncMasterDirect(t, ctx, pool, tallyURL, targetCompany.Name, companyID, "ledger")
		syncMasterDirect(t, ctx, pool, tallyURL, targetCompany.Name, companyID, "stock_item")
		syncMasterDirect(t, ctx, pool, tallyURL, targetCompany.Name, companyID, "godown")

		// Run voucher sync
		syncedVouchersCount := syncVouchersDirect(t, ctx, pool, tallyURL, targetCompany.Name, companyID)
		t.Logf("Successfully ingested %d vouchers from live Tally.", syncedVouchersCount)
	})

	// 4. Scenario 2: Master & Voucher Count Reconciliation (100% Count Fidelity)
	t.Run("Scenario_2_CountReconciliationFidelity", func(t *testing.T) {
		companies, _ := discoverTallyCompanies(ctx, tallyURL)
		targetCompany := companies[0]
		companyID := getCompanyIDByGUID(t, pool, targetCompany.GUID)

		reconcileMasterCount(t, ctx, pool, tallyURL, targetCompany.Name, companyID, "Group", "groups")
		reconcileMasterCount(t, ctx, pool, tallyURL, targetCompany.Name, companyID, "Ledger", "ledgers")
		reconcileMasterCount(t, ctx, pool, tallyURL, targetCompany.Name, companyID, "StockItem", "stock_items")
		reconcileMasterCount(t, ctx, pool, tallyURL, targetCompany.Name, companyID, "Godown", "godowns")
		reconcileVoucherCount(t, ctx, pool, tallyURL, targetCompany.Name, companyID)
	})

	// 5. Scenario 3: Trial Balance Reconciliation (100% Financial Fidelity)
	t.Run("Scenario_3_TrialBalanceFinancialReconciliation", func(t *testing.T) {
		companies, _ := discoverTallyCompanies(ctx, tallyURL)
		targetCompany := companies[0]
		companyID := getCompanyIDByGUID(t, pool, targetCompany.GUID)

		t.Logf("Reconciling Trial Balance for company %q between Tally Prime and PostgreSQL...", targetCompany.Name)
		tallyTB, err := fetchTallyTrialBalance(ctx, tallyURL, targetCompany.Name)
		if err != nil {
			t.Fatalf("Failed to fetch Trial Balance from Tally Prime: %v", err)
		}

		pgTB, err := fetchPostgresTrialBalance(ctx, pool, companyID)
		if err != nil {
			t.Fatalf("Failed to calculate PostgreSQL Trial Balance: %v", err)
		}

		discrepancies := 0
		apdCtx := apd.BaseContext.WithPrecision(34)
		for ledgerName, tallyBal := range tallyTB {
			if ledgerName == "Profit & Loss A/c" {
				t.Logf("[System Ledger Skipped]: %q closing balance %s is dynamically calculated by Tally.", ledgerName, tallyBal)
				continue
			}
			pgBal, ok := pgTB[ledgerName]
			if !ok {
				pgBal = apd.New(0, 0)
			}

			diff := apd.New(0, 0)
			if _, err := apdCtx.Sub(diff, tallyBal, pgBal); err != nil {
				t.Fatalf("Arithmetic error comparing balances for ledger %s: %v", ledgerName, err)
			}
			diff.Abs(diff)

			// Threshold < 0.01 (zero paisa difference)
			threshold, cond, err := apd.NewFromString("0.01")
			if err != nil || cond.Any() {
				t.Fatalf("failed to parse threshold decimal: err=%v, cond=%v", err, cond)
			}
			if diff.Cmp(threshold) >= 0 {
				t.Errorf("[Trial Balance Mismatch]: Ledger %q | Tally: %s | PostgreSQL: %s | Diff: %s", ledgerName, tallyBal, pgBal, diff)
				discrepancies++
			}
		}

		if discrepancies == 0 {
			t.Logf("SUCCESS: Trial Balance 100%% matched between Tally Prime and PostgreSQL across %d ledgers!", len(tallyTB))
		}
	})

	// 6. Scenario 4: Incremental Sync & Tombstone Sweep Verification
	t.Run("Scenario_4_IncrementalSyncAndTombstones", func(t *testing.T) {
		companies, _ := discoverTallyCompanies(ctx, tallyURL)
		targetCompany := companies[0]
		companyID := getCompanyIDByGUID(t, pool, targetCompany.GUID)

		// Get initial voucher count
		var initialCount int
		_ = pool.QueryRow(ctx, "SELECT COUNT(*) FROM tally.vouchers WHERE company_id = $1 AND NOT is_deleted", companyID).Scan(&initialCount)

		if initialCount > 0 {
			// Delete 3 random vouchers in PostgreSQL to simulate data corruption/deletion
			_, err := pool.Exec(ctx, `
				DELETE FROM tally.vouchers 
				WHERE (company_id, voucher_guid) IN (
					SELECT company_id, voucher_guid FROM tally.vouchers 
					WHERE company_id = $1 AND NOT is_deleted 
					LIMIT 3
				)
			`, companyID)
			if err != nil {
				t.Fatalf("Failed to simulate voucher deletion in PostgreSQL: %v", err)
			}

			var deletedCount int
			_ = pool.QueryRow(ctx, "SELECT COUNT(*) FROM tally.vouchers WHERE company_id = $1 AND NOT is_deleted", companyID).Scan(&deletedCount)
			t.Logf("Simulated deletion: reduced vouchers from %d to %d in PostgreSQL.", initialCount, deletedCount)

			// Reset sync watermark cursor in tally.sync_cursors to 0 to trigger re-sync
			_, _ = pool.Exec(ctx, "DELETE FROM tally.sync_cursors WHERE company_id = $1 AND record_type = 'voucher'", companyID)

			// Re-run voucher sync
			reSynced := syncVouchersDirect(t, ctx, pool, tallyURL, targetCompany.Name, companyID)
			t.Logf("Incremental sync completed. Ingested %d vouchers.", reSynced)

			var restoredCount int
			_ = pool.QueryRow(ctx, "SELECT COUNT(*) FROM tally.vouchers WHERE company_id = $1 AND NOT is_deleted", companyID).Scan(&restoredCount)
			if restoredCount != initialCount {
				t.Errorf("Incremental sync count mismatch: expected %d restored vouchers, got %d", initialCount, restoredCount)
			} else {
				t.Logf("SUCCESS: Incremental sync restored deleted vouchers to 100%% fidelity (%d vouchers).", restoredCount)
			}
		}

		// Run Tombstone Sweep test
		activeKeys, err := fetchActiveTallyVoucherKeys(ctx, tallyURL, targetCompany.Name, "2026-04-01", "2027-03-31")
		if err != nil {
			t.Fatalf("Failed to fetch active voucher keys for tombstone test: %v", err)
		}

		liveGUIDs := make(map[uuid.UUID]struct{}, len(activeKeys))
		for _, rawG := range activeKeys {
			g := store.ResolveUUID("tally", rawG)
			liveGUIDs[g] = struct{}{}
		}

		err = store.WithTenantTx(ctx, pool, companyID, func(tx pgx.Tx) error {
			runToken := uuid.New().String()
			var syncRunID int64
			err := tx.QueryRow(ctx, `
				INSERT INTO tally.sync_runs (run_token, company_id, run_type, fiscal_year, started_at, status)
				VALUES ($1, $2, 'tombstone', 'FY2027', now(), 'running')
				RETURNING id
			`, runToken, companyID).Scan(&syncRunID)
			if err != nil {
				return fmt.Errorf("failed to init sync run: %w", err)
			}

			tombstoned, err := store.ReconcileTombstones(ctx, tx, companyID, "voucher", "FY2027", liveGUIDs, syncRunID)
			if err != nil {
				return err
			}
			t.Logf("Tombstone sweep completed: %d vouchers soft-deleted in PostgreSQL.", tombstoned)

			_, err = tx.Exec(ctx, `
				UPDATE tally.sync_runs
				SET finished_at = now(), status = 'committed', rows_tombstoned = $1
				WHERE id = $2
			`, tombstoned, syncRunID)
			return err
		})
		if err != nil {
			t.Fatalf("Tombstone sweep test failed: %v", err)
		}
	})
}

// --- HELPERS ---

func isTallyAvailable(ctx context.Context, tallyURL string) bool {
	client := &http.Client{Timeout: 3 * time.Second}
	req, err := http.NewRequestWithContext(ctx, "GET", tallyURL, nil)
	if err != nil {
		return false
	}
	resp, err := client.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	return resp.StatusCode == http.StatusOK || resp.StatusCode == http.StatusBadRequest
}

func runMigrations(migratorDSN string) error {
	mDSN := migratorDSN
	if strings.HasPrefix(mDSN, "postgres://") {
		mDSN = "pgx5://" + strings.TrimPrefix(mDSN, "postgres://")
	} else if strings.HasPrefix(mDSN, "postgresql://") {
		mDSN = "pgx5://" + strings.TrimPrefix(mDSN, "postgresql://")
	}
	d, err := iofs.New(migrations.FS, ".")
	if err != nil {
		return fmt.Errorf("failed to create iofs migration source: %w", err)
	}
	m, err := migrate.NewWithSourceInstance("iofs", d, mDSN)
	if err != nil {
		return fmt.Errorf("failed to create migrator instance: %w", err)
	}
	defer m.Close()

	if err := m.Up(); err != nil && err != migrate.ErrNoChange {
		return fmt.Errorf("failed to run database up migrations: %w", err)
	}
	return nil
}

func resetDatabaseSchemas(t *testing.T, pool *pgxpool.Pool, dbDSN string) {
	if err := runMigrations(dbDSN); err != nil {
		t.Fatalf("Failed to run database migrations: %v", err)
	}
	ctx := context.Background()
	_, err := pool.Exec(ctx, `
		TRUNCATE TABLE tally.vouchers CASCADE;
		TRUNCATE TABLE tally.ledgers CASCADE;
		TRUNCATE TABLE tally.groups CASCADE;
		TRUNCATE TABLE tally.stock_items CASCADE;
		TRUNCATE TABLE tally.godowns CASCADE;
		TRUNCATE TABLE tally.companies CASCADE;
		TRUNCATE TABLE tally.sync_cursors CASCADE;
		TRUNCATE TABLE tally.sync_runs CASCADE;
		TRUNCATE TABLE tally.tombstone_log CASCADE;
	`)
	if err != nil {
		t.Fatalf("Failed to reset database tables: %v", err)
	}
	t.Log("[Database]: Migrated and truncated all tables in tally schema.")
}

func discoverTallyCompanies(ctx context.Context, tallyURL string) ([]tallyxml.DiscoveredCompany, error) {
	reqBytes, err := tallyxml.BuildCompanyDiscoveryExport()
	if err != nil {
		return nil, err
	}

	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Post(tallyURL, "text/xml", bytes.NewReader(reqBytes))
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	return tallyxml.ParseCompanyDiscovery(body)
}

func setupTenantCredentials(t *testing.T, pool *pgxpool.Pool, comp tallyxml.DiscoveredCompany) uuid.UUID {
	ctx := context.Background()
	userID := uuid.MustParse("11111111-1111-1111-1111-111111111111")
	companyID := uuid.New()

	_, err := pool.Exec(ctx, `
		INSERT INTO tally.users (id, email, password_hash, full_name)
		VALUES ($1, 'live_test@example.com', 'hash', 'Live Test User')
		ON CONFLICT (id) DO NOTHING
	`, userID)
	if err != nil {
		t.Fatalf("Failed to seed test user: %v", err)
	}

	err = pool.QueryRow(ctx, `
		INSERT INTO tally.companies (company_id, display_name, tally_guid, owner_user_id, gstin, pan)
		VALUES ($1, $2, $3, $4, $5, $6)
		ON CONFLICT (tally_guid) DO UPDATE SET display_name = EXCLUDED.display_name
		RETURNING company_id
	`, companyID, comp.Name, comp.GUID, userID, comp.GSTIN, comp.PAN).Scan(&companyID)
	if err != nil {
		t.Fatalf("Failed to seed company: %v", err)
	}

	hasher := sha256.New()
	hasher.Write([]byte(testAPIKey))
	hashedKey := hex.EncodeToString(hasher.Sum(nil))

	_, err = pool.Exec(ctx, `
		INSERT INTO tally.connector_credentials (hashed_key, company_id, is_active)
		VALUES ($1, $2, TRUE)
		ON CONFLICT (hashed_key) DO UPDATE SET company_id = EXCLUDED.company_id
	`, hashedKey, companyID)
	if err != nil {
		t.Fatalf("Failed to seed connector credentials: %v", err)
	}

	return companyID
}

func getCompanyIDByGUID(t *testing.T, pool *pgxpool.Pool, tallyGUID string) uuid.UUID {
	ctx := context.Background()
	var companyID uuid.UUID
	err := pool.QueryRow(ctx, "SELECT company_id FROM tally.companies WHERE tally_guid = $1", tallyGUID).Scan(&companyID)
	if err != nil {
		t.Fatalf("Failed to find company_id for Tally GUID %s: %v", tallyGUID, err)
	}
	return companyID
}

func syncMasterDirect(t *testing.T, ctx context.Context, pool *pgxpool.Pool, tallyURL, companyName string, companyID uuid.UUID, mType string) {
	reqXML := tallyxml.BuildTDLEnvelope(companyName, getTDLType(mType), 0)
	client := &http.Client{Timeout: 30 * time.Second}
	resp, err := client.Post(tallyURL, "text/xml", strings.NewReader(reqXML))
	if err != nil {
		t.Fatalf("Failed to query Tally for master %s: %v", mType, err)
	}
	defer resp.Body.Close()

	xmlBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("Failed to read XML for master %s: %v", mType, err)
	}
	xmlBytes = tallyxml.NormalizeTallyXML(xmlBytes)

	err = store.WithTenantTx(ctx, pool, companyID, func(tx pgx.Tx) error {
		switch mType {
		case "group":
			type tallyGroupXML struct {
				GUID      string `xml:"GUID"`
				NameAttr  string `xml:"NAME,attr"`
				NameElem  string `xml:"NAME"`
				Parent    string `xml:"PARENT"`
				AlterID   int64  `xml:"ALTERID"`
				IsRevenue string `xml:"ISREVENUE"`
			}
			var env struct {
				Groups []tallyGroupXML `xml:"BODY>DATA>COLLECTION>GROUP"`
			}
			_ = xml.Unmarshal(xmlBytes, &env)
			for _, g := range env.Groups {
				name := strings.TrimSpace(g.NameElem)
				if name == "" {
					name = strings.TrimSpace(g.NameAttr)
				}
				_ = store.IngestGroup(ctx, tx, companyID, tallywire.GroupEntry{
					TallyGUID: g.GUID, Name: name, Parent: g.Parent, AlterID: g.AlterID, IsRevenue: g.IsRevenue == "Yes",
				})
			}
		case "ledger":
			type tallyLedgerXML struct {
				GUID       string `xml:"GUID"`
				NameAttr   string `xml:"NAME,attr"`
				NameElem   string `xml:"NAME"`
				Parent     string `xml:"PARENT"`
				AlterID    int64  `xml:"ALTERID"`
				OpeningBal string `xml:"OPENINGBALANCE"`
				IsBillwise string `xml:"ISBILLWISE"`
				GSTIN      string `xml:"PARTYGSTIN"`
				PAN        string `xml:"INCOMETAXNUMBER"`
			}
			var env struct {
				Ledgers []tallyLedgerXML `xml:"BODY>DATA>COLLECTION>LEDGER"`
			}
			_ = xml.Unmarshal(xmlBytes, &env)
			for _, l := range env.Ledgers {
				name := strings.TrimSpace(l.NameElem)
				if name == "" {
					name = strings.TrimSpace(l.NameAttr)
				}
				_ = store.IngestLedger(ctx, tx, companyID, tallywire.LedgerEntry{
					TallyGUID: l.GUID, Name: name, ParentGroup: l.Parent, AlterID: l.AlterID, OpeningBalance: l.OpeningBal, IsBillwise: l.IsBillwise == "Yes", GSTIN: l.GSTIN, PAN: l.PAN, DataSource: "tally",
				})
			}
		case "stock_item":
			type tallyItemXML struct {
				GUID       string `xml:"GUID"`
				NameAttr   string `xml:"NAME,attr"`
				NameElem   string `xml:"NAME"`
				Parent     string `xml:"PARENT"`
				Units      string `xml:"BASEUNITS"`
				AlterID    int64  `xml:"ALTERID"`
				OpeningBal string `xml:"OPENINGBALANCE"`
				OpeningVal string `xml:"OPENINGVALUE"`
			}
			var env struct {
				Items []tallyItemXML `xml:"BODY>DATA>COLLECTION>STOCKITEM"`
			}
			_ = xml.Unmarshal(xmlBytes, &env)
			for _, i := range env.Items {
				name := strings.TrimSpace(i.NameElem)
				if name == "" {
					name = strings.TrimSpace(i.NameAttr)
				}
				_ = store.IngestStockItem(ctx, tx, companyID, tallywire.StockItemEntry{
					TallyGUID: i.GUID, Name: name, ParentGroup: i.Parent, BaseUnits: i.Units, AlterID: i.AlterID, OpeningBalance: i.OpeningBal, OpeningValue: i.OpeningVal, DataSource: "tally",
				})
			}
		case "godown":
			type tallyGodownXML struct {
				GUID     string `xml:"GUID"`
				NameAttr string `xml:"NAME,attr"`
				NameElem string `xml:"NAME"`
				Parent   string `xml:"PARENT"`
			}
			var env struct {
				Godowns []tallyGodownXML `xml:"BODY>DATA>COLLECTION>GODOWN"`
			}
			_ = xml.Unmarshal(xmlBytes, &env)
			for _, g := range env.Godowns {
				name := strings.TrimSpace(g.NameElem)
				if name == "" {
					name = strings.TrimSpace(g.NameAttr)
				}
				_ = store.IngestGodown(ctx, tx, companyID, tallywire.GodownEntry{
					TallyGUID: g.GUID, Name: name, Parent: g.Parent,
				})
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("Failed to store master %s into PostgreSQL: %v", mType, err)
	}
}

func syncVouchersDirect(t *testing.T, ctx context.Context, pool *pgxpool.Pool, tallyURL, companyName string, companyID uuid.UUID) int {
	reqXML := tallyxml.BuildTDLEnvelope(companyName, "Voucher", 0)
	client := &http.Client{Timeout: 30 * time.Second}
	resp, err := client.Post(tallyURL, "text/xml", strings.NewReader(reqXML))
	if err != nil {
		t.Fatalf("Failed to query vouchers from Tally: %v", err)
	}
	defer resp.Body.Close()

	count := 0
	err = tallyxml.StreamParseVouchers(resp.Body, func(v tallywire.VoucherEntry) error {
		err := store.WithTenantTx(ctx, pool, companyID, func(tx pgx.Tx) error {
			_, err := store.IngestVoucher(ctx, tx, companyID, v)
			return err
		})
		if err == nil {
			count++
		}
		return nil
	})
	if err != nil {
		t.Fatalf("Failed to stream parse vouchers: %v", err)
	}
	return count
}

func getTDLType(mType string) string {
	switch mType {
	case "group":
		return "Group"
	case "ledger":
		return "Ledger"
	case "stock_item":
		return "StockItem"
	case "godown":
		return "Godown"
	default:
		return "Voucher"
	}
}

func reconcileMasterCount(t *testing.T, ctx context.Context, pool *pgxpool.Pool, tallyURL, companyName string, companyID uuid.UUID, collectionType, tableName string) {
	reqXML := fmt.Sprintf(`<ENVELOPE><HEADER><VERSION>1</VERSION><TALLYREQUEST>Export</TALLYREQUEST><TYPE>Collection</TYPE><ID>Count_%s</ID></HEADER><BODY><DESC><STATICVARIABLES><SVCURRENTCOMPANY>%s</SVCURRENTCOMPANY><SVEXPORTFORMAT>$$SysName:XML</SVEXPORTFORMAT></STATICVARIABLES><TDL><TDLMESSAGE><COLLECTION NAME="Count_%s"><TYPE>%s</TYPE><FETCH>Name</FETCH></COLLECTION></TDLMESSAGE></TDL></DESC></BODY></ENVELOPE>`, collectionType, companyName, collectionType, collectionType)
	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Post(tallyURL, "text/xml", strings.NewReader(reqXML))
	if err != nil {
		t.Fatalf("Failed to fetch %s count from Tally: %v", collectionType, err)
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(resp.Body)
	normalized := tallyxml.NormalizeTallyXML(body)

	var env struct {
		Groups []struct {
			Name string `xml:"NAME"`
		} `xml:"BODY>DATA>COLLECTION>GROUP"`
		Ledgers []struct {
			Name string `xml:"NAME"`
		} `xml:"BODY>DATA>COLLECTION>LEDGER"`
		Items []struct {
			Name string `xml:"NAME"`
		} `xml:"BODY>DATA>COLLECTION>STOCKITEM"`
		Godowns []struct {
			Name string `xml:"NAME"`
		} `xml:"BODY>DATA>COLLECTION>GODOWN"`
	}
	_ = xml.Unmarshal(normalized, &env)
	tallyCount := len(env.Groups) + len(env.Ledgers) + len(env.Items) + len(env.Godowns)

	var pgCount int
	_ = pool.QueryRow(ctx, fmt.Sprintf("SELECT COUNT(*) FROM tally.%s WHERE company_id = $1 AND NOT is_deleted", tableName), companyID).Scan(&pgCount)

	t.Logf("[%s Count Reconciliation]: Tally Prime = %d | PostgreSQL = %d", collectionType, tallyCount, pgCount)
	if tallyCount != pgCount {
		t.Errorf("Count Mismatch for %s: Tally has %d records, PostgreSQL has %d records", collectionType, tallyCount, pgCount)
	}
}

func reconcileVoucherCount(t *testing.T, ctx context.Context, pool *pgxpool.Pool, tallyURL, companyName string, companyID uuid.UUID) {
	reqXML := fmt.Sprintf(`<ENVELOPE><HEADER><VERSION>1</VERSION><TALLYREQUEST>Export</TALLYREQUEST><TYPE>Collection</TYPE><ID>Count_Voucher</ID></HEADER><BODY><DESC><STATICVARIABLES><SVCURRENTCOMPANY>%s</SVCURRENTCOMPANY><SVEXPORTFORMAT>$$SysName:XML</SVEXPORTFORMAT></STATICVARIABLES><TDL><TDLMESSAGE><COLLECTION NAME="Count_Voucher"><TYPE>Voucher</TYPE><FETCH>Guid</FETCH></COLLECTION></TDLMESSAGE></TDL></DESC></BODY></ENVELOPE>`, companyName)
	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Post(tallyURL, "text/xml", strings.NewReader(reqXML))
	if err != nil {
		t.Fatalf("Failed to fetch voucher count from Tally: %v", err)
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(resp.Body)
	normalized := tallyxml.NormalizeTallyXML(body)

	var env struct {
		Vouchers []struct {
			GUID string `xml:"GUID"`
		} `xml:"BODY>DATA>COLLECTION>VOUCHER"`
	}
	_ = xml.Unmarshal(normalized, &env)
	tallyCount := 0
	for _, v := range env.Vouchers {
		if strings.TrimSpace(v.GUID) != "" {
			tallyCount++
		}
	}

	var pgCount int
	_ = pool.QueryRow(ctx, "SELECT COUNT(*) FROM tally.vouchers WHERE company_id = $1 AND NOT is_deleted", companyID).Scan(&pgCount)

	t.Logf("[Voucher Count Reconciliation]: Tally Prime = %d | PostgreSQL = %d", tallyCount, pgCount)
	if tallyCount != pgCount {
		t.Errorf("Voucher Count Mismatch: Tally Prime has %d vouchers, PostgreSQL has %d vouchers", tallyCount, pgCount)
	}
}

func fetchTallyTrialBalance(ctx context.Context, tallyURL, companyName string) (map[string]*apd.Decimal, error) {
	reqXML := fmt.Sprintf(`<ENVELOPE><HEADER><VERSION>1</VERSION><TALLYREQUEST>Export</TALLYREQUEST><TYPE>Collection</TYPE><ID>TB_Export</ID></HEADER><BODY><DESC><STATICVARIABLES><SVCURRENTCOMPANY>%s</SVCURRENTCOMPANY><SVEXPORTFORMAT>$$SysName:XML</SVEXPORTFORMAT></STATICVARIABLES><TDL><TDLMESSAGE><COLLECTION NAME="TB_Export"><TYPE>Ledger</TYPE><FETCH>Name</FETCH><FETCH>ClosingBalance</FETCH></COLLECTION></TDLMESSAGE></TDL></DESC></BODY></ENVELOPE>`, companyName)
	client := &http.Client{Timeout: 15 * time.Second}
	resp, err := client.Post(tallyURL, "text/xml", strings.NewReader(reqXML))
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	normalized := tallyxml.NormalizeTallyXML(body)

	type ledgerXML struct {
		NameAttr       string `xml:"NAME,attr"`
		NameElement    string `xml:"NAME"`
		ClosingBalance string `xml:"CLOSINGBALANCE"`
	}
	var env struct {
		Ledgers []ledgerXML `xml:"BODY>DATA>COLLECTION>LEDGER"`
	}
	if err := xml.Unmarshal(normalized, &env); err != nil {
		return nil, err
	}

	result := make(map[string]*apd.Decimal)
	for _, l := range env.Ledgers {
		name := strings.TrimSpace(l.NameElement)
		if name == "" {
			name = strings.TrimSpace(l.NameAttr)
		}
		if name == "" {
			continue
		}
		balStr, err := tallyxml.ParseTallyOpeningOrClosingBalance(l.ClosingBalance)
		if err != nil {
			continue
		}
		d, cond, err := apd.NewFromString(balStr)
		if err != nil || cond.Any() {
			continue
		}
		result[name] = d
	}
	return result, nil
}

func fetchPostgresTrialBalance(ctx context.Context, pool *pgxpool.Pool, companyID uuid.UUID) (map[string]*apd.Decimal, error) {
	rows, err := pool.Query(ctx, `
		SELECT 
			l.name,
			l.opening_balance::text,
			COALESCE(SUM(CASE WHEN vl.side = 'debit' THEN vl.amount ELSE 0 END), 0)::text AS total_debit,
			COALESCE(SUM(CASE WHEN vl.side = 'credit' THEN vl.amount ELSE 0 END), 0)::text AS total_credit
		FROM tally.ledgers l
		LEFT JOIN tally.voucher_lines vl ON l.company_id = vl.company_id AND (l.ledger_guid = vl.ledger_guid OR l.name = vl.ledger_name)
		LEFT JOIN tally.vouchers v ON vl.company_id = v.company_id AND vl.voucher_guid = v.voucher_guid AND NOT v.is_deleted AND NOT v.is_cancelled AND NOT v.is_optional
		WHERE l.company_id = $1 AND NOT l.is_deleted
		GROUP BY l.company_id, l.ledger_guid, l.name, l.opening_balance
	`, companyID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	result := make(map[string]*apd.Decimal)
	apdCtx := apd.BaseContext.WithPrecision(34)

	for rows.Next() {
		var name, opBalStr, debStr, credStr string
		if err := rows.Scan(&name, &opBalStr, &debStr, &credStr); err != nil {
			return nil, err
		}

		opBal, cond1, err1 := apd.NewFromString(opBalStr)
		if err1 != nil || cond1.Any() {
			return nil, fmt.Errorf("invalid opening_balance decimal for ledger %s: %v", name, err1)
		}
		totalDebit, cond2, err2 := apd.NewFromString(debStr)
		if err2 != nil || cond2.Any() {
			return nil, fmt.Errorf("invalid total_debit decimal for ledger %s: %v", name, err2)
		}
		totalCredit, cond3, err3 := apd.NewFromString(credStr)
		if err3 != nil || cond3.Any() {
			return nil, fmt.Errorf("invalid total_credit decimal for ledger %s: %v", name, err3)
		}

		// Closing = Opening + Debit - Credit
		closing := apd.New(0, 0)
		if cond, err := apdCtx.Add(closing, opBal, totalDebit); err != nil || cond.Any() {
			return nil, fmt.Errorf("arithmetic error adding debit balance for %s: %v", name, err)
		}
		if cond, err := apdCtx.Sub(closing, closing, totalCredit); err != nil || cond.Any() {
			return nil, fmt.Errorf("arithmetic error subtracting credit balance for %s: %v", name, err)
		}

		result[name] = closing
	}
	return result, nil
}

func fetchActiveTallyVoucherKeys(ctx context.Context, tallyURL, companyName, fromDate, toDate string) ([]string, error) {
	reqBytes, err := tallyxml.BuildVoucherKeysExport(companyName, fromDate, toDate)
	if err != nil {
		return nil, err
	}

	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Post(tallyURL, "text/xml", strings.NewReader(reqBytes))
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	return tallyxml.ParseVoucherKeys(body)
}
