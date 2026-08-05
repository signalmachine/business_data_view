# Workflow 15: Desktop Control Panel Local UI

## 1. Metadata & Classification

| Property | Value |
| :--- | :--- |
| **Workflow ID** | `15_desktop_control_panel_local_ui` |
| **Title** | Desktop Control Panel Local UI |
| **Tier** | **Tier 1** (Local Embedded Desktop Dashboard, Thread-Safe Concurrency `sync.RWMutex`, Dual-Frontend Auth Separation) |
| **Primary Category** | Desktop ETL UI & Local Daemon |
| **Last Reviewed Date** | 2026-08-05 |
| **Covered Code Base Tags** | `// workflow: desktop-ui` |

---

## 2. Intent & Contract

### 2.1 Purpose & Intent
This workflow serves an embedded local web dashboard (`http://localhost:9090`) on the user's desktop machine for monitoring courier daemon sync status, viewing Tally Prime connection health, checking `alter_id` sync watermarks, streaming local logs via Server-Sent Events (`/api/logs`), and updating local configuration parameters (Tally port, Cloud API URL, Connector API key).

### 2.2 Triggers
- Desktop courier daemon startup ([`cmd/tally_connector/main.go`](file:///D:/TALLY_PROJECTS/business_data_view/cmd/tally_connector/main.go)).
- User opens `http://localhost:9090` in browser.

### 2.3 Expected End State
1. Embedded Vite SPA served from Go binary via `connectorui.FS()`.
2. REST endpoints (`/api/status`, `/api/cursors`, `/api/config`, `/api/logs`) serve status safely under `syncStateMu` `sync.RWMutex`.
3. Configuration updates persist to local `.env` configuration.

---

## 3. Ordered Execution Trace

```mermaid
sequenceDiagram
    autonumber
    participant User as Desktop User (Browser localhost:9090)
    participant UI as web/connector/src/App.svelte
    participant API as web/connector/src/lib/connector_api.ts
    participant Daemon as cmd/tally_connector/main.go
    participant UIServer as cmd/tally_connector/ui.go
    participant Mutex as syncStateMu (sync.RWMutex)

    Daemon->>UIServer: go StartControlPanelServer("9090")
    UIServer->>UIServer: Mount routes & serve embedded SPA (connectorui.FS)
    
    User->>UI: Visit http://localhost:9090
    UI->>API: fetchConnectorStatus() & fetchCursors()
    API->>UIServer: GET /api/status & GET /api/cursors
    UIServer->>Mutex: syncStateMu.RLock()
    Mutex-->>UIServer: Read-lock granted
    UIServer->>UIServer: Read lastActiveCompany, lastCursors, pollInterval
    UIServer->>Mutex: syncStateMu.RUnlock()
    UIServer-->>API: 200 OK JSON { company, tally_status, cloud_status, cursors }
    API-->>UI: Render status cards & watermark metrics
    
    opt User Updates Config
        User->>UI: Save Tally Port / Cloud API Key
        UI->>API: saveConfig(payload)
        API->>UIServer: POST /api/config
        UIServer->>UIServer: http.MaxBytesReader(1MB)
        UIServer->>Mutex: syncStateMu.Lock()
        UIServer->>Daemon: Update shared configuration variables
        UIServer->>Mutex: syncStateMu.Unlock()
        UIServer-->>API: 200 OK { status: "saved" }
    end
```

### 3.1 Step-by-Step Activity Across Files

1. **[`cmd/tally_connector/main.go`](file:///D:/TALLY_PROJECTS/business_data_view/cmd/tally_connector/main.go)**
   - Daemon main routine launches `go StartControlPanelServer("9090")`.

2. **[`cmd/tally_connector/ui.go`](file:///D:/TALLY_PROJECTS/business_data_view/cmd/tally_connector/ui.go#L32-L46)**
   - `StartControlPanelServer(addr)` mounts HTTP routes:
     - `GET /api/status` -> `handleLocalStatus` (`ui.go:48-124`)
     - `GET /api/cursors` -> `handleLocalCursors` (`ui.go:126-167`)
     - `POST /api/config` -> `handleLocalConfigSave` (`ui.go:189-215`)
     - `GET /api/logs` -> `handleLocalLogStream` (`ui.go:216-229`, Server-Sent Events)
     - `GET /` -> Embedded Vite SPA assets.

3. **[`cmd/tally_connector/ui.go`](file:///D:/TALLY_PROJECTS/business_data_view/cmd/tally_connector/ui.go#L48-L211)**
   - **Thread-Safe Shared State Access (Rule 23)**:
     - `handleLocalStatus` & `handleLocalCursors` acquire read-lock `syncStateMu.RLock()` / `defer syncStateMu.RUnlock()` before reading package-level variables (`lastActiveCompany`, `lastCursors`, `tallyURL`).
     - `handleLocalConfigSave` acquires write-lock `syncStateMu.Lock()` / `defer syncStateMu.Unlock()` when mutating configuration parameters.

4. **[`web/connector/src/App.svelte`](file:///D:/TALLY_PROJECTS/business_data_view/web/connector/src/App.svelte#L40-L57)** & **[`connector_api.ts`](file:///D:/TALLY_PROJECTS/business_data_view/web/connector/src/lib/connector_api.ts#L1-L60)**
   - **Dual-Frontend Auth Separation (Rule 26)**:
     - The desktop control panel SPA Auth model is completely separate from the Server SvelteKit SPA JWT auth model.
     - `connector_api.ts` communicates exclusively with local daemon endpoints (`/api/status`, `/api/cursors`) using the 64-character Connector API key, never importing JWT authorization logic.

---

## 4. Data Touched & Relational Schema

### 4.1 Memory & Configuration Context
- Mutex-guarded in-memory sync state (`syncStateMu`, `lastCursors`, `lastActiveCompany`).
- Local `.env` daemon configuration file.

---

## 5. Transactions, Concurrency & Security

1. **Mandatory Race Detector Compliance & Complete Mutex Coverage (Rule 23)**:
   - All shared mutable package-level variables (`lastActiveCompany`, `lastCursors`, `cloudURL`, `apiKey`, `tallyURL`) accessed concurrently between the HTTP server goroutine and the background sync ticker goroutine MUST be guarded by `syncStateMu`.
2. **Dual-Frontend Separation (Rule 26)**:
   - Connector SPA (`web/connector`) and Server SPA (`web/server`) are separate builds with distinct authentication models.

---

## 6. Known Weak Points & Edge Cases

1. **Port 9090 Conflict**:
   - If port 9090 is in use, `StartControlPanelServer` logs a bind error. Port can be customized via environment variable `CONTROL_PANEL_PORT`.

---

## 7. Tests & Verification

- **Connector Daemon Unit Tests**: [`cmd/tally_connector/connector_test.go`](file:///D:/TALLY_PROJECTS/business_data_view/cmd/tally_connector/connector_test.go) (`TestGetTargetCompanyNames_EnvOverride`, `TestParseMasterKeys_Ledger`).

---

## 8. Related Workflows

- **[`01_company_discovery_and_credential_binding.md`](file:///D:/TALLY_PROJECTS/business_data_view/docs/workflows/01_company_discovery_and_credential_binding.md)**: Displays active discovered company status on this control panel dashboard.
- **[`02_incremental_master_entity_sync.md`](file:///D:/TALLY_PROJECTS/business_data_view/docs/workflows/02_incremental_master_entity_sync.md)** & **[`03_double_entry_voucher_ingestion.md`](file:///D:/TALLY_PROJECTS/business_data_view/docs/workflows/03_double_entry_voucher_ingestion.md)**: Displays real-time cursor watermarks and sync status managed by those ETL routines.
