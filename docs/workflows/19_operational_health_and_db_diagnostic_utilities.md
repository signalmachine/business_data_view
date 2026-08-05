# Workflow 19: Operational Health & Database Diagnostic Utilities

## 1. Metadata & Classification

| Property | Value |
| :--- | :--- |
| **Workflow ID** | `19_operational_health_and_db_diagnostic_utilities` |
| **Title** | Operational Health & Database Diagnostic Utilities |
| **Tier** | **Tier 1** (Operational Health Verification, Database Integrity Scripting) |
| **Primary Category** | Diagnostic & Maintenance Utilities |
| **Last Reviewed Date** | 2026-08-05 |
| **Covered Code Base Tags** | `// workflow: health-diagnostics` |

---

## 2. Intent & Contract

### 2.1 Purpose & Intent
This workflow covers system health monitoring (`GET /health`), frontend system readiness dashboards ([`web/server/src/routes/dashboard/readiness/+page.svelte`](file:///D:/TALLY_PROJECTS/business_data_view/web/server/src/routes/dashboard/readiness/+page.svelte)), and operational diagnostic scripts ([`scripts/`](file:///D:/TALLY_PROJECTS/business_data_view/scripts)) used by engineers to audit database query performance, verify Tally Prime sync stats, inspect raw voucher line imbalances, and validate ledger GUID integrity.

### 2.2 Triggers
- Load balancers or uptime monitors polling `GET /health`.
- User opening System Readiness page on the web dashboard.
- Developer or DBA running diagnostic CLI scripts:
  - `go run scripts/check_tally_stats.go`
  - `go run scripts/check_db_queries.go`
  - `go run scripts/check_voucher_lines.go`
  - `go run scripts/check_ledger_guids.go`

### 2.3 Expected End State
1. Health endpoint returns HTTP 200 `{ "status": "healthy", "database": "connected", "demo_mode": false }`.
2. Diagnostic scripts output tabular database stats (voucher line counts, unbalanced voucher detection, missing GUID references, slow query plans).

---

## 3. Ordered Execution Trace

```mermaid
sequenceDiagram
    autonumber
    participant Client as Uptime Monitor / Web UI / DBA
    participant Server as cmd/server/main.go
    participant HealthHandler as internal/handler/health.go
    participant Script as scripts/check_*.go
    participant DB as PostgreSQL (pgxpool.Pool)

    alt Health Check API Trigger
        Client->>Server: GET /health
        Server->>HealthHandler: HealthCheck(pool)
        HealthHandler->>DB: pool.Ping(ctx)
        DB-->>HealthHandler: Ping Success
        HealthHandler-->>Client: 200 OK JSON { status: "healthy", version: "1.0.0" }
    else DBA Diagnostic CLI Script
        DBA->>Script: go run scripts/check_voucher_lines.go
        Script->>DB: Connect via DATABASE_URL
        Script->>DB: Execute diagnostic aggregation queries (e.g. check sum(debit) != sum(credit))
        DB-->>Script: Return query results
        Script-->>DBA: Render formatted console diagnostic report
    end
```

### 3.1 Step-by-Step Activity Across Files

1. **[`internal/handler/health.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/handler/health.go#L14-L45)**
   - `HealthCheck(pool)`:
     - Performs lightweight database connectivity check using `pool.Ping(ctx)`.
     - Returns server uptime, version string, database connection status, and demo mode flags.

2. **[`web/server/src/routes/dashboard/readiness/+page.svelte`](file:///D:/TALLY_PROJECTS/business_data_view/web/server/src/routes/dashboard/readiness/+page.svelte)**
   - Displays real-time database connection status, API latency, migration version, and Tally Prime connector discovery status.

3. **[`scripts/check_voucher_lines.go`](file:///D:/TALLY_PROJECTS/business_data_view/scripts/check_voucher_lines.go)**
   - Audits double-entry line sums directly against PostgreSQL to verify that trigger `trg_voucher_balance_check_insert` has preserved accounting invariants.

4. **[`scripts/check_tally_stats.go`](file:///D:/TALLY_PROJECTS/business_data_view/scripts/check_tally_stats.go)** & **[`scripts/check_db_queries.go`](file:///D:/TALLY_PROJECTS/business_data_view/scripts/check_db_queries.go)**
   - Aggregates master entity counts per tenant company and analyzes query execution performance.

---

## 4. Data Touched & Relational Schema

### 4.1 PostgreSQL Diagnostic Queries
- Reads `tally.vouchers`, `tally.voucher_lines`, `tally.ledgers`, `tally.companies`, `tally.sync_cursors`.

---

## 5. Transactions, Concurrency & Security

1. **Non-Mutating Diagnostic Queries**:
   - Diagnostic scripts execute read-only `SELECT` queries and MUST NOT modify tenant database state.

---

## 6. Known Weak Points & Edge Cases

1. **Database Downtime During Health Check**:
   - If PostgreSQL pool ping fails, `HealthCheck` returns HTTP 503 Service Unavailable with `database: "disconnected"`.

---

## 7. Tests & Verification

- **Health Handler Unit Tests**: [`internal/handler/handler_test.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/handler/handler_test.go) (`TestHealthCheck_SuccessAndFailure`).

---

## 8. Related Workflows

- **[`03_double_entry_voucher_ingestion.md`](file:///D:/TALLY_PROJECTS/business_data_view/docs/workflows/03_double_entry_voucher_ingestion.md)**: Accounting data integrity audited by diagnostic scripts.
- **[`17_server_startup_migration_and_spa_hosting.md`](file:///D:/TALLY_PROJECTS/business_data_view/docs/workflows/17_server_startup_migration_and_spa_hosting.md)**: Server health endpoint initialized during startup.
