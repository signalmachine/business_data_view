# Implementation Plan v2: Refactoring `cmd/server/main.go`

**Document Status:** Implemented & Verified  
**Target Path:** `docs/pending/server_main_refactoring_plan_v2.md`  
**Supersedes:** `docs/pending/server_main_refactoring_plan.md`  
**Date:** 2026-07-30

---

## 1. Overview & Goal

`cmd/server/main.go` is 1,729 lines. It contains the server's entire composition root, all HTTP
handlers, reporting queries, analytics, admin operations, and AI digest logic in a single file.
The goal is to decompose it into focused domain files without introducing abstractions, service
layers, or breaking any existing behaviour.

### Guiding Constraints (Non-Negotiable)

1. **No ORM, no service layer, no repository pattern.** Handlers continue to receive
   `*pgxpool.Pool` directly, call `store.*` functions and raw SQL themselves.
2. **Zero API-breaking changes.** All HTTP route paths, query parameter names, and JSON field
   names stay byte-identical.
3. **Test package constraint (critical).** Both `server_test.go` and `server_e2e_test.go` are in
   `package main` and call unexported `handleXxx` functions directly. These tests **must not be
   broken**. The strategy for handling this is detailed in §4.
4. **No bug fixes bundled with the refactor.** The F-03 apd condition flag issue and the
   PostTombstones stale-err quirk are real bugs, but mixing correctness fixes into a structural
   refactor creates noise and makes blame harder. Each bug will be addressed in its own dedicated
   commit after the refactor is complete and green.
5. **Workspace rule compliance throughout.** Rules 1–32 in `AGENTS.md` apply to every file
   produced.

---

## 2. Current State Inventory

| Line Range | What Lives There |
|:---|:---|
| 1–152 | `main()`, `RunMigrations()` |
| 153–209 | `handleAuthStatus`, `handleHealth` |
| 211–352 | `handlePostVouchers` |
| 354–540 | `handlePostLedgers`, `handlePostStockItems`, `handlePostGroups`, `handlePostGodowns` |
| 542–751 | `handlePostCompanies`, `handlePostTombstones`, `handleGetSyncStatus` |
| 753–939 | `handleTrialBalance`, `handlePnL`, `handleBalanceSheet` |
| 941–1196 | `handleAnomalies`, `handleAIDigest` |
| 1198–1475 | `handleAuthLogin`, `handleGetCompanies`, `handleAdminSyncRuns`, `handleAdminHealthExtended`, `handlePostAdminCredentials` |
| 1477–1729 | `handleDashboardOverview`, `handleGetLedgers`, `handleGetVouchers` |

**Existing files in `cmd/server/` that are NOT touched:**

- `ui.go` — `ServeServerUI()` already in its own file. Stays as-is.
- `server_test.go` — `package main` unit tests. **Must not break.**
- `server_e2e_test.go` — `package main` e2e tests with `//go:build e2e`. **Must not break.**

---

## 3. Target File Structure

```
cmd/server/
├── main.go            <-- Composition root & graceful server lifecycle (~130 lines)
├── migrate.go         <-- RunMigrations() extracted from main.go
├── handlers.go        <-- Unexported shim wrappers → internal/handler (NEW)
├── ui.go              <-- Unchanged. ServeServerUI() already here.
├── server_test.go     <-- Unchanged. package main, calls handler funcs directly.
└── server_e2e_test.go <-- Unchanged. //go:build e2e, package main.

internal/handler/
├── health.go          <-- Health
├── auth.go            <-- AuthStatus, AuthLogin, GetCompanies
├── ingestion.go       <-- PostVouchers, PostLedgers, PostStockItems,
│                          PostGroups, PostGodowns, PostCompanies,
│                          PostTombstones, GetSyncStatus
├── reports.go         <-- TrialBalance, PnL, BalanceSheet,
│                          GetLedgers, GetVouchers, DashboardOverview
├── analytics.go       <-- Anomalies, AIDigest
└── admin.go           <-- AdminSyncRuns, AdminHealthExtended,
                           PostAdminCredentials
```

**Rationale for each domain grouping:**

- **`auth.go`** holds `GetCompanies` because it is the direct post-login company-selection fetch,
  JWT-authenticated with anonymous-mode fallback. It is part of the session lifecycle, not a
  financial report.
- **`reports.go`** holds `DashboardOverview` because it is a read-only financial summary that
  aggregates from `reports.trial_balance` and `reports.pnl`. It is a report, not an audit or
  analytics function.
- **`analytics.go`** holds `Anomalies` and `AIDigest` because both operate against the
  `analytics.*` schema views and represent compliance pattern detection — distinct from standard
  financial reporting.
- **`migrate.go`** extracts `RunMigrations` out of `main.go` so the composition root is purely
  lifecycle wiring with no DSN-manipulation logic embedded in it.

---

## 4. Critical: Test Compatibility Strategy

`server_test.go` (386 lines) and `server_e2e_test.go` (114 lines) are both in `package main`.
They call unexported functions like `handlePostVouchers(nil)`, `handleAIDigest()`,
`handleAuthStatus`, etc. directly. After the refactor these names will not exist in `package main`
unless an explicit bridge is provided.

**Solution: thin shim wrappers in `cmd/server/handlers.go` (new file)**

Create `cmd/server/handlers.go` in `package main`. This file contains one-liner forwarding
functions that delegate to the new `internal/handler` package. The shims are intentionally
**unexported** to preserve the existing test call sites exactly.

```go
// cmd/server/handlers.go
package main

import (
    "net/http"

    "business_data_view/internal/handler"

    "github.com/jackc/pgx/v5/pgxpool"
)

// Shims — keep tests in package main calling the same unexported names.
// These are thin forwarding wrappers with zero logic of their own.

func handleHealth(pool *pgxpool.Pool) http.HandlerFunc {
    return handler.Health(pool)
}
func handleAuthStatus(w http.ResponseWriter, r *http.Request) {
    handler.AuthStatus(w, r)
}
func handleAuthLogin(pool *pgxpool.Pool, jwtSecret []byte) http.HandlerFunc {
    return handler.AuthLogin(pool, jwtSecret)
}
func handleGetCompanies(pool *pgxpool.Pool) http.HandlerFunc {
    return handler.GetCompanies(pool)
}
func handlePostVouchers(pool *pgxpool.Pool) http.HandlerFunc {
    return handler.PostVouchers(pool)
}
func handlePostLedgers(pool *pgxpool.Pool) http.HandlerFunc {
    return handler.PostLedgers(pool)
}
func handlePostStockItems(pool *pgxpool.Pool) http.HandlerFunc {
    return handler.PostStockItems(pool)
}
func handlePostGroups(pool *pgxpool.Pool) http.HandlerFunc {
    return handler.PostGroups(pool)
}
func handlePostGodowns(pool *pgxpool.Pool) http.HandlerFunc {
    return handler.PostGodowns(pool)
}
func handlePostCompanies(pool *pgxpool.Pool) http.HandlerFunc {
    return handler.PostCompanies(pool)
}
func handlePostTombstones(pool *pgxpool.Pool) http.HandlerFunc {
    return handler.PostTombstones(pool)
}
func handleGetSyncStatus(pool *pgxpool.Pool) http.HandlerFunc {
    return handler.GetSyncStatus(pool)
}
func handleTrialBalance(pool *pgxpool.Pool) http.HandlerFunc {
    return handler.TrialBalance(pool)
}
func handlePnL(pool *pgxpool.Pool) http.HandlerFunc {
    return handler.PnL(pool)
}
func handleBalanceSheet(pool *pgxpool.Pool) http.HandlerFunc {
    return handler.BalanceSheet(pool)
}
func handleGetLedgers(pool *pgxpool.Pool) http.HandlerFunc {
    return handler.GetLedgers(pool)
}
func handleGetVouchers(pool *pgxpool.Pool) http.HandlerFunc {
    return handler.GetVouchers(pool)
}
func handleDashboardOverview(pool *pgxpool.Pool) http.HandlerFunc {
    return handler.DashboardOverview(pool)
}
func handleAnomalies(pool *pgxpool.Pool) http.HandlerFunc {
    return handler.Anomalies(pool)
}
func handleAIDigest() http.HandlerFunc {
    return handler.AIDigest()
}
func handleAdminSyncRuns(pool *pgxpool.Pool) http.HandlerFunc {
    return handler.AdminSyncRuns(pool)
}
func handleAdminHealthExtended(pool *pgxpool.Pool) http.HandlerFunc {
    return handler.AdminHealthExtended(pool)
}
func handlePostAdminCredentials(pool *pgxpool.Pool) http.HandlerFunc {
    return handler.PostAdminCredentials(pool)
}
```

This approach:
- Keeps all existing test call sites — `handlePostVouchers(nil)`, `handleAIDigest()`,
  `handleAuthStatus`, etc. — **compiling and running without any modification**.
- Puts zero logic in the shims; if a test catches a bug, it is catching it in `internal/handler`.
- Allows tests to be added later inside `internal/handler/` via `package handler_test` using
  the exported names directly — a natural migration path.
- Can be removed entirely in a future cleanup once the existing test files are updated to call
  `handler.PostVouchers` directly, but that is a separate, deferred task.

---

## 5. Detailed Component Specifications

### 5.1 `cmd/server/main.go` (Composition Root, ~130 lines)

**Responsibilities after refactor (only):**
- `config.LoadEnv()` — Rule 28
- Validate `DATABASE_URL` → `log.Fatalf` if absent — Rule 28
- Call `RunMigrations(migratorDSN)` → `log.Fatalf` on error
- `store.New(ctx, dsn)` + `pool.Ping` startup verification
- Read `JWT_SECRET`, `ALLOW_DEV_ANONYMOUS`, `ALLOW_DEMO_MODE`; validate secret length
- Build `jwtAuth` and `connectorAuth` middleware closures
- `http.NewServeMux()` + register all routes with **identical route declarations** to today
- `ServeServerUI()` SPA handler registration (delegates to `ui.go`, unchanged)
- Launch goroutine with `server.ListenAndServe`
- `signal.NotifyContext` for `SIGINT`/`SIGTERM` → `server.Shutdown` with 10 s timeout

**Does NOT contain:** Any SQL, any handler logic, `RunMigrations`.

---

### 5.2 `cmd/server/migrate.go` [NEW]

Moves `RunMigrations(migratorDSN string) error` verbatim out of `main.go`. This function
performs DSN scheme rewriting (`postgres://` → `pgx5://`) and runs `golang-migrate` with the
embedded `iofs` source. It has no handler logic and does not belong in the composition root.

Package: `main` (stays in `cmd/server/`).

---

### 5.3 `internal/handler/health.go` [NEW]

```go
func Health(pool *pgxpool.Pool) http.HandlerFunc
```

Moved verbatim from `main.go:186–209`. Pings the pool (2 s timeout), queries
`MAX(last_alter_id)` from `tally.sync_cursors`, returns JSON with `status`, `engine`,
`pool_connections`, `alter_id`, `demo_mode`.

**Key imports:** `context`, `encoding/json`, `net/http`, `os`, `time`, `pgxpool`

---

### 5.4 `internal/handler/auth.go` [NEW]

```go
func AuthStatus(w http.ResponseWriter, r *http.Request)
func AuthLogin(pool *pgxpool.Pool, jwtSecret []byte) http.HandlerFunc
func GetCompanies(pool *pgxpool.Pool) http.HandlerFunc
```

All moved verbatim. `GetCompanies` belongs here because it is the direct post-login
company-selection fetch — JWT-authenticated with anonymous-mode fallback logic — part of the
session lifecycle.

**Key imports:** `encoding/json`, `net/http`, `os`, `strings`, `time`, `auth`, `store`, `pgx`,
`pgxpool`, `uuid`, `bcrypt`

---

### 5.5 `internal/handler/ingestion.go` [NEW]

```go
func PostVouchers(pool *pgxpool.Pool) http.HandlerFunc
func PostLedgers(pool *pgxpool.Pool) http.HandlerFunc
func PostStockItems(pool *pgxpool.Pool) http.HandlerFunc
func PostGroups(pool *pgxpool.Pool) http.HandlerFunc
func PostGodowns(pool *pgxpool.Pool) http.HandlerFunc
func PostCompanies(pool *pgxpool.Pool) http.HandlerFunc
func PostTombstones(pool *pgxpool.Pool) http.HandlerFunc
func GetSyncStatus(pool *pgxpool.Pool) http.HandlerFunc
```

All moved verbatim. The four master handlers (`Ledgers`, `StockItems`, `Groups`, `Godowns`) share
the same pattern — `MaxBytesReader` → `WithTenantTx` → loop + ingest → `SetCursor` — and
grouping them together makes the pattern instantly apparent.

**Note on `PostCompanies`:** The current behaviour — `tenantCompanyID == uuid.Nil` → HTTP 401 —
is preserved exactly as per workspace Rules 2 and 27. No logic changes in this refactor.

**Note on `PostTombstones`:** The stale `if err != nil` check (referencing the outer `err`
variable that is `nil` by the time it is evaluated — the actual error is in `txErr`) is preserved
verbatim. It is a pre-existing quirk and will be addressed in a dedicated follow-up commit (see
§7).

**Key imports:** `context`, `encoding/json`, `fmt`, `log`, `net/http`, `time`, `auth`, `store`,
`tallywire`, `tallyxml`, `pgx`, `pgxpool`, `uuid`

---

### 5.6 `internal/handler/reports.go` [NEW]

```go
func TrialBalance(pool *pgxpool.Pool) http.HandlerFunc
func PnL(pool *pgxpool.Pool) http.HandlerFunc
func BalanceSheet(pool *pgxpool.Pool) http.HandlerFunc
func GetLedgers(pool *pgxpool.Pool) http.HandlerFunc
func GetVouchers(pool *pgxpool.Pool) http.HandlerFunc
func DashboardOverview(pool *pgxpool.Pool) http.HandlerFunc
```

All moved verbatim. `DashboardOverview` aggregates from `reports.trial_balance` and `reports.pnl`
— it is a financial read-only summary and belongs alongside the reports it summarises.

**Note on `DashboardOverview`, `GetLedgers`, `GetVouchers`:** Lines 1514, 1521, 1556, 1643 use
`_, _, _ = dec.SetString(str)` — discarding `apd` condition flags, violating workspace Rule 5.
This is a **pre-existing bug preserved verbatim** in this refactor (see §7, Deferred Bug 1).

**Key imports:** `context`, `encoding/json`, `log`, `net/http`, `auth`, `store`, `pgx`, `pgxpool`,
`uuid`, `apd`

---

### 5.7 `internal/handler/analytics.go` [NEW]

```go
func Anomalies(pool *pgxpool.Pool) http.HandlerFunc
func AIDigest() http.HandlerFunc
```

`Anomalies` executes 7 sequential queries against `analytics.*` views inside a single
`WithTenantTx` call. `AIDigest` calls the ADK v2 Vertex AI agent. Both concern compliance
pattern detection against `analytics.*` views and are distinct from the `reports.*` financial
views.

**Key imports:** `encoding/json`, `fmt`, `log`, `net/http`, `agent`, `auth`, `store`, `pgxpool`,
`uuid`

---

### 5.8 `internal/handler/admin.go` [NEW]

```go
func AdminSyncRuns(pool *pgxpool.Pool) http.HandlerFunc
func AdminHealthExtended(pool *pgxpool.Pool) http.HandlerFunc
func PostAdminCredentials(pool *pgxpool.Pool) http.HandlerFunc
```

All moved verbatim. These are system-level operations for administrators: observing sync run
history, extended health diagnostics, and connector credential issuance.

**Key imports:** `crypto/rand`, `crypto/sha256`, `encoding/hex`, `encoding/json`, `log`,
`net/http`, `strings`, `auth`, `store`, `pgxpool`, `uuid`

---

## 6. What Is NOT Changing

| Item | Reason |
|:---|:---|
| All route declarations in `main.go` | Zero API-breaking changes |
| JSON field names in all response structs | Zero API-breaking changes |
| `store.*` call sites inside handlers | SQL-first philosophy preserved |
| `store.WithTenantTx` usage pattern | Correct existing pattern |
| `http.MaxBytesReader` limits on all POST handlers | Rule 4 already satisfied |
| `auth.CompanyIDKey` / `auth.UserIDKey` context keys | Cross-package constants, not touched |
| `ui.go` | Already extracted, stays as-is |
| `server_test.go` / `server_e2e_test.go` | Preserved via shim file (§4) |
| `RunMigrations` logic | Moved verbatim into `migrate.go`, not rewritten |

---

## 7. Bugs Explicitly Deferred to Follow-Up Commits

These are real correctness issues that exist today in `main.go`. They are **intentionally
excluded** from this structural refactor to keep the diff reviewable and change attribution clean.

### Deferred Bug 1 — F-03: `apd` Condition Flag Discarding (Rule 5 Violation)

**Locations (after refactor):** `internal/handler/reports.go` —
`DashboardOverview` (lines 1514, 1521), `GetLedgers` (line 1643), `GetVouchers` (line 1714).

**Current wrong pattern:**
```go
_, _, _ = salesDec.SetString(salesStr)   // discards cond & err — violates Rule 5
```

**Correct pattern (for the follow-up commit):**
```go
cond, err := salesDec.SetString(salesStr)
if err != nil || cond.Any() {
    log.Printf("[Dashboard Error]: invalid decimal %q: cond=%v err=%v", salesStr, cond, err)
    http.Error(w, "Internal server error", http.StatusInternalServerError)
    return
}
```

> Note: The codebase uses `(*apd.Decimal).SetString`, not `apd.NewFromString`. The fix must use
> the former. The v1 plan's fix snippet incorrectly used `apd.NewFromString` — this is corrected
> here.

### Deferred Bug 2 — `PostTombstones` Stale `err` Variable Check

**Location (after refactor):** `internal/handler/ingestion.go` — `PostTombstones`.

After `txErr` is handled at the early-return block, the legacy `if err != nil` check at the
success path references the outer `err` from the `pool.QueryRow(...).Scan(&syncRunID)` call —
which is always `nil` at that point. The spurious check is harmless today but represents a
correctness gap if the variable ever holds a meaningful error in future. To be fixed in a
dedicated commit.

---

## 8. Execution Order

Steps must be done in this sequence to keep the build green at every checkpoint:

| Step | Action | Build Check |
|:---:|:---|:---|
| 1 | Create `internal/handler/` with all 6 files, all exported `PascalCase` names | `go build ./internal/handler` |
| 2 | Create `cmd/server/migrate.go` — cut `RunMigrations` from `main.go`, paste verbatim | `go build ./cmd/server` |
| 3 | Create `cmd/server/handlers.go` — shim wrappers calling `handler.*` | `go build ./cmd/server` |
| 4 | Trim `cmd/server/main.go` — delete moved handler bodies; `mux.Handle(...)` lines stay identical | `go build ./cmd/server` |
| 5 | `go test ./cmd/server/...` | All unit tests green |
| 6 | `go build ./...` | Full workspace green |
| 7 | `go vet ./...` | No new warnings |
| 8 | `go test -race ./cmd/server/... ./internal/handler/...` | Race-free (Rule 23) |

---

## 9. Verification Plan

### Automated
```bash
# Compile check for new handler package
go build ./internal/handler

# Compile check for server binary
go build ./cmd/server

# Unit tests — existing package main tests exercise shims → internal/handler
go test -v -count=1 ./cmd/server/...

# Unit tests for the handler package directly (if any are added)
go test -v -count=1 ./internal/handler/...

# Race detector (Rule 23)
go test -race ./cmd/server/... ./internal/handler/...

# Full workspace
go build ./...
go vet ./...
```

### Manual (dev environment)
1. `GET /health` → `{"status":"healthy",...}` — 200 OK
2. `GET /api/v1/health` → same response (route parity per Rule 31)
3. `POST /api/v1/auth/login` with valid credentials → 200 + JWT token returned
4. `GET /api/v1/reports/trial-balance?company_id=<uuid>` with bearer token → ledger rows returned
5. `POST /api/v1/vouchers` with connector API key → `{"status":"success",...}`
6. SPA loads at `/app/` without any console errors or broken API calls

---

## 10. Risk Assessment

| Risk | Likelihood | Mitigation |
|:---|:---|:---|
| `package main` test breakage from missing unexported names | **Eliminated** | `handlers.go` shim preserves every call site exactly |
| Import cycle (`internal/handler` → `internal/store` / `internal/auth`) | None | Handler imports store/auth; neither imports handler — no cycle possible |
| Middleware wrappers applied to wrong handler during mux rebuild | Low | Route declarations are copy-pasted verbatim; reviewed line-by-line against current `main.go` |
| DTO structs moving across package boundary causing JSON drift | None | All DTO structs are scoped locally inside each handler file; JSON tags unchanged |
| `RunMigrations` DSN logic broken during extraction to `migrate.go` | Low | Moved verbatim — zero rewrite |
| Deferred bugs becoming worse during the mechanical move | None | Code moved verbatim; zero logic changes in this refactor |
| `ui.go` needing changes | None | It is in `package main`, calls `serverui.Handler()` — untouched |
