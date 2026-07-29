# Implementation Plan: Refactoring `cmd/server/main.go`

**Document Status:** Pending Review  
**Target Path:** `docs/pending/server_main_refactoring_plan.md`  
**Author:** Antigravity (AI Pair-Programming Assistant)  
**Date:** 2026-07-30  

---

## 1. Overview & Goal

Currently, `cmd/server/main.go` spans **1,729 lines of code** and encapsulates all HTTP routing, server lifecycle management, authentication processing, master ingestion, reporting queries, compliance calculation, and AI digest generation.

While functional, having all HTTP handlers in a single binary entry point creates readability friction and violates single-responsibility boundaries.

### Core Objectives
1. **Reduce `cmd/server/main.go` to ~150 lines**: Keep `main.go` strictly as a composition root for environment setup, database pool creation, middleware wrapping, route registration, and graceful HTTP server lifecycle control.
2. **Decompose Handlers into `internal/handler`**: Group related HTTP handlers into focused domain files (`auth.go`, `ingestion.go`, `reports.go`, `audit.go`, `admin.go`).
3. **Preserve SQL-First Philosophy**: No ORMs, no bloated DDD service wrappers, no unnecessary interface abstractions. Handlers continue using `*pgxpool.Pool`, `store.WithTenantTx`, and raw SQL queries.
4. **Fix Existing Security & Precision Bugs**: Address known issues identified in Code Review #5 (F-01 pre-discovery auth lockout and F-03 decimal condition flag checks).
5. **Zero Breaking Changes**: Ensure all HTTP route paths, request/response JSON schemas, and middleware behaviors remain 100% backward compatible.

---

## 2. Target Package Structure

```
cmd/server/
└── main.go                  <-- Composition root & server lifecycle (~150 lines)

internal/handler/
├── admin.go                 <-- Credentials & system health handlers
├── audit.go                 <-- Dashboard overview, GST/TDS, Anomalies & AI Digest handlers
├── auth.go                  <-- Auth status & JWT login handlers
├── health.go                <-- Service health & database ping probe
├── ingestion.go             <-- Vouchers, masters, tombstones & sync status handlers
└── reports.go               <-- Trial Balance, P&L, Balance Sheet & ledger register handlers
```

---

## 3. Detailed Component Decomposition Plan

### 3.1 `cmd/server/main.go` (Composition Root)
- **Responsibilities**:
  - Load environment configuration via `config.LoadEnv()`.
  - Validate mandatory `DATABASE_URL` environment variable.
  - Run database migrations (`RunMigrations`).
  - Initialize PostgreSQL connection pool (`store.New`).
  - Initialize middleware closures (`auth.JWTAuthMiddleware`, `auth.ConnectorAuthMiddleware`).
  - Construct `http.NewServeMux()` and register endpoints.
  - Listen on `PORT` in a goroutine and execute graceful connection draining on `SIGINT`/`SIGTERM`.

### 3.2 `internal/handler/health.go`
- **Functions**:
  - `HandleHealth(pool *pgxpool.Pool) http.HandlerFunc`

### 3.3 `internal/handler/auth.go`
- **Functions**:
  - `HandleAuthStatus(w http.ResponseWriter, r *http.Request)`
  - `HandleAuthLogin(pool *pgxpool.Pool, jwtSecret []byte) http.HandlerFunc`

### 3.4 `internal/handler/ingestion.go`
- **Functions**:
  - `HandlePostVouchers(pool *pgxpool.Pool) http.HandlerFunc`
  - `HandlePostLedgers(pool *pgxpool.Pool) http.HandlerFunc`
  - `HandlePostStockItems(pool *pgxpool.Pool) http.HandlerFunc`
  - `HandlePostGroups(pool *pgxpool.Pool) http.HandlerFunc`
  - `HandlePostGodowns(pool *pgxpool.Pool) http.HandlerFunc`
  - `HandlePostCompanies(pool *pgxpool.Pool) http.HandlerFunc` *(Includes fix for F-01 pre-discovery lockout)*
  - `HandlePostTombstones(pool *pgxpool.Pool) http.HandlerFunc`
  - `HandleGetSyncStatus(pool *pgxpool.Pool) http.HandlerFunc`

### 3.5 `internal/handler/reports.go`
- **Functions**:
  - `HandleGetLedgers(pool *pgxpool.Pool) http.HandlerFunc`
  - `HandleGetVouchers(pool *pgxpool.Pool) http.HandlerFunc`
  - `HandleTrialBalance(pool *pgxpool.Pool) http.HandlerFunc`
  - `HandlePnL(pool *pgxpool.Pool) http.HandlerFunc`
  - `HandleBalanceSheet(pool *pgxpool.Pool) http.HandlerFunc`

### 3.6 `internal/handler/audit.go`
- **Functions**:
  - `HandleDashboardOverview(pool *pgxpool.Pool) http.HandlerFunc`
  - `HandleAnomalies(pool *pgxpool.Pool) http.HandlerFunc`
  - `HandleAIDigest() http.HandlerFunc`

### 3.7 `internal/handler/admin.go`
- **Functions**:
  - `HandleAdminSyncRuns(pool *pgxpool.Pool) http.HandlerFunc`
  - `HandleAdminHealthExtended(pool *pgxpool.Pool) http.HandlerFunc`
  - `HandlePostAdminCredentials(pool *pgxpool.Pool) http.HandlerFunc`

---

## 4. Specific Issue Fixes Integrated in Refactoring

### Fix for F-01: Pre-Discovery Credential Lockout (`HandlePostCompanies`)
In `internal/handler/ingestion.go`, update `HandlePostCompanies` to handle `company_id = NULL` (pre-discovery state):
```go
if tenantCompanyID == uuid.Nil {
    // Resolve owner_user_id from connector_credentials table or credential context
    // rather than rejecting with 401 Unauthorized, enabling initial auto-binding.
}
```

### Fix for F-03: `apd.NewFromString` Condition Flag Inspection
Ensure all decimal parsing in reporting/overview handlers inspect condition flags:
```go
d, cond, err := apd.NewFromString(valStr)
if err != nil || cond.Any() {
    return fmt.Errorf("invalid decimal amount %q (cond: %v): %w", valStr, cond, err)
}
```

---

## 5. Verification & Testing Strategy

### Automated Tests
1. **Compilation & Unit Verification**:
   ```bash
   go build ./cmd/server
   ```
2. **Existing End-to-End Test Suite**:
   ```bash
   go test -v -tags=e2e ./cmd/server/...
   ```
3. **Integration Test Suite**:
   ```bash
   go test -v -tags=integration ./internal/store/...
   ```

### Manual Verification
1. Verify that `POST /api/v1/vouchers` accepts voucher batches cleanly.
2. Verify that `GET /api/v1/reports/trial-balance?company_id=...` renders expected debit/credit nodes.
3. Verify that SPA web UI builds (`web/server/`) load without any API routing errors.

---

## 6. Risk Assessment & Mitigation

| Risk | Likelihood | Mitigation |
| :--- | :--- | :--- |
| Handlers missing middleware wrappers during mux setup | Low | Maintain identical `mux.Handle(...)` route declarations in `cmd/server/main.go`. |
| Unexported struct types causing package boundary issues | Low | Keep request/response DTO structs scoped locally within their respective handler files in `internal/handler/`. |
| Breaking changes to API response format | None | Keep JSON struct tags and field names completely unchanged. |
