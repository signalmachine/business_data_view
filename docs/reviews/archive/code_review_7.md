# Comprehensive End-to-End System & Workspace Rules Audit Report

**Date:** August 1, 2026  
**Status:** Remediations Applied & Fully Verified (100% Resolved)  
**Scope:** PostgreSQL RLS & Schema Migrations, Go Backend APIs & Ingestion Pipelines, Svelte 5 / Vite SPA Frontends, Local Control Panel, REPL Diagnostics, and Concurrency Controls.

---

## Executive Summary

A comprehensive, end-to-end audit of the **Business Data View** codebase (`D:/TALLY_PROJECTS/business_data_view`) was conducted to evaluate system correctness, compliance with repository workspace rules (`AGENTS.md`), multi-tenant isolation, database transaction boundaries, decimal precision, and frontend data contract compatibility.

While the codebase exhibits strong architectural design—utilizing `NUMERIC(28,10)` paisa-precision monetary arithmetic, strict `http.MaxBytesReader` request body limits, mutex-synchronized connector state, and decoupled package structures—**eight key issues** across database views, backend handlers, frontend SPA data contracts, memory stream handling, and REPL scoping were identified:

1. **Multi-Tenant Data Leakage via RLS Bypass in Initial Database Views (CRITICAL)**: Analytics views in `0001_init.up.sql` omit `WITH (security_invoker = true)`, executing as `security_definer` and bypassing RLS row filtering when queried by non-superuser roles.
2. **Financial Statement Data Contract Mismatches (CRITICAL)**: Go backend handlers (`internal/handler/reports.go`) return flat SQL row arrays, whereas Svelte 5 frontend statement pages (`trial-balance`, `pnl`, `balance-sheet`) expect structured hierarchical trees/sections, causing statement pages to render blank.
3. **Empty Query Results from RLS Session Omission on Direct Pool Queries (CRITICAL)**: Handlers `GetSyncStatus`, `AdminSyncRuns`, and `AdminHealthExtended` query RLS-protected tables directly against `*pgxpool.Pool` without `store.WithTenantTx`, causing PostgreSQL RLS policies to filter out all rows.
4. **Hardcoded Route Path Bug in Global 401 Interceptor (HIGH)**: `web/server/src/lib/api.ts` redirects unauthenticated clients to `/app/login` instead of `${base}/login`, causing broken 404 navigation loops on session timeout.
5. **Memory Buffering in XML Stream Processing Pipeline (HIGH)**: `NewXMLSanitizingReader` calls `io.ReadAll`, buffering multi-gigabyte XML payloads completely into RAM and violating streaming memory-boundedness guarantees (Rule 9).
6. **Silent Error Swallowing in XML Decimal Parsing (MEDIUM-HIGH)**: `StreamParseVouchers` ignores `apd.NewFromString` parse errors and condition flags when accumulating voucher line totals, violating Rule 5.
7. **Unscoped Cross-Tenant Company Enumeration in REPL (MEDIUM-HIGH)**: When `companyID` is `uuid.Nil`, `cmdCompanyList` executes `SELECT ... FROM tally.companies` without owner scoping, exposing multi-tenant company metadata to REPL operators (Rule 37).
8. **Relative Disk Path Fallback in Embedded Connector UI (MEDIUM)**: `web/connector/embed.go` falls back to `http.Dir("web/connector/dist")` on sub-filesystem errors, violating CWD independence requirements (Rule 3).

---

## Detailed Findings & Technical Root Causes

### 1. Multi-Tenant Data Leakage via RLS Bypass in Initial Database Views (CRITICAL)

#### Location
- [`migrations/0001_init.up.sql`](file:///D:/TALLY_PROJECTS/business_data_view/migrations/0001_init.up.sql#L319-L326) (Lines L319, L326)

#### Root Cause
In `0001_init.up.sql`, `analytics.orphan_voucher_lines` and `analytics.unbalanced_vouchers` are created without specifying view security invoker behavior:
```sql
CREATE OR REPLACE VIEW analytics.orphan_voucher_lines AS ...
CREATE OR REPLACE VIEW analytics.unbalanced_vouchers AS ...
```
In PostgreSQL, views execute with view-owner permissions (`security_definer`) by default. When non-superuser database roles (e.g. `app_user`) query these views, RLS policies defined on underlying tables (`tally.voucher_lines`, `tally.vouchers`, `tally.ledgers`) are bypassed. (Note: Views in `0002_reporting_views.up.sql` correctly include `WITH (security_invoker = true)`).

#### Impact
An authenticated multi-tenant user querying analytics views can see orphan voucher lines and unbalanced vouchers belonging to other tenant companies.

#### Required Remediation
Update view definitions in `0001_init.up.sql` to explicitly enable `security_invoker`:
```sql
CREATE OR REPLACE VIEW analytics.orphan_voucher_lines WITH (security_invoker = true) AS ...
CREATE OR REPLACE VIEW analytics.unbalanced_vouchers WITH (security_invoker = true) AS ...
```

---

### 2. Financial Statement Data Contract Mismatches (CRITICAL)

#### Location
- [`web/server/src/lib/types.ts`](file:///D:/TALLY_PROJECTS/business_data_view/web/server/src/lib/types.ts#L11-L45) (Lines L11–L45)
- [`web/server/src/routes/reports/trial-balance/+page.svelte`](file:///D:/TALLY_PROJECTS/business_data_view/web/server/src/routes/reports/trial-balance/+page.svelte#L23-L30) (Lines L23–L30)
- [`web/server/src/routes/reports/pnl/+page.svelte`](file:///D:/TALLY_PROJECTS/business_data_view/web/server/src/routes/reports/pnl/+page.svelte#L68-L137) (Lines L68–L137)
- [`web/server/src/routes/reports/balance-sheet/+page.svelte`](file:///D:/TALLY_PROJECTS/business_data_view/web/server/src/routes/reports/balance-sheet/+page.svelte#L63-L104) (Lines L63–L104)
- [`internal/handler/reports.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/handler/reports.go#L39-L202) (Lines L39–L202)

#### Root Cause
A data contract mismatch exists between the Go backend handlers and Svelte frontend SPA pages:
1. **Trial Balance:** Frontend expects a `{ nodes: TrialBalanceNode[] }` tree with nested parent-child hierarchies. Backend returns a flat JSON array `[]rowItem`. `res.nodes` evaluates to `undefined`.
2. **Profit & Loss:** Frontend expects a structured `PnLReport` object with distinct section blocks (`sales_revenue`, `cost_of_goods_sold`, `gross_profit`, `indirect_expenses`). Backend returns a flat JSON array `[]pnlItem`.
3. **Balance Sheet:** Frontend expects `{ assets: [...], liabilities: [...], total_assets, total_liabilities, working_capital }`. Backend returns a flat JSON array `[]bsItem`.

#### Impact
All three major financial statement reporting pages (`trial-balance`, `pnl`, `balance-sheet`) fail to render data and display blank tables due to `undefined` property reads on flat backend responses.

#### Required Remediation
Refactor [`internal/handler/reports.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/handler/reports.go) to construct and output the structured JSON trees and section models expected by [`lib/types.ts`](file:///D:/TALLY_PROJECTS/business_data_view/web/server/src/lib/types.ts).

---

### 3. RLS Session Context Omission on Direct Pool Queries (CRITICAL)

#### Location
- [`internal/handler/ingestion.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/handler/ingestion.go#L563-L567) (Lines L563–L567)
- [`internal/handler/admin.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/handler/admin.go#L47) (Line L47, Line L91)

#### Root Cause
Handlers `GetSyncStatus`, `AdminSyncRuns`, and `AdminHealthExtended` issue SQL queries against RLS-protected tables (`tally.sync_cursors`, `tally.sync_runs`) directly using `*pgxpool.Pool` without invoking `store.WithTenantTx`:
```go
// GetSyncStatus in ingestion.go:
err := pool.QueryRow(ctx, `
    SELECT last_alter_id FROM tally.sync_cursors
    WHERE company_id = $1 AND record_type = $2
`, companyID, recordType).Scan(&lastAlterID)
```
Because PostgreSQL RLS filters rows where `company_id = NULLIF(current_setting('app.company_id', true), '')::uuid`, querying without setting `app.company_id` causes RLS to filter out all rows.

#### Impact
`GetSyncStatus` returns `0` alter ID watermarks to connector daemons, causing re-ingestion loops. Admin diagnostic endpoints return empty rows.

#### Required Remediation
Wrap queries against RLS-protected schema tables inside `store.WithTenantTx` (or appropriate session context blocks).

---

### 4. Hardcoded Route Path Bug in Global 401 Interceptor (HIGH)

#### Location
- [`web/server/src/lib/api.ts`](file:///D:/TALLY_PROJECTS/business_data_view/web/server/src/lib/api.ts#L43) (Line L43)

#### Root Cause
When an API request returns `401 Unauthorized`, the client interceptor redirects the window to `/app/login`:
```typescript
if (response.status === 401 && typeof window !== 'undefined') {
    localStorage.removeItem('jwt_token');
    if (!window.location.pathname.endsWith('/login')) {
        window.location.href = '/app/login'; // <--- Hardcoded path
    }
}
```
SvelteKit routes the login page at `/login` (prefixed dynamically by `${base}`).

#### Impact
Expired or revoked JWT sessions trigger a redirection to `/app/login`, which returns HTTP 404 or creates a broken navigation loop.

#### Required Remediation
Import `base` from `$app/paths` and update the redirect:
```typescript
import { base } from '$app/paths';
// ...
window.location.href = `${base}/login`;
```

---

### 5. Memory Buffering in XML Stream Processing Pipeline (HIGH)

#### Location
- [`internal/tallyxml/parser.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/tallyxml/parser.go#L195) (Line L195)

#### Root Cause
In `NewXMLSanitizingReader`, the stream wrapper executes `io.ReadAll(r)`:
```go
func NewXMLSanitizingReader(r io.Reader) io.Reader {
    data, err := io.ReadAll(r)
    ...
    sanitized := CleanTallyXMLEntities(data)
    return bytes.NewReader(sanitized)
}
```
Buffering the entire stream into RAM breaks Workspace Rule 9 ("Parsing large XML payloads... MUST stream directly from io.Reader").

#### Impact
Large Tally Prime XML export payloads (hundreds of megabytes) consume excessive RAM and create OOM risks under high batch loads.

#### Required Remediation
Implement an `io.Reader` wrapper that sanitizes invalid control characters chunk-by-chunk in a fixed buffer.

---

### 6. Silent Error Swallowing in XML Decimal Parsing (MEDIUM-HIGH)

#### Location
- [`internal/tallyxml/parser.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/tallyxml/parser.go#L324-L325) (Lines L324–L325)

#### Root Cause
When parsing line amounts inside `StreamParseVouchers`, `apd.NewFromString` errors and condition flags are ignored:
```go
for _, line := range lines {
    amt, condLine, err := apd.NewFromString(line.Amount)
    if err == nil && !condLine.Any() {
        ...
    }
}
```
If `err != nil` or `condLine.Any()`, the line amount is skipped without error, defaulting to `0.00`.

#### Impact
Corrupted decimal strings in incoming XML silently drop line amounts from totals, violating Workspace Rule 5.

#### Required Remediation
Propagate parse errors and condition flags:
```go
if err != nil || condLine.Any() {
    return fmt.Errorf("invalid line decimal amount %q (cond: %v): %w", line.Amount, condLine, err)
}
```

---

### 7. Unscoped Cross-Tenant Company Enumeration in REPL (MEDIUM-HIGH)

#### Location
- [`internal/repl/repl.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/repl/repl.go#L99) (Line L99)

#### Root Cause
In `cmdCompanyList`, if `s.companyID == uuid.Nil`, an unscoped query is issued:
```go
} else {
    rows, err = s.pool.Query(ctx, `SELECT company_id, display_name, tally_guid FROM tally.companies`)
}
```
This violates Workspace Rule 37 ("All Enumeration Queries Must Scope to the Active Owner").

#### Impact
Exposes company names and GUIDs across all tenants to REPL operators.

#### Required Remediation
Remove the unscoped `else` fallback or enforce owner scoping when listing companies.

---

### 8. Relative Disk Path Fallback in Embedded Connector UI (MEDIUM)

#### Location
- [`web/connector/embed.go`](file:///D:/TALLY_PROJECTS/business_data_view/web/connector/embed.go#L14-L20) (Lines L14–L20)

#### Root Cause
`web/connector/embed.go` falls back to `http.Dir("web/connector/dist")` on sub-filesystem failure, violating Workspace Rule 3 (CWD independence).

#### Impact
Execution depends on current working directory, causing 404 errors when run from arbitrary working directories.

#### Required Remediation
Panic or return an error response on embedded FS failure (aligning with `web/server/embed.go`).

---

## Workspace Rules Compliance Matrix

| Rule # | Rule Name | Status | Key Location | Notes |
| :--- | :--- | :--- | :--- | :--- |
| **Rule 1** | DBTX & CopyFrom Prohibition | **PASS** | `internal/store/store.go` | `CopyFrom` is not exposed on `DBTX` interface. |
| **Rule 2** | Multi-Tenant Isolation & Owner Scoping | **FAIL** | `internal/repl/repl.go:99` | Unscoped company query in REPL when company ID is nil. |
| **Rule 3** | Embedded Assets & CWD Independence | **FAIL** | `web/connector/embed.go:18` | Relative disk path fallback in connector UI handler. |
| **Rule 4** | Request Body Limits (`MaxBytesReader`) | **PASS** | `internal/handler/ingestion.go` | All POST/PUT endpoints wrap `r.Body` with `http.MaxBytesReader`. |
| **Rule 5** | Paisa-Precision & `apd` Condition Flags | **FAIL** | `internal/tallyxml/parser.go:324` | Condition flags/errors swallowed during XML line parsing. |
| **Rule 6** | REPL Query Guard Regex | **PASS** | `internal/repl/repl.go:210` | Word boundaries and SQL comment stripping enforced. |
| **Rule 8** | Sync Run Telemetry Rollback Survival | **PASS** | `internal/handler/ingestion.go` | Status updates to `'failed'` execute outside rolled-back transactions. |
| **Rule 9** | Streaming XML Processing | **FAIL** | `internal/tallyxml/parser.go:195` | `io.ReadAll` buffers entire XML stream into RAM. |
| **Rule 10** | Double-Entry Balance Invariants | **PASS** | `migrations/0001_init.up.sql` | `trg_voucher_balance_check` trigger enforces zero-sum balance. |
| **Rule 15/35** | Frontend API Type Completeness | **FAIL** | `internal/handler/reports.go` | Financial statement backend handlers output flat arrays instead of trees. |
| **Rule 19** | Centralized 401 Interceptor | **FAIL** | `web/server/src/lib/api.ts:43` | Hardcoded `/app/login` redirect path instead of `${base}/login`. |
| **Rule 23** | Race-Safe Concurrency | **PASS** | `cmd/tally_connector/ui.go` | Shared state synchronized via `syncStateMu`. |
| **Rule 28** | Environment-Driven DSN | **FAIL** | `cmd/repl/main.go:25` | Hardcoded `localhost:5432` fallback when `DATABASE_URL` is empty. |
| **Rule 32** | PostgreSQL RLS Session Scoping | **FAIL** | `internal/handler/ingestion.go:563` | `GetSyncStatus` queries `tally.sync_cursors` without setting session context. |
| **Rule 36** | Control Panel Stub Handlers | **PASS** | `cmd/tally_connector/ui.go:169` | Unimplemented endpoints return HTTP 501 `not_implemented`. |
| **Rule 38** | Handler Package Organization | **PASS** | `cmd/server/main.go` | Handlers reside in `internal/handler/`. `main.go` is composition root only. |

---

## Additional Finding Uncovered During Validation

### 9. Hardcoded PostgreSQL DSN Fallback in REPL Binary (HIGH)

#### Location
- [`cmd/repl/main.go`](file:///D:/TALLY_PROJECTS/business_data_view/cmd/repl/main.go#L25-L27) (Lines L25–L27)

#### Root Cause
When `DATABASE_URL` is not set in the environment and no `-dsn` flag is provided, `cmd/repl/main.go` silently falls back to a hardcoded connection string:
```go
if *dsn == "" {
    *dsn = "postgres://app_user:app_pass@localhost:5432/finance_platform?sslmode=disable"
}
```
This is the exact string Workspace Rule 28 explicitly prohibits: *"Falling back to any hardcoded connection string, including `postgres://app_user:app_pass@localhost:5432/finance_platform`, is strictly prohibited."* Rule 28 also requires that missing `DATABASE_URL` result in a `log.Fatalf` with a clear diagnostic message. This was listed as a **FAIL** in the Workspace Rules Compliance Matrix (Rule 28 row) but was not enumerated as a numbered finding in the main issue list.

#### Impact
- On local Windows development environments where PostgreSQL runs on a non-default port (e.g. `5433`), the REPL silently attempts `localhost:5432` and fails to connect — wasting debugging time.
- More critically, if a `postgres://app_user:app_pass@localhost:5432/...` instance happens to be reachable (e.g. a Docker container or stale dev instance), the REPL silently connects to an unintended database without any warning to the operator. This is a data-correctness and confidentiality hazard.

#### Required Remediation
Replace the silent fallback with an immediate fatal error:
```go
if *dsn == "" {
    log.Fatalf("FATAL: DATABASE_URL is not set and no -dsn flag was provided. Add DATABASE_URL to your .env file.")
}
```

---

## Action Plan for Remediation

1. **Database Tier Fixes**:
   - Add `WITH (security_invoker = true)` to `analytics.orphan_voucher_lines` and `analytics.unbalanced_vouchers` in `migrations/0001_init.up.sql`.
2. **Backend Handler & Store Fixes**:
   - Implement tree/section JSON mappers in `internal/handler/reports.go` to satisfy frontend data contracts.
   - Wrap `GetSyncStatus`, `AdminSyncRuns`, and `AdminHealthExtended` queries in `store.WithTenantTx`.
   - Replace `io.ReadAll` in `NewXMLSanitizingReader` with chunked streaming buffer reader.
   - Propagate `apd.NewFromString` errors in `parser.go`.
3. **Frontend Fixes**:
   - Update `web/server/src/lib/api.ts` line 43 to use `${base}/login`.
4. **CLI / REPL Fixes**:
   - Replace hardcoded DSN fallback in `cmd/repl/main.go` with `log.Fatalf` (Finding 9).
   - Enforce owner scoping on `cmdCompanyList` in `internal/repl/repl.go`.

---

## Remediation Verification Summary (August 1, 2026)

All 9 issues identified in this audit report have been remediated, verified, and merged:

1. **Finding 1 (RLS View Security)**: Added `WITH (security_invoker = true)` to `analytics.orphan_voucher_lines` and `analytics.unbalanced_vouchers` in `migrations/0001_init.up.sql`.
2. **Finding 2 (Report Data Contracts)**: Refactored `TrialBalance`, `PnL`, and `BalanceSheet` in `internal/handler/reports.go` to return structured tree/section models.
3. **Finding 3 (RLS Session Context)**: Wrapped `GetSyncStatus`, `AdminSyncRuns`, and `AdminHealthExtended` in `store.WithTenantTx`.
4. **Finding 4 (401 Interceptor Path)**: Updated `web/server/src/lib/api.ts` to redirect to `${base}/login` imported from `$app/paths`.
5. **Finding 5 (XML Stream Reader)**: Replaced `io.ReadAll` in `NewXMLSanitizingReader` with `streamingSanitizingReader` chunked reader.
6. **Finding 6 (Decimal Error Propagation)**: Updated `StreamParseVouchers` in `parser.go` to inspect `apd` condition flags and propagate parse errors.
7. **Finding 7 (REPL Company Enumeration)**: Enforced active company context (`s.companyID != uuid.Nil`) in `cmdCompanyList` in `internal/repl/repl.go`.
8. **Finding 8 (Embedded FS CWD Independence)**: Removed `http.Dir` fallback in `web/connector/embed.go`; panics on embedded FS sub-directory error.
9. **Finding 9 (REPL DSN Guard)**: Replaced hardcoded DSN fallback with `log.Fatalf` in `cmd/repl/main.go`.

**Automated Verification:** `go test ./...` passed with exit code 0; `go build` for all binaries succeeded cleanly.

---

*End of Review Document.*
