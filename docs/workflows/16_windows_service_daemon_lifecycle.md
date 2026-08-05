# Workflow 16: Windows Service Daemon & Process Lifecycle

## 1. Metadata & Classification

| Property | Value |
| :--- | :--- |
| **Workflow ID** | `16_windows_service_daemon_lifecycle` |
| **Title** | Windows Service Daemon & Process Lifecycle |
| **Tier** | **Tier 1** (Daemon Process Orchestration, Windows SCM Integration, Automatic Recovery) |
| **Primary Category** | Service Management & Background Daemon |
| **Last Reviewed Date** | 2026-08-05 |
| **Covered Code Base Tags** | `// workflow: windows-service` |

---

## 2. Intent & Contract

### 2.1 Purpose & Intent
This workflow manages the background desktop courier daemon (`tally_connector.exe`) lifecycle as a native Windows Service using [`golang.org/x/sys/windows/svc`](file:///D:/TALLY_PROJECTS/business_data_view/cmd/tally_connector/service.go). It provides CLI management commands (`install`, `remove`, `start`, `stop`, `pause`, `continue`, `status`), handles Windows Service Control Manager (SCM) signals (`svc.Stop`, `svc.Pause`), resolves environment configuration from `%ProgramData%/BusinessDataView` or current executable directory, and orchestrates background sync ticker loops.

### 2.2 Triggers
- Administrator runs CLI management command: `tally_connector.exe service install` / `start` / `stop` / `remove`.
- Windows Operating System boots up or restarts the `TallyConnectorService`.
- SCM sends service control requests (`Stop`, `Pause`, `Continue`).

### 2.3 Expected End State
1. Windows Service registered with SCM as `TallyConnectorService` ("Business Data View Tally Connector Daemon").
2. Service automatically starts on system boot, running background company discovery, master sync, voucher ingestion, and tombstone reconciliation ticker loops.
3. Service handles graceful shutdown signals within 10 seconds without dropping mid-flight HTTP requests to Cloud Core API.

---

## 3. Ordered Execution Trace

```mermaid
sequenceDiagram
    autonumber
    participant Admin as Administrator / OS SCM
    participant Main as cmd/tally_connector/main.go
    participant Service as cmd/tally_connector/service.go
    participant WinSVC as golang.org/x/sys/windows/svc
    participant Ticker as Background Sync Worker Loops

    Admin->>Main: Exec: tally_connector.exe [service start | install | remove]
    Main->>Service: IsWindowsService() check
    
    alt Invoked as Windows Service by SCM
        Main->>WinSVC: svc.Run("TallyConnectorService", &connectorService{})
        WinSVC->>Service: Execute(args, r, changes)
        Service->>Service: Signal SCM: svc.Running
        Service->>Ticker: Launch background sync loops (Discovery, Masters, Vouchers, Tombstones)
        Service->>Main: go StartControlPanelServer("9090")
        
        loop SCM Event Loop
            WinSVC-->>Service: Service Control Event (Stop / Pause / Shutdown)
            alt Stop / Shutdown Signal
                Service->>Service: Signal SCM: svc.StopPending
                Service->>Ticker: Cancel context & wait for inflight sync tasks
                Service->>Service: Signal SCM: svc.Stopped
            end
        end
    else CLI Command Invocation (e.g. service install)
        Main->>Service: ManageService("install" | "remove" | "start" | "stop")
        Service->>WinSVC: mgr.Connect() & mgr.CreateService() / OpenService()
        Service-->>Admin: Console output confirmation ("Service installed successfully")
    end
```

### 3.1 Step-by-Step Activity Across Files

1. **[`cmd/tally_connector/main.go`](file:///D:/TALLY_PROJECTS/business_data_view/cmd/tally_connector/main.go#L40-L115)**
   - `main()` checks if running under Windows SCM via `svc.IsWindowsService()`.
   - If interactive CLI flags match `service <command>`, calls [`ManageService(cmd)`](file:///D:/TALLY_PROJECTS/business_data_view/cmd/tally_connector/service.go#L85-L190).
   - If running as a Windows Service, invokes `svc.Run(ServiceName, &connectorService{})`.

2. **[`cmd/tally_connector/service.go`](file:///D:/TALLY_PROJECTS/business_data_view/cmd/tally_connector/service.go#L20-L84)**
   - `connectorService.Execute(args, r, changes)`:
     - Reports initial state `svc.StartPending` to SCM.
     - Establishes root `context.WithCancel(context.Background())`.
     - Launches embedded control panel UI server via `go StartControlPanelServer(port)`.
     - Spawns background worker goroutines:
       - Company Discovery Ticker (`syncCompanies`)
       - Master Entity Sync Ticker (`syncMasters`)
       - Voucher Ingestion Ticker (`syncVouchers`)
       - Tombstone Sweep Ticker (`syncTombstones`)
     - Reports state `svc.Running` and handles control channel requests (`svc.Stop`, `svc.Shutdown`, `svc.Pause`, `svc.Continue`).

3. **[`cmd/tally_connector/service.go`](file:///D:/TALLY_PROJECTS/business_data_view/cmd/tally_connector/service.go#L85-L190)**
   - `ManageService(action)`:
     - Uses `mgr.Connect()` to interface with Windows Service Control Manager.
     - **`install`**: Installs binary path with `StartType: mgr.StartAutomatic` and `Description: "Automated double-entry sync daemon for Tally Prime"`.
     - **`remove`**: Opens service, calls `s.Delete()`, and unregisters.
     - **`start` / `stop`**: Issues SCM state commands `s.Start()` or `s.Control(svc.Stop)`.

---

## 4. Data Touched & Relational Schema

### 4.1 System & Environment Context
- Windows SCM Database (`HKLM\SYSTEM\CurrentControlSet\Services\TallyConnectorService`).
- Shared memory sync state (`syncStateMu`, `lastActiveCompany`).
- Local `.env` config file located in `%ProgramData%/BusinessDataView/.env` or working dir.

---

## 5. Transactions, Concurrency & Security

1. **Context Cancellation & Graceful Shutdown**:
   - On `svc.Stop` or `svc.Shutdown`, root context cancellation `cancel()` signals all ticker loops to complete their current batch transaction before exit.
2. **Elevated Privilege Check**:
   - Service installation (`service install`) requires Windows Administrator privileges. Fails gracefully with clear error output if executed without administrative elevation.

---

## 6. Known Weak Points & Edge Cases

1. **SCM Timeout Limits**:
   - Windows SCM expects `svc.Running` within 30 seconds of service launch. Pre-flight checks (such as loading `.env`) are executed asynchronously before reporting status to prevent SCM start timeout failures.

---

## 7. Tests & Verification

- **Connector Unit Tests**: [`cmd/tally_connector/connector_test.go`](file:///D:/TALLY_PROJECTS/business_data_view/cmd/tally_connector/connector_test.go).

---

## 8. Related Workflows

- **[`01_company_discovery_and_credential_binding.md`](file:///D:/TALLY_PROJECTS/business_data_view/docs/workflows/01_company_discovery_and_credential_binding.md)**: Executed by background tickers managed by this service.
- **[`15_desktop_control_panel_local_ui.md`](file:///D:/TALLY_PROJECTS/business_data_view/docs/workflows/15_desktop_control_panel_local_ui.md)**: Embedded web UI launched alongside the service daemon.
