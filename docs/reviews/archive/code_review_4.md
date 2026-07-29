# Code Review #4 — `business_data_view`
**Reviewer:** Antigravity (AI Pair-Programming Assistant)  
**Date:** 2026-07-29  
**Scope:** End-to-end review of all Go packages, SQL migrations, and frontend SPAs  
**Codebase Health:** Generally solid; several specific correctness and security issues identified below.

---

## Executive Summary

The codebase is architecturally well-designed: clean separation between `cmd/`, `internal/`, `migrations/`, and two frontend SPAs; correct use of `pgx/v5`, `apd/v3` for decimal arithmetic, RLS-based multi-tenant isolation, and the OpenAI Responses API. The workspace rules (AGENTS.md) are largely accurate and reflect the actual code.

This review surfaces **15 findings** across correctness, security, protocol safety, and observability — none catastrophic, but several require attention before production hardening.

---

## Findings by Severity

### 🔴 CRITICAL / HIGH

---

#### F-01: Arbitrary User Fallback Query in `handlePostCompanies` — Violates Rule #2 & #27

**File:** `cmd/server/main.go` lines 548, 551

```go
// Lines 548–551 — VIOLATION: LIMIT 1 fallback
_ = pool.QueryRow(ctx, `SELECT id FROM tally.users ORDER BY created_at ASC LIMIT 1`).Scan(&ownerUserID)
// and line 551:
_ = pool.QueryRow(ctx, `SELECT id FROM tally.users ORDER BY created_at ASC LIMIT 1`).Scan(&ownerUserID)
```

**Problem:** When `tenantCompanyID` is `uuid.Nil` (i.e., the credential has no company bound yet), the handler falls back to `LIMIT 1` on `tally.users`. This is explicitly banned by Rule #2 of AGENTS.md ("Never use `LIMIT 1` arbitrary fallback queries to resolve tenant owners"). If multiple users exist, this silently assigns the discovered company to the wrong user.

**Fix:** Return `HTTP 401` or `HTTP 500` with a clear message if `ownerUserID` cannot be resolved deterministically from the connector credential's own company record. A NULL `company_id` in the credential before first discovery is the expected pre-binding state; do not auto-resolve an owner in this case.

---

#### F-02: Tombstone Reconciliation Does Not Call `sync_runs` Failure Branch

**File:** `cmd/server/main.go` lines 644–674

```go
err := store.WithTenantTx(ctx, pool, companyID, func(tx pgx.Tx) error {
    // ...
    count, err := store.ReconcileTombstones(...)
    if err != nil {
        return err  // <-- WithTenantTx rolls back, sync_run stays 'running'
    }
    ...
})
if err != nil {
    // sync_run never updated to 'failed'
    http.Error(w, "Internal server error", http.StatusInternalServerError)
    return
}
```

**Problem:** If `ReconcileTombstones` fails inside `WithTenantTx`, the transaction rolls back — meaning the `UPDATE sync_runs SET status='committed'...` inside the closure never fires. The `sync_runs` record is left in `'running'` state permanently, violating Rule #8 (Sync Run Status Failure Lifecycle).

**Contrast with `handlePostVouchers`** which correctly handles this via an outer `tx.Exec` to mark failure before returning.

**Fix:** Move the `sync_run` INSERT outside `WithTenantTx` (into a separate short transaction or pool query), then use `WithTenantTx` for the reconciliation proper, and always update the run status in a `defer` or explicit failure branch.

---

#### F-03: `DBTX` Interface Exposes `CopyFrom` — Savepoint Safety Footgun

**File:** `internal/store/store.go` line 21

```go
// DBTX interface exposes CopyFrom
CopyFrom(ctx context.Context, tableName pgx.Identifier, columnNames []string, rowSrc pgx.CopyFromSource) (int64, error)
```

The `DBTX` interface exports `CopyFrom`, which allows callers to invoke binary COPY protocol on `pgx.Tx` (which includes savepoint transactions). Rule #1 of AGENTS.md explicitly prohibits this. While `IngestVoucher` currently uses parameterized `Exec` (not `CopyFrom`), the interface is a trap — any future developer could call `CopyFrom` on a `spTx` savepoint transaction from `handlePostVouchers` and corrupt protocol state.

**Fix:** Remove `CopyFrom` from the `DBTX` interface. If bulk copy is ever needed, create a separate `BulkCopier` interface restricted to `*pgxpool.Pool` only. Add a comment warning explicitly.

---

#### F-04: `handleDashboardOverview` — Auth Bypass Window with `uuid.Nil`

**File:** `cmd/server/main.go` lines 1434–1440

```go
if userID != uuid.Nil {
    hasAccess, err := store.ValidateUserCompanyAccess(...)
    if err != nil || !hasAccess {
        http.Error(w, "Forbidden", http.StatusForbidden)
        return
    }
}
```

**Problem:** If `ALLOW_DEV_ANONYMOUS=false` (production), `JWTAuthMiddleware` will reject requests with no bearer token — so `userID` will only be `uuid.Nil` if `ALLOW_DEV_ANONYMOUS=true`. However, the conditional in this handler is overly broad. If for any reason `UserIDKey` is not set in context (middleware bug), `userID` will be the zero value of `uuid.UUID` = `uuid.Nil`, and the access check is silently skipped, exposing the dashboard data unprotected.

**Fix:** Invert the condition — always assert that `userID != uuid.Nil` or explicitly return 401/403. Match the stricter pattern used in `handleGetCompanies` (line 1215): `if !ok || userID == uuid.Nil`.

The same issue exists in `handleGetVouchers` (lines 1612–1618).

---

#### F-05: `handleLocalStatus` — Hardcoded `TallyConnected: true` & `ResponseTimeMS: 8`

**File:** `cmd/tally_connector/ui.go` lines 78–88

```go
json.NewEncoder(w).Encode(LocalStatusResponse{
    TallyConnected: true,       // ← ALWAYS true regardless of actual Tally reachability
    CloudAPIOnline: true,       // ← ALWAYS true regardless of actual cloud reachability
    ResponseTimeMS: 8,          // ← hardcoded fake latency
    ...
})
```

**Problem:** The control panel UI's `/api/status` endpoint never actually probes Tally Prime connectivity — it just reports hardcoded `true`. This creates false confidence and makes the status panel meaningless for diagnostics. Users cannot tell if Tally is actually down.

**Fix:** Perform a lightweight HEAD/GET probe to `tallyURL` with a short timeout (1–2s), and derive `TallyConnected` from its success. Similarly for `CloudAPIOnline`. Track actual round-trip latency.

---

#### F-06: `handleLocalSyncTrigger` / `handleLocalTombstoneTrigger` / `handleLocalConfigSave` — Stub Implementations That Do Nothing

**File:** `cmd/tally_connector/ui.go` lines 131–143

```go
func handleLocalSyncTrigger(w http.ResponseWriter, r *http.Request) {
    json.NewEncoder(w).Encode(map[string]string{"status": "triggered", "message": "..."})
}
func handleLocalConfigSave(w http.ResponseWriter, r *http.Request) {
    json.NewEncoder(w).Encode(map[string]string{"status": "saved", ...})
}
```

**Problem:** These control panel endpoints return success responses but perform **no actual work**. `handleLocalConfigSave` silently discards the user's config changes (returns `{"status":"saved"}` without persisting anything). Rule #12 of AGENTS.md explicitly prohibits silent success fakes.

**Fix:** Either (a) implement the actual functionality — spawn a goroutine for `runSyncCycle`, write config to disk/env, etc. — or (b) return `HTTP 501 Not Implemented` with a clear message so the frontend can show the user an honest state.

---

### 🟠 MEDIUM

---

#### F-07: `scripts/check_db_queries.go` — Wrong Variable Passed to `pnl` Query

**File:** `scripts/check_db_queries.go` line 35

```go
// BUG — pnlCount (int, value 0) passed instead of compID (string)
_ = pool.QueryRow(ctx, "SELECT COUNT(*) FROM reports.pnl WHERE company_id = $1", pnlCount).Scan(&pnlCount)
```

This is a copy-paste bug. `pnlCount` (which is `0`) is being passed as the `company_id` parameter instead of `compID`. The query will always return 0 rows since `0` does not match any UUID, silently masking whether the `reports.pnl` view works.

**Fix:** Change to pass `compID` as the argument.

---

#### F-08: Conflicting Double-Entry Enforcement — Pre-Reject Then Silent Auto-Rebalance

**File:** `internal/store/voucher.go` lines 116–160  
**Also:** `cmd/server/main.go` lines 254–261

**Problem:** Two conflicting approaches to double-entry balance enforcement exist:

1. `handlePostVouchers` calls `store.ValidateDoubleEntry(v.Lines)` **before** calling `IngestVoucher`, rejecting imbalanced vouchers outright.
2. `IngestVoucher` then internally **re-checks and auto-corrects** imbalanced vouchers by appending a synthetic debit or credit leg.

This is logically contradictory. If a caller bypasses the handler validation (e.g., the reconcile service or multisource ingestion path), synthetic balancing lines get silently added to real financial data with no log entry.

**Fix:** Decide on one approach. If auto-rebalancing is kept inside `IngestVoucher`, log the event visibly as a warning (not silently append), or emit a `validation_skips` record. If the handler pre-validation is authoritative, remove the auto-rebalancing from `IngestVoucher` and fail loudly on imbalance.

---

#### F-09: `handleGetLedgers` — Diagnostic `log.Printf` Left in Production Handler

**File:** `cmd/server/main.go` line 1534

```go
log.Printf("[Get Ledgers Access Check] userID=%s, companyID=%s, hasAccess=%v, err=%v", ...)
```

This debug-time log left in a production handler emits user IDs, company IDs, and access decisions to stderr on every request. This is verbose log noise and leaks tenant context.

**Fix:** Remove or replace with a conditional gated on a debug environment flag.

---

#### F-10: Default Database DSN Hardcodes Port 5432

**File:** `cmd/server/main.go` lines 46–51, `cmd/admin/main.go` lines 61, 91

```go
dsn = "postgres://app_user:app_pass@localhost:5432/finance_platform?sslmode=disable"
```

Rule #28 prohibits hardcoded port fallbacks. The local Windows development environment uses port `5433`. If `DATABASE_URL` is missing from `.env`, the server silently tries port 5432 instead of failing loudly.

**Fix:** Remove the hardcoded DSN defaults. If `DATABASE_URL` is absent, `log.Fatalf` with a clear message instructing the developer to set it in `.env`.

---

#### F-11: `repl.go:cmdCompanyList` — Unscoped Query Exposes All Tenants' Companies

**File:** `internal/repl/repl.go` line 90

```go
rows, err := s.pool.Query(ctx, `SELECT company_id, display_name, tally_guid FROM tally.companies`)
```

This lists **all companies across all tenants** with no `WHERE owner_user_id = ...` filter. A REPL user with a specific `companyID` context can enumerate other tenants' companies. This violates Rules #2 and #22.

**Fix:** Add a `WHERE owner_user_id = (SELECT owner_user_id FROM tally.companies WHERE company_id = $1)` clause scoped to the active REPL company's owner.

---

#### F-12: `store.go` Package Comment References `CopyFrom`

**File:** `internal/store/store.go` lines 1–4

```go
// Package store provides ... bulk pgx.CopyFrom stream writers
```

The package doc still advertises `CopyFrom` bulk streaming as a feature, which conflicts with Rule #1. This misleads developers about what is safe to use inside transactions.

**Fix:** Update the doc comment to remove the `CopyFrom` reference and note the prohibition.

---

#### F-13: `IngestStockItem` — Silent Negative Opening Balance Stripping

**File:** `internal/store/ledger.go` lines 73–74

```go
opBal = strings.TrimPrefix(parts[0], "-")  // silently drops negative sign
```

The function strips the leading minus from opening balances for stock items without logging or preserving the sign information. Negative opening stock quantities (physically possible during period transitions) are silently converted to positive values, corrupting inventory data.

**Fix:** Log the sign-strip event as a warning. Consider parsing Tally's balance format more precisely using Dr/Cr suffixes rather than stripping the minus sign blindly.

---

### 🟡 LOW / INFORMATIONAL

---

#### F-14: `types.ts` — `Company` Interface Missing `currently_open` Field

**File:** `web/server/src/lib/types.ts` lines 1–8

```typescript
export interface Company {
    company_id?: string;
    guid: string;
    company_name: string;
    books_starting_from?: string;
    last_altered_id?: number;
    // ← currently_open is MISSING
}
```

The backend `handleGetCompanies` returns `currently_open bool` in the JSON response, but the TypeScript interface doesn't include this field. The UI cannot indicate which company is live-connected to Tally Prime. Violates Rule #15.

**Fix:** Add `currently_open?: boolean` to the `Company` interface.

---

#### F-15: `connector_api.ts:saveConfig` Returns `{status:"saved"}` Without Persistence

**File:** `web/connector/src/lib/connector_api.ts` lines 60–74

Frontend-side manifestation of F-06. The `saveConfig` function calls `POST /api/config` correctly, but the backend always returns `{"status":"saved"}` without persisting anything. The frontend code is accurate; the backend stub is the problem.

---

## AGENTS.md Workspace Rules — Evaluation

The current AGENTS.md is comprehensive and mostly accurate. The following identifies rules that should be **revised, clarified, or added**:

---

### Rules to Revise

**Rule #1 — `pgx.CopyFrom` in Savepoint Transactions:**  
Currently correct in principle but the `DBTX` interface in `internal/store/store.go` still exposes `CopyFrom`, creating a footgun. Add: *"The `DBTX` interface MUST NOT include `CopyFrom`. Bulk copy operations must use a separate pool-level helper, never via `pgx.Tx`."*

**Rule #2 — No Arbitrary User Fallback Queries:**  
Clarify the pre-binding window scenario: *"When a credential has no bound company (`company_id IS NULL`), the server MUST return HTTP 401 and instruct the connector to trigger company discovery first rather than resolving an arbitrary owner."* The current violation is in `handlePostCompanies` (lines 548, 551).

**Rule #5 — Paisa-Precision Arithmetic:**  
Add: *"When parsing amount strings with `apd.NewFromString`, the Conditions flags (second return value) MUST be inspected for `Inexact`, `Overflow`, or `NaN` conditions and treated as errors. Many current call sites discard these with `_`."*

**Rule #8 — Sync Run Status Failure Lifecycle:**  
Add: *"The sync_run failure update MUST be executed in a separate transaction from the data operation so it survives data transaction rollback."* The tombstone handler currently violates this.

**Rule #28 — No Hardcoded Port Fallbacks:**  
Strengthen to: *"If `DATABASE_URL` or `MIGRATION_DATABASE_URL` is absent, the binary MUST call `log.Fatalf` immediately rather than falling back to any default connection string. Hardcoded DSN strings (including `localhost:5432`) are prohibited."*

---

### Rules to Add

**Proposed Rule #34 — Diagnostic Debug Log Hygiene:**  
*"Production HTTP handler functions MUST NOT contain unconditional `log.Printf` statements that emit per-request diagnostic data (user IDs, company IDs, query results). Debug-level logging must be gated on a `DEBUG` environment variable. Current violation: `handleGetLedgers` in `cmd/server/main.go` line 1534."*

**Proposed Rule #35 — Frontend API Type Completeness:**  
*"Any new JSON field returned by a backend handler MUST be added to the corresponding TypeScript interface in `web/server/src/lib/types.ts` in the same commit. Untyped or missing fields are treated as API contract drift and are prohibited. Current gap: `Company.currently_open`."*

**Proposed Rule #36 — Control Panel Stub Functions:**  
*"Local control panel endpoints in `cmd/tally_connector/ui.go` that are not yet implemented MUST return `HTTP 501 Not Implemented` with a `{\"error\":\"not implemented\"}` body. Returning fake `{\"status\":\"saved\"}` or `{\"status\":\"triggered\"}` success responses for no-op handlers is prohibited."*

---

## Summary Table

| ID   | Severity | Component                                | Rule Violated     | Description                                              |
|------|----------|------------------------------------------|-------------------|----------------------------------------------------------|
| F-01 | 🔴 HIGH   | `cmd/server/main.go`                     | Rule #2, #27      | Arbitrary LIMIT 1 user fallback in `handlePostCompanies` |
| F-02 | 🔴 HIGH   | `cmd/server/main.go`                     | Rule #8           | Tombstone sync_run never marked 'failed' on error        |
| F-03 | 🔴 HIGH   | `internal/store/store.go`                | Rule #1           | `DBTX` interface exposes `CopyFrom` (savepoint footgun)  |
| F-04 | 🔴 HIGH   | `cmd/server/main.go`                     | Rule #11, #12     | Auth bypass window when `userID == uuid.Nil`             |
| F-05 | 🔴 HIGH   | `cmd/tally_connector/ui.go`              | Rule #12          | Hardcoded `TallyConnected: true`; fake status data       |
| F-06 | 🔴 HIGH   | `cmd/tally_connector/ui.go`              | Rule #12          | Stub handlers return fake success silently               |
| F-07 | 🟠 MEDIUM | `scripts/check_db_queries.go`            | —                 | Copy-paste bug: wrong arg passed to PnL count query      |
| F-08 | 🟠 MEDIUM | `internal/store/voucher.go`              | —                 | Conflicting double-entry: pre-reject + silent rebalance  |
| F-09 | 🟠 MEDIUM | `cmd/server/main.go`                     | Proposed Rule #34 | Debug `log.Printf` left in production `handleGetLedgers` |
| F-10 | 🟠 MEDIUM | `cmd/server/main.go`, `cmd/admin/main.go`| Rule #28          | Default DSN hardcodes port 5432                          |
| F-11 | 🟠 MEDIUM | `internal/repl/repl.go`                  | Rule #2, #22      | `company list` exposes all tenants' companies            |
| F-12 | 🟠 MEDIUM | `internal/store/store.go`                | —                 | Package doc references `CopyFrom` (misleading)           |
| F-13 | 🟠 MEDIUM | `internal/store/ledger.go`               | Rule #5           | Silent negative sign strip on stock item opening balance |
| F-14 | 🟡 LOW    | `web/server/src/lib/types.ts`            | Rule #15          | `Company` interface missing `currently_open` field       |
| F-15 | 🟡 LOW    | `web/connector/src/lib/connector_api.ts` | Rule #12          | `saveConfig` frontend wired to stub backend handler      |

---

## What Is Working Well

- **Double-entry enforcement** is robust: both application-layer (`ValidateDoubleEntry`) and database-layer trigger (`trg_voucher_balance_check`) are in place.
- **RLS multi-tenant isolation** is correctly applied across all data tables with `set_config('app.company_id', ...)` inside `WithTenantTx`.
- **Cursor watermark monotonicity** is correctly enforced in `SetCursor` via `WHERE EXCLUDED.last_alter_id > tally.sync_cursors.last_alter_id`.
- **JWT and Connector API key auth** are cleanly separated with no cross-contamination (Rule #26 is well honored).
- **XML streaming** for vouchers uses `StreamParseVouchers` properly over `io.Reader` (Rule #9 honored).
- **`go:embed`** for migrations and static assets is correctly implemented (Rule #3 honored).
- **Cryptographic key generation** in `handlePostAdminCredentials` uses `crypto/rand` and stores SHA-256 hashes only (Rule #18 honored).
- **`CONNECTOR_API_KEY` startup guard** in `cmd/tally_connector/main.go` correctly `log.Fatalf`s if absent (Rule #16 honored).
- **Name fallback chain** in `syncMaster` correctly implements `NAME → NAME.LIST → LANGUAGENAME.LIST` (Rule #30 honored).
- **`admin create-user` CLI** correctly separates user bootstrapping from data seeding (Rule #17 honored).
- **`apd.Decimal` arithmetic** is correctly used throughout; no float64 money operations found.
- **`http.MaxBytesReader`** is applied on all POST endpoints before JSON decode (Rule #4 honored).
- **SQL injection protection** in REPL: `IsQueryAllowed` strips comments and uses word-boundary regex before matching forbidden keywords (Rule #6 honored).

---

*End of review.*
