# Developer Guide 10: Testing, Quality & Developer Tooling

**Target Audience:** Software Engineers, QA Automation Engineers, and DevOps Engineers.  
**Scope:** Testing architecture, Go build tag discipline (`unit`, `//go:build integration`, `//go:build e2e`), live Tally Prime HTTP sync integration suite (`tests/live`), Go race detector compliance (`go test -race`), developer diagnostic tooling (`cmd/repl`, `cmd/admin`), database verification scripts (`scripts/check_*`), and CI quality standards.

---

## 1. Testing Architecture & Build Tag Discipline

The monorepo categorizes tests into distinct execution tiers to ensure fast local developer feedback while maintaining deep end-to-end coverage in CI workflows.

```
┌────────────────────────────────────────────────────────────────────────┐
│                        TESTING ARCHITECTURE TIERS                      │
│                                                                        │
│   Tier 1: Unit Tests (Untagged - Default)                              │
│   - Fast, in-memory (< 2 seconds)                                      │
│   - APD balance arithmetic, XML parsing, DTO wire contracts           │
│   - Command: go test ./...                                             │
│                                                                        │
│   Tier 2: Database Integration Tests (//go:build integration)         │
│   - Requires live PostgreSQL instance (TEST_DATABASE_URL)             │
│   - Raw store functions, multi-tenant RLS, deferred balance triggers   │
│   - Command: go test -tags integration ./...                           │
│                                                                        │
│   Tier 3: E2E Pipeline Tests (//go:build e2e)                          │
│   - Full HTTP pipeline, auth middleware, sync runs, reports           │
│   - Command: go test -tags e2e ./...                                   │
│                                                                        │
│   Tier 4: Live Tally Prime Sync Suite (RUN_LIVE_TALLY=true)             │
│   - Connects to active Tally Prime desktop instance (:9000)            │
│   - Verifies 100% count fidelity, Trial Balance, & tombstone sweeps   │
│   - Command: $env:RUN_LIVE_TALLY="true"; go test -tags integration ... │
└────────────────────────────────────────────────────────────────────────┘
```

> [!CAUTION]
> Untagged unit tests (`go test ./...`) **must not** make external network calls (dial PostgreSQL, call Tally Prime XML HTTP port 9000, or invoke Vertex AI). Tests requiring external services must carry `//go:build integration` or `//go:build e2e` tags.

---

## 2. Test Command Reference

### 2.1 Fast In-Memory Unit Tests
Executes unit tests covering `apd` double-entry math, streaming XML parsing, wire DTO serialization, and synthetic voucher builders:

```bash
go test -v ./...
```

### 2.2 Database Integration & E2E Suites
Pass `TEST_DATABASE_URL` to run against a dedicated local test PostgreSQL instance:

```bash
# Windows PowerShell
$env:TEST_DATABASE_URL="postgres://postgres:postgres@localhost:5432/business_data_view_test?sslmode=disable"
go test -tags "integration e2e" -v ./...
```

### 2.3 Live Tally Prime HTTP Sync Integration Suite (`tests/live`)
Verifies 100% count fidelity, 34-digit Trial Balance financial reconciliation, incremental delta sync, and tombstone deletion sweeps against an active local Tally Prime instance:

```bash
# Windows PowerShell
$env:RUN_LIVE_TALLY="true"
$env:TEST_DATABASE_URL="postgres://postgres:postgres@localhost:5432/business_data_view_test?sslmode=disable"
go test -v -tags=integration ./tests/live/...
```

### 2.4 Race Condition Verification (`go test -race`)
All packages across the monorepo **must** pass Go race detector verification without data race warnings:

```bash
go test -race ./...
```

---

## 3. Multi-Tenant Data Isolation Testing Assertions

When writing integration tests for multi-tenant store functions or HTTP handlers, verifying `err == nil` is insufficient.

### Mandatory Test Isolation Pattern:
1. Seed Data for Tenant A (`user_id_A`, `company_id_A`).
2. Seed Data for Tenant B (`user_id_B`, `company_id_B`).
3. Execute mutation or query targeting Tenant A.
4. **Assert Isolation:** Explicitly assert that Tenant B's data records remain completely unaffected and unexposed.

---

## 4. Developer Diagnostic & Bootstrapping Tooling

### 4.1 Admin CLI Account & Credential Bootstrapping (`cmd/admin`)
Used to bootstrap administrative accounts and generate management API credentials:

```bash
# Create initial user account
go run ./cmd/admin create-user --email admin@example.com --password SecureAdminPassword123

# Clear dirty database migration flags (e.g. force version 8)
go run ./cmd/admin migrate-force --version=8

# Create connector API key linked to a user/company
go run ./cmd/admin create-connector-key --email admin@example.com --company-id <company-uuid>
```

### 4.2 Interactive SQL REPL CLI (`cmd/repl`)
Launches a guarded terminal shell for database state inspection:

```bash
go run ./cmd/repl
```

### 4.3 Database Diagnostic Utility Scripts (`scripts/`)

| Script | Purpose | Usage Command |
| :--- | :--- | :--- |
| `scripts/check_tally_stats.go` | Generates comprehensive database statistics, table record counts, company summary, and voucher breakdown reports. | `go run ./scripts/check_tally_stats.go` |
| `scripts/check_db_queries.go` | Quickly inspects table row counts and statutory view validity across PostgreSQL schemas. | `go run ./scripts/check_db_queries.go` |
| `scripts/check_ledger_guids.go` | Verifies ledger GUID matching and parent group mapping consistency. | `go run ./scripts/check_ledger_guids.go` |
| `scripts/check_voucher_lines.go` | Samples voucher lines to verify debit/credit balance side correctness and `NUMERIC(28,10)` formatting. | `go run ./scripts/check_voucher_lines.go` |

---

## 5. Continuous Integration (CI) Standards & Quality Gates

Every pull request or commit must satisfy the following automated quality checks:
1. **Compilation:** `go build ./...` compiles cleanly for all binaries (`server`, `tally_connector`, `admin`, `repl`).
2. **Unit Tests:** `go test ./...` passes in under 5 seconds.
3. **Integration Tests:** `go test -tags "integration e2e" ./...` passes cleanly against a test PostgreSQL database.
4. **Race Safety:** `go test -race ./...` completes with 0 race warnings.
5. **Linting:** Code complies strictly with repository rules (`AGENTS.md`) and Go formatting guidelines (`gofmt`).
