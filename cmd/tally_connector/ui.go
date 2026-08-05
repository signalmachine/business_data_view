package main

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"time"

	connectorui "business_data_view/web/connector"
)

// LocalStatusResponse represents local connectivity gauges.
type LocalStatusResponse struct {
	TallyConnected  bool   `json:"tally_connected"`
	TallyURL        string `json:"tally_url"`
	CloudAPIOnline  bool   `json:"cloud_api_online"`
	CloudURL        string `json:"cloud_url"`
	ActiveCompany   string `json:"active_company"`
	BooksStartDate  string `json:"books_start_date"`
	LastAlterID     int64  `json:"last_alter_id"`
	ResponseTimeMS int64  `json:"response_time_ms"`
}

// LocalCursorItem represents an AlterID watermark entry.
type LocalCursorItem struct {
	MasterType  string `json:"master_type"`
	LastAlterID int64  `json:"last_alter_id"`
	RecordCount int64  `json:"record_count"`
}

func StartControlPanelServer(addr string) error {
	mux := http.NewServeMux()
	mux.Handle("/", http.FileServer(connectorui.FS()))

	// Local control panel REST API endpoints
	mux.HandleFunc("GET /api/status", handleLocalStatus)
	mux.HandleFunc("GET /api/cursors", handleLocalCursors)
	mux.HandleFunc("POST /api/sync/trigger", handleLocalSyncTrigger)
	mux.HandleFunc("POST /api/tombstones/trigger", handleLocalTombstoneTrigger)
	mux.HandleFunc("POST /api/config", handleLocalConfigSave)
	mux.HandleFunc("GET /api/logs/stream", handleLocalLogStream)

	log.Printf("[Control Panel]: Listening on http://127.0.0.1:%s", addr)
	return http.ListenAndServe("127.0.0.1:"+addr, mux)
}

func handleLocalStatus(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")

	syncStateMu.RLock()
	activeComp := lastActiveCompany
	booksStart := lastBooksStart
	vchAlterID := lastCursors["voucher"]
	syncStateMu.RUnlock()

	client := &http.Client{Timeout: 1500 * time.Millisecond}

	// Probe Tally Prime URL
	tallyConnected := false
	var tallyLatency int64 = 0
	currTallyURL := getTallyURL()
	currCloudURL := getCloudURL()
	currAPIKey := getAPIKey()

	if currTallyURL != "" {
		t0 := time.Now()
		resp, err := client.Get(currTallyURL)
		if err == nil {
			tallyConnected = true
			tallyLatency = time.Since(t0).Milliseconds()
			resp.Body.Close()
		}
	}

	// Probe Cloud API health
	cloudOnline := false
	if currCloudURL != "" {
		req, err := http.NewRequest("GET", currCloudURL+"/api/v1/health", nil)
		if err == nil {
			if currAPIKey != "" {
				req.Header.Set("X-Connector-API-Key", currAPIKey)
			}
			resp, err := client.Do(req)
			if err == nil {
				if resp.StatusCode == http.StatusOK {
					cloudOnline = true
				}
				resp.Body.Close()
			}
		}
	}

	if activeComp == "" && cloudOnline {
		req, err := http.NewRequest("GET", currCloudURL+"/api/v1/sync/status?record_type=voucher", nil)
		if err == nil && currAPIKey != "" {
			req.Header.Set("X-Connector-API-Key", currAPIKey)
			resp, err := client.Do(req)
			if err == nil && resp.StatusCode == http.StatusOK {
				var statusRes struct {
					CompanyID   string `json:"company_id"`
					LastAlterID int64  `json:"last_alter_id"`
				}
				if err := json.NewDecoder(resp.Body).Decode(&statusRes); err == nil {
					if vchAlterID == 0 {
						vchAlterID = statusRes.LastAlterID
					}
				}
				resp.Body.Close()
			}
		}
	}

	json.NewEncoder(w).Encode(LocalStatusResponse{
		TallyConnected:  tallyConnected,
		TallyURL:        currTallyURL,
		CloudAPIOnline:  cloudOnline,
		CloudURL:        currCloudURL,
		ActiveCompany:   activeComp,
		BooksStartDate:  booksStart,
		LastAlterID:     vchAlterID,
		ResponseTimeMS:  tallyLatency,
	})
}

func handleLocalCursors(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")

	syncStateMu.RLock()
	localCursors := make(map[string]int64, len(lastCursors))
	for k, v := range lastCursors {
		localCursors[k] = v
	}
	currCloudURL := cloudURL
	currAPIKey := apiKey
	syncStateMu.RUnlock()

	items := []LocalCursorItem{}
	masterTypes := []string{"group", "ledger", "stock_item", "godown", "voucher"}

	client := &http.Client{Timeout: 3 * time.Second}
	for _, mType := range masterTypes {
		cursorVal := localCursors[mType]
		if cursorVal == 0 && currCloudURL != "" {
			req, err := http.NewRequest("GET", currCloudURL+"/api/v1/sync/status?record_type="+mType, nil)
			if err == nil {
				if currAPIKey != "" {
					req.Header.Set("X-Connector-API-Key", currAPIKey)
				}
				resp, err := client.Do(req)
				if err == nil && resp.StatusCode == http.StatusOK {
					var statusRes struct {
						LastAlterID int64 `json:"last_alter_id"`
					}
					if err := json.NewDecoder(resp.Body).Decode(&statusRes); err == nil {
						cursorVal = statusRes.LastAlterID
					}
					resp.Body.Close()
				}
			}
		}

		items = append(items, LocalCursorItem{
			MasterType:  mType,
			LastAlterID: cursorVal,
			RecordCount: 0,
		})
	}

	json.NewEncoder(w).Encode(items)
}

func handleLocalSyncTrigger(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusNotImplemented)
	json.NewEncoder(w).Encode(map[string]string{
		"error":   "not_implemented",
		"message": "Manual sync trigger is not supported via local control panel UI",
	})
}

func handleLocalTombstoneTrigger(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusNotImplemented)
	json.NewEncoder(w).Encode(map[string]string{
		"error":   "not_implemented",
		"message": "Manual tombstone sweep trigger is not supported via local control panel UI",
	})
}

func handleLocalConfigSave(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	var payload struct {
		CloudURL  string `json:"cloud_url"`
		APIKey    string `json:"api_key"`
		TallyPort string `json:"tally_port"`
	}
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(map[string]string{"error": "Invalid payload"})
		return
	}

	syncStateMu.Lock()
	if payload.CloudURL != "" {
		cloudURL = payload.CloudURL
	}
	if payload.APIKey != "" {
		apiKey = payload.APIKey
	}
	if payload.TallyPort != "" {
		tallyURL = fmt.Sprintf("http://localhost:%s", payload.TallyPort)
	}
	syncStateMu.Unlock()

	json.NewEncoder(w).Encode(map[string]string{"status": "saved", "message": "Configuration updated successfully"})
}

func handleLocalLogStream(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")

	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "Streaming unsupported", http.StatusInternalServerError)
		return
	}

	fmt.Fprintf(w, "data: %s\n\n", `[Daemon]: Polling local Tally Prime XML HTTP endpoint...`)
	flusher.Flush()
}
