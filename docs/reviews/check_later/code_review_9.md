# Code Review 9: End-to-End Codebase Integrity, Reporting, Schema, & Compliance Audit

**Date:** August 3, 2026  
**Scope:** Complete Codebase Review — Go Core Backend, PostgreSQL Schema (`migrations/*.sql`), Statutory & Compliance SQL Views (`reports.*`, `analytics.*`), Money Handling (`apd/v3`), API Security & Handlers, Multi-Tenant Isolation, Unit/Integration/E2E Tests (`go test -race`), and Svelte 5 Web Frontend (`web/server/`).

---

## Executive Summary

An end-to-end audit was performed across all layers of the **Business Data View** codebase. 

- **Test Suite & Concurrency:** All unit tests pass cleanly. A fresh run of **`go test -race -count=1 ./...`** verified **zero data races** across all Go packages (`cmd/*`, `internal/*`, `web/server`).
- **Database Architecture:** The PostgreSQL schema (`migrations/*.sql`) uses `NUMERIC(28,10)` for all monetary values, enforces double-entry balancing via deferred constraint trigger `trg_voucher_balance_check`, and isolates tenant data via Row Level Security (RLS).
- **Web Frontend:** The Svelte 5 frontend (`web/server`) strictly implements dynamic reactive totals, context-guarded `$effect` calls (`if (!companyId) return;`), and global 401 redirection to `${base}/login`.

However, the audit identified **6 specific issues and gaps** across money-handling APD parsing, HTTP request decoding, RLS health queries, and SQL view joins that must be addressed.

---

## Findings & Actionable Issues

### Issue 1: Rule #5 Violation — Conditional Skips on APD Decimal Parsing in Statutory Report Handlers (HIGH)

- **Location:** [`internal/handler/reports.go`](file:///d:/TALLY_PROJECTS/business_data_view/internal/handler/reports.go#L136-L147)
  - `TrialBalance` (lines 136–147)
  - `PnL` (line 358)
  - `BalanceSheet` (line 495)
- **Problem:** The report handlers parse string values from `reports.trial_balance` and `reports.pnl` using conditional skips:
  ```go
  if d, cond, err := apd.NewFromString(item.OpeningBalance); err == nil && !cond.Any() {
      openDec = *d
  }
  ```
- **Impact:** Workspace Rule #5 explicitly prohibits conditional skips. If a string decimal fails parsing or returns condition flags (`Inexact`, `Overflow`, `Underflow`, `NaN`, `InvalidOperation`), `openDec` evaluates to `0.00` and is silently omitted from running totals rather than returning an error to the caller.
- **Fix Required:** Replace all conditional skips with hard error propagation:
  ```go
  d, cond, err := apd.NewFromString(item.OpeningBalance)
  if err != nil || cond.Any() {
      return fmt.Errorf("invalid opening balance decimal %q (cond: %v): %w", item.OpeningBalance, cond, err)
  }
  openDec = *d
  ```

---

### Issue 2: Discarded JSON Decoder Error in `PostAdminCredentials` (MEDIUM)

- **Location:** [`internal/handler/admin.go`](file:///d:/TALLY_PROJECTS/business_data_view/internal/handler/admin.go#L193)
- **Problem:** Line 193 executes `_ = json.NewDecoder(r.Body).Decode(&req)` without checking the returned error.
- **Impact:** Malformed JSON request bodies or requests exceeding the `http.MaxBytesReader` limit silently drop the decode error and proceed with empty struct fields instead of failing fast with HTTP 400 Bad Request.
- **Fix Required:** Check and propagate the decode error:
  ```go
  if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
      http.Error(w, "Invalid JSON request body", http.StatusBadRequest)
      return
  }
  ```

---

### Issue 3: Direct Connection Pool Query on RLS-Protected Table in `Health` Endpoint (MEDIUM)

- **Location:** [`internal/handler/health.go`](file:///d:/TALLY_PROJECTS/business_data_view/internal/handler/health.go#L27)
- **Problem:** The health handler executes:
  ```go
  _ = pool.QueryRow(ctx, `SELECT COALESCE(MAX(last_alter_id), 0) FROM tally.sync_cursors`).Scan(&maxAlterID)
  ```
  directly against `*pgxpool.Pool` without setting `app.company_id`.
- **Impact:** `tally.sync_cursors` has Row Level Security enabled (`ENABLE ROW LEVEL SECURITY`). When queried on `pool` without setting `app.company_id` session variable, RLS filters out all rows, causing `MAX(last_alter_id)` to evaluate to `NULL` and always return `0`.
- **Fix Required:** Do not query RLS-protected tables on the unauthenticated pool without setting a session variable. Use non-RLS system/metadata tables or query pool statistics directly for overall health state.

---

### Issue 4: Fragile String Join on Ledger Name in `GetLedgers` Handler (LOW)

- **Location:** [`internal/handler/reports.go`](file:///d:/TALLY_PROJECTS/business_data_view/internal/handler/reports.go#L723) (lines 723 & 731)
- **Problem:** The query joins `tally.ledgers l` with `reports.trial_balance tb` on string names:
  ```sql
  LEFT JOIN reports.trial_balance tb ON l.company_id = tb.company_id AND l.name = tb.ledger_name
  ```
- **Impact:** Joining on string `name` instead of primary key `ledger_guid` can produce un-joined rows if ledger names contain subtle trailing spaces or casing variations.
- **Fix Required:** Update join clause to use primary key GUIDs:
  ```sql
  LEFT JOIN reports.trial_balance tb ON l.company_id = tb.company_id AND l.ledger_guid = tb.ledger_guid
  ```

---

### Issue 5: DDL Positional Column Duplication in `reports.trial_balance` (LOW)

- **Location:** [`migrations/0002_reporting_views.up.sql`](file:///d:/TALLY_PROJECTS/business_data_view/migrations/0002_reporting_views.up.sql#L66)
- **Problem:** View definition selects `l.opening_balance` as column 5 and repeats `l.opening_balance` as column 8 before the closing balance expression:
  ```sql
  SELECT
      l.company_id,
      l.ledger_guid,
      l.name AS ledger_name,
      l.parent_group,
      l.opening_balance,
      ...
      l.opening_balance
        + COALESCE(SUM(...), 0) AS closing_balance
  ```
- **Fix Required:** Clean up the DDL in future migrations to remove positional column expression repetition.

---

### Issue 6: Discarded Database Execution Errors in Auto-Creation of Line Ledgers (LOW)

- **Location:** [`internal/store/voucher.go`](file:///d:/TALLY_PROJECTS/business_data_view/internal/store/voucher.go#L165)
- **Problem:** Line 165 discards database execution errors when auto-inserting missing line ledgers:
  ```go
  _, _ = db.Exec(ctx, `
      INSERT INTO tally.ledgers (company_id, ledger_guid, data_source, name, parent_group)
      VALUES ($1, $2, $3, $4, 'Suspense Accounts')
      ON CONFLICT (company_id, ledger_guid) DO NOTHING
  `, companyID, lGUID, dataSource, lineLedgerName)
  ```
- **Impact:** While `ON CONFLICT DO NOTHING` handles primary key conflicts, unexpected database execution errors (such as lock timeouts or connection resets) are swallowed silently.
- **Fix Required:** Propagate or log execution errors if `db.Exec` fails.

---

## Positive Architecture Verification Matrix

| Architectural Principle | Compliance Status | Evidence / Verification |
|---|---|---|
| **Data Race Safety** | ✅ Pass | Clean run of `go test -race -count=1 ./...` across all packages |
| **Money Handling Precision** | ✅ Pass | Stored as `NUMERIC(28,10)` in DB; parsed with CockroachDB `apd/v3` |
| **Double-Entry Balance Enforcement** | ✅ Pass | DB constraint trigger `trg_voucher_balance_check` active |
| **Request Body Limits** | ✅ Pass | `http.MaxBytesReader` present on all HTTP POST/PUT endpoints |
| **Multi-Tenant Test Scoping** | ✅ Pass | `TestRLS_CrossTenantIsolation` verifies cross-tenant isolation |
| **Frontend 401 Interceptor** | ✅ Pass | Interceptor redirects to `${base}/login` using SvelteKit `$app/paths` |
| **Build Tag Discipline** | ✅ Pass | Integration tests tagged `//go:build integration`, E2E tagged `//go:build e2e` |

---

## Recommended Action Plan

1. **Immediate Backend Fixes:**
   - Refactor `internal/handler/reports.go` (TrialBalance, PnL, BalanceSheet) to eliminate conditional `apd` parsing skips (Issue 1).
   - Update `internal/handler/admin.go` to handle JSON decode errors (Issue 2).
   - Update `internal/handler/health.go` to prevent querying RLS-protected `tally.sync_cursors` on unauthenticated pool (Issue 3).
   - Update `GetLedgers` in `internal/handler/reports.go` to join on `ledger_guid` (Issue 4).
   - Inspect errors when inserting line ledgers in `internal/store/voucher.go` (Issue 6).
2. **Database Migration Cleanup:**
   - Refactor `reports.trial_balance` DDL in the next migration file to clean up duplicate column expressions (Issue 5).
