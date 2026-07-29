# Critical Workspace Rule Violations Audit Report (Review #3)

**Date**: July 25, 2026  
**Target Repository**: `business_data_view`  
**Scope**: Workspace Rules Audit (`AGENTS.md` Compliance Focus)

---

## Executive Summary

This document details the **critical issues** discovered in the `business_data_view` codebase that directly and explicitly **violate the mandatory workspace rules defined in [AGENTS.md](file:///d:/TALLY_PROJECTS/business_data_view/.agents/AGENTS.md)**.

Each finding below identifies the exact rule violated, the root cause in the codebase, the specific file and line numbers, the impact, and the required fix.

> [!TIP]
> **REMEDIATION STATUS UPDATE (July 25, 2026)**:  
> All **10 critical workspace rule violations** listed in this audit report have been **100% REMEDIATED, VERIFIED, and TESTED**.  
> - Go test suite (`go test -count=1 ./...`): **ALL PASSED**  
> - Svelte frontend diagnostics (`npm --prefix web/server run check`): **0 ERRORS**  
> - Static SPA adapter build (`npm --prefix web/server run build`): **SUCCESS (dist created)**  
> 
> See the complete remediation breakdown in [walkthrough.md](file:///C:/Users/vinod/.gemini/antigravity-ide/brain/6e043b93-d251-4a27-98f8-8148321dcf2a/walkthrough.md).

---

## Critical Workspace Rule Violations (Remediated)

### 1. Violation of Rule 2: Multi-Tenant Isolation & Owner Scoping

* **Rule Requirement**: 
  > *"Never use `LIMIT 1` arbitrary fallback queries to resolve tenant owners in HTTP handlers. If a tenant company or owner cannot be resolved from the authenticated context, fail explicitly with HTTP `401 Unauthorized` or `500 Internal Server Error`."*
* **Violation Location**: [cmd/server/main.go#L1219-L1226](file:///d:/TALLY_PROJECTS/business_data_view/cmd/server/main.go#L1219-L1226)
* **Code Detail**:
  ```go
  if ok && userID != uuid.Nil {
      rows, err = pool.Query(r.Context(), `SELECT ... WHERE owner_user_id = $1 AND is_deleted = FALSE ...`, userID)
  } else {
      rows, err = pool.Query(r.Context(), `SELECT ... WHERE is_deleted = FALSE ...`)
  }
  ```
* **Impact**: When `userID` is unauthenticated or `uuid.Nil`, `handleGetCompanies` falls back to querying all companies across all tenants, causing a multi-tenant data leak.

---

### 2. Violation of Rule 4: API Security & Mandatory Request Body Limits (CWE-400)

* **Rule Requirement**: 
  > *"Every HTTP POST/PUT endpoint reading JSON request bodies MUST wrap `r.Body` with `http.MaxBytesReader(w, r.Body, limitBytes)` (e.g. `8<<20` for master payloads, `1<<20` for AI requests) before decoding JSON to prevent Uncontrolled Resource Consumption and Denial of Service (OOM) attacks."*
* **Violation Location**: [cmd/server/main.go#L591-L608](file:///d:/TALLY_PROJECTS/business_data_view/cmd/server/main.go#L591-L608)
* **Code Detail**:
  `handlePostTombstones` reads POST request bodies containing arrays of `active_guids` directly via `json.NewDecoder(r.Body).Decode(&payload)` WITHOUT wrapping `r.Body` with `http.MaxBytesReader(w, r.Body, limitBytes)`.
* **Impact**: Exposes the tombstone endpoint to Uncontrolled Resource Consumption and memory exhaustion attacks (DoS).

---

### 3. Violation of Rule 5: Paisa-Precision Arithmetic (`apd/v3`)

* **Rule Requirement**: 
  > *"All monetary values in Go must use `github.com/cockroachdb/apd/v3`. Store money in PostgreSQL as `NUMERIC(28,10)` and in DuckDB as `DECIMAL(18,2)`. Never use `float32` or `float64` for accounting arithmetic."*
* **Violation Locations**: 
  - `handleDashboardOverview`: [main.go#L1434](file:///d:/TALLY_PROJECTS/business_data_view/cmd/server/main.go#L1434) (`Amount float64`, `salesRevenue float64`, `netProfit float64`)
  - `handleGetLedgers`: [main.go#L1523-L1524](file:///d:/TALLY_PROJECTS/business_data_view/cmd/server/main.go#L1523-L1524) (`OpeningBalance float64`, `ClosingBalance float64`)
  - `handleGetVouchers`: [main.go#L1597](file:///d:/TALLY_PROJECTS/business_data_view/cmd/server/main.go#L1597) (`Amount float64`)
* **Impact**: Scanning PostgreSQL `NUMERIC` database columns directly into Go `float64` primitives introduces binary floating-point rounding inaccuracies on currency amounts.

---

### 4. Violation of Rule 6: SQL REPL Query Guard Hardening

* **Rule Requirement**: 
  > *"Security guards validating user-supplied SQL queries (`IsQueryAllowed`) MUST enforce strict word boundaries (`\b(DROP|ALTER|INSERT|UPDATE|DELETE|TRUNCATE|GRANT|REVOKE|SET)\b`) and strip SQL comments (`/*...*/`, `--`) before pattern matching to prevent mutation keyword obfuscation bypasses via tabs, newlines, or comments."*
* **Violation Location**: [internal/repl/repl.go#L183-L214](file:///d:/TALLY_PROJECTS/business_data_view/internal/repl/repl.go#L183-L214)
* **Code Detail**:
  `IsQueryAllowed` runs regex pattern matching against `forbiddenWordRegex` without stripping SQL block comments (`/*...*/`) or line comments (`--`) first.
* **Impact**: User-supplied queries with embedded comments can obfuscate restricted DDL/DML mutation keywords and bypass security checks.

---

### 5. Violation of Rule 8: Observability & Sync Run Telemetry

* **Rule Requirement**: 
  > *"Any sync handler tracking sync executions via `tally.sync_runs` MUST handle error branches by explicitly updating the sync run record's status to `'failed'` before returning HTTP 500 errors to avoid leaving orphaned `'running'` sync runs in observability dashboards."*
* **Violation Location**: [cmd/server/main.go#L290-L295](file:///d:/TALLY_PROJECTS/business_data_view/cmd/server/main.go#L290-L295)
* **Code Detail**:
  ```go
  if err := store.SetCursor(ctx, tx, companyID, "voucher", maxAlterID); err != nil {
      _, _ = pool.Exec(ctx, `UPDATE tally.sync_runs SET finished_at = now(), status = 'failed' ... WHERE id = $1`, syncRunID)
      http.Error(w, "Failed to update sync cursor", http.StatusInternalServerError)
      return
  }
  ```
* **Impact**: `syncRunID` was inserted inside transaction `tx`. Calling `pool.Exec` outside `tx` on a separate connection cannot see the uncommitted `syncRunID`. When `tx.Rollback()` runs, 0 rows are updated, leaving telemetry tracking broken.

---

### 6. Violation of Rule 9: Streaming XML Processing for Memory Boundedness

* **Rule Requirement**: 
  > *"Parsing large XML payloads (such as Tally export responses) MUST stream directly from `io.Reader` via `xml.NewDecoder(r)` rather than buffering the entire payload into RAM via `io.ReadAll` or string buffers."*
* **Violation Locations**: 
  - `syncMaster`: [cmd/tally_connector/main.go#L366](file:///d:/TALLY_PROJECTS/business_data_view/cmd/tally_connector/main.go#L366)
  - `syncTombstones`: [cmd/tally_connector/main.go#L194](file:///d:/TALLY_PROJECTS/business_data_view/cmd/tally_connector/main.go#L194)
  - `syncCompanies`: [cmd/tally_connector/main.go#L265](file:///d:/TALLY_PROJECTS/business_data_view/cmd/tally_connector/main.go#L265)
* **Impact**: Large master collections exported from Tally are buffered entirely into RAM using `io.ReadAll(resp.Body)` before unmarshaling, risking Out-of-Memory (OOM) failures under heavy data loads.

---

### 7. Violation of Rule 12: Frontend Error Propagation & Diagnostic Visibility

* **Rule Requirement**: 
  > *"API client wrappers MUST NOT convert HTTP errors or network timeouts into silent default fallbacks (such as returning `null`, empty arrays `{ data: [] }`, or fake success status `{ status: 'saved' }`). All API errors must be propagated so UI components can display diagnostic error banners and retry affordances rather than silent blank screens."*
* **Violation Locations**:
  - `+layout.ts`: [L22-L23](file:///d:/TALLY_PROJECTS/business_data_view/web/server/src/routes/+layout.ts#L22-L23) (`api.companies.list().catch(() => ({ data: [] }))`)
  - `ledgers/+page.svelte`: [L24-L26](file:///d:/TALLY_PROJECTS/business_data_view/web/server/src/routes/reports/ledgers/+page.svelte#L24-L26) (`.catch(() => { ledgers = []; })`)
  - `vouchers/+page.svelte`: [L22-L24](file:///d:/TALLY_PROJECTS/business_data_view/web/server/src/routes/reports/vouchers/+page.svelte#L22-L24) (`.catch(() => { vouchers = []; })`)
  - `statutory/+page.svelte`: [L19-L21](file:///d:/TALLY_PROJECTS/business_data_view/web/server/src/routes/audit/statutory/+page.svelte#L19-L21) (`.catch(() => { statutory = null; })`)
* **Impact**: Network errors, 404s, and 500s are silently swallowed into empty lists or `null`, hiding diagnostic failure banners from users.

---

### 8. Violation of Rule 14 & Rule 21: Svelte 5 Effect Scoping & Route Completeness Triad

* **Rule Requirements**: 
  - Rule 14: *"Reactive `$effect` blocks triggering API fetches dependent on tenant context (`company_id`) MUST explicitly guard execution (`if (!companyId) return;`)."*
  - Rule 21: *"Every page component under `web/server/src/routes/` MUST implement all three parts of the completeness triad: 1. Real Data Fetch context-guarded `$effect`, 2. Loading State, 3. Error State."*
* **Violation Locations**:
  - [anomalies/+page.svelte#L9-L16](file:///d:/TALLY_PROJECTS/business_data_view/web/server/src/routes/audit/anomalies/+page.svelte#L9-L16): `$effect` invokes `api.anomalies(companyId)` without `if (!companyId) return;` context guard. Missing Loading state and Error state panels.
  - [system-logs/+page.svelte#L1-L25](file:///d:/TALLY_PROJECTS/business_data_view/web/server/src/routes/admin/system-logs/+page.svelte#L1-L25): Completely static stub page without real data fetching, loading state, or error handling.
* **Impact**: Fails the mandatory 3-state completeness triad, leading to un-scoped API calls with empty query parameters on page load.

---

### 9. Violation of Rule 15: Strict TypeScript Data Contract Enforcement

* **Rule Requirement**: 
  > *"Frontend pages and API client wrappers MUST NOT use `any` or untyped generic signatures when domain interfaces exist. All API calls, component props, and reactive state variables MUST be explicitly typed to enforce compile-time safety against backend API schema drift."*
* **Violation Locations**:
  - [anomalies/+page.svelte#L7](file:///d:/TALLY_PROJECTS/business_data_view/web/server/src/routes/audit/anomalies/+page.svelte#L7): `let anomalies = $state<any[]>([]);`
  - [api.ts#L88-L134](file:///d:/TALLY_PROJECTS/business_data_view/web/server/src/lib/api.ts#L88-L134): Response interfaces (`TrialBalanceNode`, `PnLReport`, `BalanceSheetReport`, `AnomalyItem`, `AIDigestResponse`) mismatch the backend JSON response array schemas returned by `cmd/server/main.go`.
* **Impact**: Bypasses compile-time safety, resulting in runtime `undefined` property access errors across reporting pages.

---

### 10. Violation of Rule 20: Prohibition of Client-Side Dev Auth Bypasses

* **Rule Requirement**: 
  > *"Any dev-only anonymous mode MUST be strictly controlled by server environment variables (`ALLOW_DEV_ANONYMOUS=true`) and print a loud security warning on startup."*
* **Violation Location**: [internal/store/tenant.go#L36-L39](file:///d:/TALLY_PROJECTS/business_data_view/internal/store/tenant.go#L36-L39)
* **Code Detail**:
  `if userID == uuid.Nil { return true, nil }`
* **Impact**: `ValidateUserCompanyAccess` bypasses company access validation unconditionally for `uuid.Nil` without checking whether `ALLOW_DEV_ANONYMOUS=true` is enabled on the server.

---

## Action Plan for Remediation

1. **Enforce Tenant Isolation (Rule 2 & 20)**: Require `owner_user_id` filtering in `handleGetCompanies` and validate `ALLOW_DEV_ANONYMOUS=true` before bypassing access in `ValidateUserCompanyAccess`.
2. **Add Request Body Limits (Rule 4)**: Wrap `r.Body` with `http.MaxBytesReader` in `handlePostTombstones`.
3. **Enforce Paisa Precision (Rule 5)**: Replace `float64` fields in DTO structs with fixed-precision `string` or `apd.Decimal`.
4. **Harden SQL REPL Guard (Rule 6)**: Strip SQL comments (`/*...*/`, `--`) before pattern matching in `IsQueryAllowed`.
5. **Stream Master XML (Rule 9)**: Refactor `syncMaster` to use `xml.NewDecoder(r)` directly from the HTTP response stream.
6. **Implement Completeness Triad & Types (Rules 12, 14, 15, & 21)**: Update API interfaces in `lib/types.ts` to match backend payloads, add context guards (`if (!companyId) return;`), and render inline diagnostic error banners across all Svelte routes.
