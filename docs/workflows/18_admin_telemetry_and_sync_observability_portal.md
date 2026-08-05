# Workflow 18: Admin Telemetry & Sync Observability Portal

## 1. Metadata & Classification

| Property | Value |
| :--- | :--- |
| **Workflow ID** | `18_admin_telemetry_and_sync_observability_portal` |
| **Title** | Admin Telemetry & Sync Observability Portal |
| **Tier** | **Tier 1** (Observability & Sync Run Telemetry, Admin Privilege Enforcement) |
| **Primary Category** | Administration & System Telemetry |
| **Last Reviewed Date** | 2026-08-05 |
| **Covered Code Base Tags** | `// workflow: admin-telemetry` |

---

## 2. Intent & Contract

### 2.1 Purpose & Intent
This workflow provides web portal interfaces and REST endpoints (`GET /api/v1/admin/sync-runs`, `GET /api/v1/admin/system-logs`, `GET /api/v1/admin/companies`) for system administrators (`is_admin = TRUE`) to audit tenant ETL sync run execution history in `tally.sync_runs`, monitor orphaned or failed sync runs, stream server diagnostic logs, and manage tenant company access states.

### 2.2 Triggers
- Admin user opens Admin pages:
  - Sync Runs Telemetry: [`web/server/src/routes/admin/sync-runs/+page.svelte`](file:///D:/TALLY_PROJECTS/business_data_view/web/server/src/routes/admin/sync-runs/+page.svelte).
  - System Logs Streamer: [`web/server/src/routes/admin/system-logs/+page.svelte`](file:///D:/TALLY_PROJECTS/business_data_view/web/server/src/routes/admin/system-logs/+page.svelte).
  - Tenant Companies Manager: [`web/server/src/routes/admin/companies/+page.svelte`](file:///D:/TALLY_PROJECTS/business_data_view/web/server/src/routes/admin/companies/+page.svelte).

### 2.3 Expected End State
1. API handler verifies admin JWT claims (`is_admin = TRUE`). Fails with HTTP 403 Forbidden for non-admin users.
2. Returns paginated sync run history (`status`, `records_processed`, `duration_ms`, `error_detail`).
3. UI renders observability telemetry cards, status badges (`committed`, `running`, `failed`), and failure investigation tracebacks.

---

## 3. Ordered Execution Trace

```mermaid
sequenceDiagram
    autonumber
    participant AdminUI as web/server/src/routes/admin/sync-runs/+page.svelte
    participant API as web/server/src/lib/api.ts
    participant Server as cmd/server/main.go
    participant JWT as internal/auth/jwt_auth.go
    participant Handler as internal/handler/admin.go
    participant DB as PostgreSQL (tally.sync_runs)

    AdminUI->>API: getSyncRuns(page, limit, statusFilter)
    API->>Server: GET /api/v1/admin/sync-runs?page=1&limit=50
    Server->>JWT: JWTAuthMiddleware(secret)
    JWT->>Handler: GetSyncRuns(pool)
    Handler->>Handler: Check context auth.IsAdminKey (is_admin == true)
    alt Non-Admin User
        Handler-->>API: 403 Forbidden { error: "Admin privileges required" }
    else Admin Authorized
        Handler->>DB: SELECT run_id, company_id, sync_type, status, records_processed, error_detail, started_at, finished_at FROM tally.sync_runs ORDER BY started_at DESC LIMIT $1 OFFSET $2
        DB-->>Handler: Return Sync Run Rows
        Handler-->>API: 200 OK JSON { sync_runs: [...], total_count }
        API-->>AdminUI: Populate sync runs data table
    end
```

### 3.1 Step-by-Step Activity Across Files

1. **[`web/server/src/routes/admin/sync-runs/+page.svelte`](file:///D:/TALLY_PROJECTS/business_data_view/web/server/src/routes/admin/sync-runs/+page.svelte)**
   - Initializes context-guarded `$effect` calling `api.admin.syncRuns()`.

2. **[`cmd/server/main.go`](file:///D:/TALLY_PROJECTS/business_data_view/cmd/server/main.go)**
   - Routes request to `handler.GetSyncRuns(pool)`, `handler.GetSystemLogs(pool)`, or `handler.GetAdminCompanies(pool)` wrapped under `jwtAuth`.

3. **[`internal/handler/admin.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/handler/admin.go#L45-L168)**
   - `GetSyncRuns(pool)`:
     - Extracts `isAdmin` flag from request context (`ctx.Value(auth.IsAdminKey)`).
     - Returns HTTP 403 Forbidden if `!isAdmin`.
     - Executes query against `tally.sync_runs` with pagination and status filtering.
     - Scans error details and formats telemetry metrics.

4. **[`internal/handler/admin.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/handler/admin.go#L170-L245)**
   - `GetSystemLogs`: Reads server diagnostic log buffers and streams log entries formatted as JSON.

---

## 4. Data Touched & Relational Schema

### 4.1 PostgreSQL System Tables
- **`tally.sync_runs`**: `run_id` (UUID PK), `company_id`, `sync_type` (`'master'`, `'voucher'`, `'tombstone'`), `status` (`'running'`, `'committed'`, `'failed'`), `records_processed`, `records_failed`, `error_detail`, `started_at`, `finished_at`.
- **`tally.companies`**: Tenant company metadata queried by admin company manager.

---

## 5. Transactions, Concurrency & Security

1. **Admin Authorization Gate**:
   - Every endpoint under `/api/v1/admin/*` MUST enforce explicit `is_admin = TRUE` claim checks.
2. **Sync Run Status Failure Survival (Rule 8)**:
   - Handler updates `tally.sync_runs SET status = 'failed'` directly via `pool.Exec` outside data transaction rollbacks, guaranteeing that observability dashboards reflect accurate failure states.

---

## 6. Known Weak Points & Edge Cases

1. **Orphaned Running Syncs**:
   - If a daemon process crashes abruptly without calling error handlers, `tally.sync_runs` stays in `'running'` status. The admin dashboard flags runs with `started_at < now() - 30 minutes` and `status = 'running'` as stalled.

---

## 7. Tests & Verification

- **Admin Handler Tests**: [`internal/handler/handler_test.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/handler/handler_test.go) (`TestGetSyncRuns_AdminAuthorization`).

---

## 8. Related Workflows

- **[`02_incremental_master_entity_sync.md`](file:///D:/TALLY_PROJECTS/business_data_view/docs/workflows/02_incremental_master_entity_sync.md)** & **[`03_double_entry_voucher_ingestion.md`](file:///D:/TALLY_PROJECTS/business_data_view/docs/workflows/03_double_entry_voucher_ingestion.md)**: Writes telemetry records to `tally.sync_runs` monitored by this portal.
