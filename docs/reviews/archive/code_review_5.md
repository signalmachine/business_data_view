# Code Review #5 — `business_data_view`

**Reviewer:** Antigravity (AI Pair-Programming Assistant)  
**Date:** 2026-07-30  
**Scope:** End-to-end review of Go backend microservices (`cmd/server`, `cmd/tally_connector`, `cmd/admin`, `cmd/repl`), database store & migrations (`internal/store`, `migrations`), XML parsing (`internal/tallyxml`), and Svelte 5 / Vite frontend SPAs (`web/server`, `web/connector`) against the 32 workspace rules in `AGENTS.md`.

---

## Executive Summary

The `business_data_view` monorepo demonstrates a solid architectural foundation: SQL-first PostgreSQL interactions with `pgx/v5`, CockroachDB `apd/v3` for arbitrary-precision decimal monetary arithmetic, embedded migrations and static web assets via `//go:embed` + `iofs`, and modern Svelte 5 SPAs using `$state`, `$derived`, and context-guarded `$effect` blocks.

This review provides a comprehensive analysis of **Go concurrency patterns** in the codebase and highlights **5 specific technical findings** ranging from critical authentication logic bugs to data race vulnerabilities and decimal precision error propagation.

---

## Go Concurrency Usage Report

Go concurrency is employed in a targeted, lightweight, and structured manner across three primary subsystems:

| Subsystem | Construct / Mechanism | File & Location | Purpose & Behavior |
| :--- | :--- | :--- | :--- |
| **Cloud Core Server** | `go func()` + `signal.NotifyContext` + `<-stopCtx.Done()` | [cmd/server/main.go](file:///d:/TALLY_PROJECTS/business_data_view/cmd/server/main.go#L134-L151) | Launches `server.ListenAndServe()` in a background goroutine while main thread blocks on OS signals (`SIGINT`/`SIGTERM`) to initiate graceful HTTP server connection draining (`server.Shutdown`). |
| **API Key Auth Cache** | `sync.Map` (`keyCache`) | [internal/auth/connector_auth.go](file:///d:/TALLY_PROJECTS/business_data_view/internal/auth/connector_auth.go#L26-L77) | Thread-safe concurrent map caching SHA-256 hashed API key resolution results for 60 seconds to eliminate redundant PostgreSQL queries during high-frequency ingestion bursts. |
| **Connector Daemon** | `go p.run(ctx)` | [cmd/tally_connector/service.go](file:///d:/TALLY_PROJECTS/business_data_view/cmd/tally_connector/service.go#L17) | Launches the Windows service background ETL runner. |
| **Control Panel UI** | `go func()` | [cmd/tally_connector/main.go](file:///d:/TALLY_PROJECTS/business_data_view/cmd/tally_connector/main.go#L78-L82) | Launches the local desktop Control Panel HTTP web server listening on port `127.0.0.1:9090`. |
| **Connector ETL Loop** | `select` + `time.Ticker` (`<-ticker.C`, `<-ctx.Done()`) | [cmd/tally_connector/main.go](file:///d:/TALLY_PROJECTS/business_data_view/cmd/tally_connector/main.go#L88-L110) | Event loop driving periodic background sync cycles and exponential retry backoff. |
| **Connector Shared State** | `sync.RWMutex` (`syncStateMu`) | [cmd/tally_connector/main.go](file:///d:/TALLY_PROJECTS/business_data_view/cmd/tally_connector/main.go#L29) | Synchronizes state access (`lastActiveCompany`, `lastCursors`) between background sync loops and local REST handlers in [ui.go](file:///d:/TALLY_PROJECTS/business_data_view/cmd/tally_connector/ui.go). |

---

## Detailed Findings & Issues

### 🔴 CRITICAL / HIGH SEVERITY

#### F-01: Circular Authentication & Auto-Binding Lockout in Pre-Discovery State (Violates Rules #2 & #27)

- **Primary Files:** 
  - [internal/auth/connector_auth.go](file:///d:/TALLY_PROJECTS/business_data_view/internal/auth/connector_auth.go#L60-L80) (Lines 60–80)
  - [cmd/server/main.go](file:///d:/TALLY_PROJECTS/business_data_view/cmd/server/main.go#L561-L564) (Lines 561–564)
- **Rule Reference:** Rule #2 (Pre-Binding Credential Window) & Rule #27 (Real Tally Company Discovery & Auto-Binding)

**Code Snippet:**
```go
// cmd/server/main.go:561-564
if tenantCompanyID == uuid.Nil {
    http.Error(w, "Unauthorized: connector credential must be bound to a company before discovery", http.StatusUnauthorized)
    return
}
```

**Problem:**
1. When a new connector API key is generated before company discovery completes (via `cmd/admin create-connector-key`), `tally.connector_credentials` sets `company_id` to `NULL`.
2. When the connector daemon sends requests to the server using this credential, [ConnectorAuthMiddleware](file:///d:/TALLY_PROJECTS/business_data_view/internal/auth/connector_auth.go#L60) scans `company_id` as `uuid.Nil` and places `uuid.Nil` into `r.Context()`.
3. When the daemon calls `POST /api/v1/masters/companies` during its initial startup cycle to report open companies and trigger auto-binding, line 561 of [handlePostCompanies](file:///d:/TALLY_PROJECTS/business_data_view/cmd/server/main.go#L561) immediately rejects the request with HTTP `401 Unauthorized`.

**Impact:**
Unbound credentials (`company_id IS NULL`) can never perform company discovery or achieve initial auto-binding, rendering newly provisioned connector keys unusable until manually assigned in the database.

**Recommendation:**
In [handlePostCompanies](file:///d:/TALLY_PROJECTS/business_data_view/cmd/server/main.go#L561), when `tenantCompanyID == uuid.Nil`, resolve `owner_user_id` by joining `tally.connector_credentials` with `tally.users` (or via credential owner tracking) rather than failing immediately. Allow valid active credentials to complete initial company discovery and perform auto-binding on `tally.connector_credentials`.

---

#### F-02: Data Race Between Desktop Control Panel Handler and ETL Sync Loop (Violates Rule #23)

- **Primary Files:**
  - [cmd/tally_connector/ui.go](file:///d:/TALLY_PROJECTS/business_data_view/cmd/tally_connector/ui.go#L181-L205) (Lines 181–205)
  - [cmd/tally_connector/main.go](file:///d:/TALLY_PROJECTS/business_data_view/cmd/tally_connector/main.go#L638-L685) (Lines 638–685)
- **Rule Reference:** Rule #23 (Race-Safe Concurrency & Go Race Detector)

**Code Snippet:**
```go
// cmd/tally_connector/ui.go:194-204
syncStateMu.Lock()
if payload.CloudURL != "" { cloudURL = payload.CloudURL }
if payload.APIKey != "" { apiKey = payload.APIKey }
if payload.TallyPort != "" { tallyURL = fmt.Sprintf("http://localhost:%s", payload.TallyPort) }
syncStateMu.Unlock()

// cmd/tally_connector/main.go:638, 668, 197 (concurrently accessed without syncStateMu)
url := fmt.Sprintf("%s/api/v1/sync/status?record_type=%s", cloudURL, recordType) // <-- Unprotected read of cloudURL
```

**Problem:**
`handleLocalConfigSave` in `ui.go` mutates global variables `cloudURL`, `apiKey`, and `tallyURL` under `syncStateMu.Lock()`. However, `fetchCloudCursor`, `postVoucherBatch`, and `syncTombstones` in `main.go` read `cloudURL`, `apiKey`, and `tallyURL` from background sync ticker goroutines without acquiring `syncStateMu.RLock()`.

**Impact:**
Triggers a data race if configuration settings are saved via the desktop control panel UI while a background ETL sync operation is executing.

**Recommendation:**
Wrap all reads of `cloudURL`, `apiKey`, and `tallyURL` in helper functions (or getter methods) protected by `syncStateMu.RLock()`, or pass configuration context explicitly to worker functions.

---

### 🟡 MEDIUM SEVERITY

#### F-03: Systematic Discarding of `apd.NewFromString` Condition Flags (Violates Rule #5)

- **Primary Files:**
  - [internal/store/balance.go](file:///d:/TALLY_PROJECTS/business_data_view/internal/store/balance.go#L21) (Line 21)
  - [internal/store/voucher.go](file:///d:/TALLY_PROJECTS/business_data_view/internal/store/voucher.go#L95) (Lines 95, 121, 188)
  - [internal/tallyxml/parser.go](file:///d:/TALLY_PROJECTS/business_data_view/internal/tallyxml/parser.go#L160) (Lines 160, 322)
  - [internal/service/reconcile.go](file:///d:/TALLY_PROJECTS/business_data_view/internal/service/reconcile.go#L66) (Lines 66, 70, 94, 98)
- **Rule Reference:** Rule #5 (Paisa-Precision Arithmetic & `apd.NewFromString` Condition Flags)

**Code Snippet:**
```go
// internal/store/balance.go:21
amt, _, err := apd.NewFromString(entry.Amount) // <-- Condition flags discarded with '_'
```

**Problem:**
Rule #5 explicitly requires checking the second return value (`apd.Condition`) from `apd.NewFromString` for numeric flags (`Inexact`, `Overflow`, `Underflow`, `NaN`, `InvalidOperation`). Across `balance.go`, `voucher.go`, `parser.go`, and `reconcile.go`, condition flags are discarded using `_`.

**Impact:**
Risk of unhandled numeric inexactness or arithmetic underflow/overflow when parsing string amounts into `apd.Decimal`.

**Recommendation:**
Update decimal conversion helpers to inspect condition flags:
```go
d, cond, err := apd.NewFromString(s)
if err != nil || cond.Any() {
    return nil, fmt.Errorf("invalid decimal amount %q (cond: %v): %w", s, cond, err)
}
```

---

#### F-04: Silent Error Swallowing in Connector Desktop UI API Wrapper (Violates Rule #12)

- **Primary File:** [web/connector/src/lib/connector_api.ts](file:///d:/TALLY_PROJECTS/business_data_view/web/connector/src/lib/connector_api.ts#L9-L34) (Lines 9–34)
- **Rule Reference:** Rule #12 (Frontend Error Propagation & Diagnostic Visibility)

**Code Snippet:**
```typescript
// web/connector/src/lib/connector_api.ts:14-23
} catch {
    return {
        tally_connected: false,
        tally_url: 'http://localhost:9000',
        cloud_api_online: false,
        cloud_url: 'http://localhost:8080',
        active_company: 'Searching for Tally Prime...',
        books_start_date: '-'
    };
}
```

**Problem:**
`fetchConnectorStatus` and `fetchCursors` catch HTTP/network errors and return hardcoded fallback objects and empty arrays `[]` instead of propagating errors to the calling UI components.

**Impact:**
Masks underlying local control panel communication failures or port bind errors, giving false UI feedback.

**Recommendation:**
Propagate exceptions or return structured error responses so UI views can display actionable diagnostic alerts.

---

### 🔵 LOW SEVERITY

#### F-05: Missing `http.MaxBytesReader` Body Limit on Local Control Panel Endpoint (Violates Rule #4)

- **Primary File:** [cmd/tally_connector/ui.go](file:///d:/TALLY_PROJECTS/business_data_view/cmd/tally_connector/ui.go#L181-L192) (Lines 181–192)
- **Rule Reference:** Rule #4 (Mandatory Request Body Limits)

**Problem:**
`handleLocalConfigSave` reads JSON bodies directly via `json.NewDecoder(r.Body).Decode(...)` without wrapping `r.Body` in `http.MaxBytesReader(w, r.Body, 1<<20)`.

**Impact:**
Leaves the local desktop control panel endpoint on port `:9090` vulnerable to un-bounded payload memory allocation.

**Recommendation:**
Wrap `r.Body` with `http.MaxBytesReader(w, r.Body, 1<<20)` prior to JSON parsing.

---

## Workspace Rules Compliance Matrix

| Rule # | Topic | Status | Notes |
| :--- | :--- | :--- | :--- |
| **Rule #1** | Transaction & Savepoint Safety | **PASS** | `DBTX` interface explicitly excludes `CopyFrom`. |
| **Rule #2** | Multi-Tenant Isolation | **FAIL** | Issue F-01: Pre-binding credential lockout in `handlePostCompanies`. |
| **Rule #3** | Embedded Assets & Path Independence | **PASS** | `//go:embed` used for all SQL migrations and static UI files. |
| **Rule #4** | API Security & Request Body Limits | **PARTIAL** | Core server endpoints pass; connector UI missing `MaxBytesReader` (Issue F-05). |
| **Rule #5** | Paisa-Precision Decimal Arithmetic | **FAIL** | `apd.NewFromString` condition flags discarded across multiple packages (Issue F-03). |
| **Rule #6** | SQL REPL Query Guard Hardening | **PASS** | Word boundary regex enforces read-only query bounds. |
| **Rule #7** | Sync Cursors & Tombstones | **PASS** | Master entities contain `alter_id` and `is_deleted` flags. |
| **Rule #8** | Observability Telemetry | **PASS** | `sync_runs` tracking correctly records status lifecycle. |
| **Rule #9** | Streaming XML Processing | **PASS** | `tallyxml` uses streaming `xml.NewDecoder`. |
| **Rule #10** | Double-Entry Balance Invariants | **PASS** | Enforced via application validation and database triggers. |
| **Rule #11** | Frontend Auth & Route Guards | **PASS** | SvelteKit layouts enforce JWT token checking and redirects. |
| **Rule #12** | Frontend Error Propagation | **FAIL** | Connector API client swallows status errors (Issue F-04). |
| **Rule #13** | Financial Statement Integrity | **PASS** | Totals derived dynamically from reactive state bindings. |
| **Rule #14** | Svelte 5 Effect Scoping | **PASS** | `$effect` blocks context-guarded; `onMount` used for window keydown listeners. |
| **Rule #15** | TypeScript Contract Typing | **PASS** | Strict interfaces defined in `lib/types.ts`. |
| **Rule #16** | Daemon Startup Credentials | **PASS** | `log.Fatalf` triggered if mandatory credentials are missing. |
| **Rule #17** | Account Bootstrapping CLI | **PASS** | Admin CLI provides dedicated `create-user` subcommand. |
| **Rule #18** | Cryptographic Secret Delivery | **PASS** | SHA-256 key hashing with single-time display in CLI. |
| **Rule #19** | Global 401 Interceptor | **PASS** | Server API client purges token and redirects on 401. |
| **Rule #20** | Dev Auth Bypasses | **PASS** | Environment variable gated (`ALLOW_DEV_ANONYMOUS`). |
| **Rule #21** | Frontend Completeness Triad | **PASS** | Pages include data fetch, loading spinners, and diagnostic error panels. |
| **Rule #22** | Multi-Tenant Data Isolation Tests | **PASS** | Integration tests assert multi-tenant isolation. |
| **Rule #23** | Race-Safe Concurrency | **FAIL** | Unprotected global state in connector config save (Issue F-02). |
| **Rule #24** | Build Tag Discipline | **PASS** | Integration tests guarded with `//go:build integration`. |
| **Rule #25** | Watermark Monotonicity | **PASS** | Cursors advance monotonically per tenant. |
| **Rule #26** | Dual-Frontend Separation | **PASS** | Server SPA (JWT) and Connector SPA (API Key) auth strictly separate. |
| **Rule #27** | Real Tally Company Discovery | **FAIL** | Auto-binding blocked by initial 401 check (Issue F-01). |
| **Rule #28** | Environment DB Configuration | **PASS** | `DATABASE_URL` strictly environment-driven with fatal startup check. |
| **Rule #29** | Process Tree Control | **PASS** | Shutdown context handles graceful socket draining. |
| **Rule #30** | Tally Master XML Parsing | **PASS** | Handles nested `<NAME.LIST>` XML structures. |
| **Rule #31** | REST Endpoint Parity | **PASS** | Health checks registered on `/health` and `/api/v1/health`. |
| **Rule #32** | PostgreSQL RLS Scoping | **PASS** | `WithTenantTx` sets `SET LOCAL app.company_id`. |

---

## ⚠️ IMPORTANT NOTE — Post-Review Codebase Validation (2026-07-30)

Each finding above was validated directly against the codebase. Results and corrections are recorded here.

---

### F-01: Pre-Discovery 401 Lockout — FALSE POSITIVE

**Validation result:** The 401 at [`main.go:561-564`](file:///d:/TALLY_PROJECTS/business_data_view/cmd/server/main.go#L561-L564) is **correct by design** and must not be changed.

**Reasoning:** The recommendation in this finding — "resolve `owner_user_id` by joining `tally.connector_credentials` with `tally.users`" — would introduce exactly the arbitrary user fallback query that **Workspace Rule 2** (Pre-Binding Credential Window) explicitly prohibits (`SELECT id FROM tally.users LIMIT 1` style resolution). When a credential has `company_id IS NULL`, the correct response is HTTP `401 Unauthorized` with a message instructing the connector to complete company discovery first. The auto-binding flow in Rule 27 is initiated by a different mechanism, not by allowing unbound credentials through the `POST /api/v1/masters/companies` guard.

**Action:** Close as invalid. No code change required.

---

### F-02: Data Race on `cloudURL` / `apiKey` / `tallyURL` — CONFIRMED

**Validation result:** Confirmed. `syncStateMu` in [`main.go`](file:///d:/TALLY_PROJECTS/business_data_view/cmd/tally_connector/main.go) is only ever locked to guard `lastActiveCompany` (L137–139) and `lastCursors` (L148–150, L159–161). The three package-level config variables `cloudURL`, `apiKey`, and `tallyURL` are **written** under `syncStateMu.Lock()` in [`ui.go:194-204`](file:///d:/TALLY_PROJECTS/business_data_view/cmd/tally_connector/ui.go#L194-L204) but **read at 18 call sites** in `main.go` (L197, L232, L248, L249, L276, L330, L336, L337, L382, L552, L558, L559, L592, L638, L643, L644, L668, L682, L683) from the background ETL goroutine **without `syncStateMu.RLock()`**. This is a real data race.

**Action required:** Wrap all reads of `cloudURL`, `apiKey`, and `tallyURL` inside the ETL goroutine functions in `syncStateMu.RLock()` / `syncStateMu.RUnlock()`, or introduce typed getter functions that acquire the read lock internally.

---

### F-03: `apd.NewFromString` Condition Flags Discarded — CONFIRMED, SCOPE WIDER THAN REPORTED

**Validation result:** All four files cited are confirmed violations. Additionally, the review **missed two more locations**:

- **`internal/store/multisource.go`** — 5 violation sites (L15, L72, L79, L86, L165): `grossAmt, _, err := apd.NewFromString(...)` — condition discarded.
- **`internal/repl/repl.go:143-146`** — 4 violation sites with the most severe pattern: `open, _, _ := apd.NewFromString(...)` — **both `cond` and `err` are discarded** simultaneously with `_, _`. This means numeric parse errors are completely silenced in the REPL ledger display.

**One file is already compliant:** [`internal/store/ledger.go:75,91`](file:///d:/TALLY_PROJECTS/business_data_view/internal/store/ledger.go#L75) correctly checks `cond`: `dec, cond, err := apd.NewFromString(...); if err == nil && !cond.Any() { ... }`. This is the pattern all other sites must follow.

**Complete list of violation files:**

| File | Violation Sites |
|:---|:---|
| `internal/store/balance.go` | L21 |
| `internal/store/voucher.go` | L95, L96, L121, L188, L221, L230, L271, L275, L279, L289, L293, L297 |
| `internal/tallyxml/parser.go` | L160, L322 |
| `internal/service/reconcile.go` | L66, L70, L94, L98 |
| `internal/store/multisource.go` *(missed in review)* | L15, L72, L79, L86, L165 |
| `internal/repl/repl.go` *(missed in review — also discards `err`)* | L143, L144, L145, L146 |

**Action required:** Update all violation sites to the compliant pattern: `d, cond, err := apd.NewFromString(s); if err != nil || cond.Any() { return ..., fmt.Errorf(...) }`. Fix `repl.go` separately as it additionally discards `err`.

---

### F-04: Silent Error Swallowing in `connector_api.ts` — CONFIRMED (partial)

**Validation result:** Confirmed for `fetchConnectorStatus` and `fetchCursors` only.

- [`connector_api.ts:14-23`](file:///d:/TALLY_PROJECTS/business_data_view/web/connector/src/lib/connector_api.ts#L14-L23): `fetchConnectorStatus` catches all errors and returns a hardcoded fake-status object with `active_company: 'Searching for Tally Prime...'` — masks real failures.
- [`connector_api.ts:31-33`](file:///d:/TALLY_PROJECTS/business_data_view/web/connector/src/lib/connector_api.ts#L31-L33): `fetchCursors` catches all errors and returns `[]` — masks real failures.
- **Not a violation:** `triggerManualBackfill` (L43-44), `triggerTombstoneSweep` (L54-57), and `saveConfig` (L71-72) correctly return `{ ok: false, error: err?.message }` on failure.

**Action required:** Refactor `fetchConnectorStatus` and `fetchCursors` to propagate errors so UI components can render diagnostic alerts rather than fake "searching" states.

---

### F-05: Missing `MaxBytesReader` in `handleLocalConfigSave` — CONFIRMED

**Validation result:** Confirmed. [`ui.go:188`](file:///d:/TALLY_PROJECTS/business_data_view/cmd/tally_connector/ui.go#L188) calls `json.NewDecoder(r.Body).Decode(&payload)` with no preceding `http.MaxBytesReader` call. The handler is reachable from the local control panel on `127.0.0.1:9090`.

**Action required:** Add `r.Body = http.MaxBytesReader(w, r.Body, 1<<20)` before the `json.NewDecoder` call.

---

### Revised Finding Summary

| Finding | Original Severity | Validation Result | Action |
|:---|:---|:---|:---|
| **F-01** Pre-discovery 401 lockout | 🔴 Critical | ⚪ **False Positive** — current behaviour is correct per Rules 2 & 27 | Close as invalid |
| **F-02** Data race on config vars | 🔴 Critical | ✅ **Confirmed** — 18 unprotected read sites in ETL goroutine | Fix with `RLock()` or getter functions |
| **F-03** `apd` condition flags | 🟡 Medium | ✅ **Confirmed + wider scope** — 2 additional files missed; `repl.go` also discards `err` | Fix all 6 files |
| **F-04** Silent error swallow | 🟡 Medium | ✅ **Confirmed (partial)** — only `fetchConnectorStatus` and `fetchCursors`; other functions are compliant | Fix 2 functions |
| **F-05** Missing `MaxBytesReader` | 🔵 Low | ✅ **Confirmed** — bare `r.Body` decode in `handleLocalConfigSave` | Add `MaxBytesReader` |
