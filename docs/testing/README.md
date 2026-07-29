# Testing Architecture & Reference Guide — Business Data View

Welcome to the testing guide for the **Business Data View** unified accounting ledger monorepo. This directory contains detailed testing specifications, build tag isolation rules, and implementation blueprints for unit, integration, and end-to-end (E2E) testing.

---

## 🏛️ Testing Pyramid & Architecture

The testing strategy follows a tiered architecture to ensure financial data integrity, high-precision double-entry arithmetic, streaming XML parsing reliability, and Row-Level Security (RLS) tenant isolation.

```
                  ┌─────────────────────────────────┐
                  │    End-to-End (E2E) Suites      │
                  │   //go:build e2e (cmd/server)   │
                  └────────────────┬────────────────┘
                                   │
                  ┌────────────────┴────────────────┐
                  │   PostgreSQL Integration Suites │
                  │  //go:build integration         │
                  │  (internal/store, service, etc.)│
                  └────────────────┬────────────────┘
                                   │
         ┌─────────────────────────┴─────────────────────────┐
         │              Fast In-Memory Unit Suites           │
         │  (internal/store, tallyxml, auth, multisource,   │
         │   repl, config, agent, cmd/server)                │
         └───────────────────────────────────────────────────┘
```

---

## 📋 Quick Reference: Commands Cheat Sheet

| Test Scope | Command | Description |
| :--- | :--- | :--- |
| **Unit Tests** (Fast, In-Memory) | `go test -v ./...` | Runs all fast unit tests without database or build tag dependencies (~0.6s execution). |
| **Integration & E2E Tests** | `$env:TEST_DATABASE_URL="postgres://user:pass@localhost:5432/test_db?sslmode=disable"`<br>`go test -tags "integration e2e" -v ./...` | Runs live PostgreSQL integration and E2E HTTP pipeline tests against a test database. |
| **Store Package Integration** | `go test -tags integration -v ./internal/store/...` | Runs database ingestion, master records, tombstones, and RLS tenant isolation tests. |
| **Server E2E Pipeline** | `go test -tags e2e -v ./cmd/server/...` | Runs multi-source HTTP payload ingestion pipeline tests against Cloud Core handlers. |
| **Live Tally Sync Integration** | `$env:RUN_LIVE_TALLY="true"`<br>`go test -v -tags=integration ./tests/live/...` | Runs live end-to-end sync, 100% count fidelity, Trial Balance reconciliation, and tombstone tests against active Tally Prime & PostgreSQL. See [LIVE_SYNC_TESTING.md](file:///d:/TALLY_PROJECTS/business_data_view/docs/testing/LIVE_SYNC_TESTING.md). |
| **Race Condition Verification** | `go test -race ./...` | Verifies concurrent execution safety across all modules using the Go race detector. |

---

## 📁 Package Test Catalog

### 1. `internal/store` (Database Store & Persistence)
* **Unit Tests**:
  * [balance_test.go](file:///d:/TALLY_PROJECTS/business_data_view/internal/store/balance_test.go): `TestValidateDoubleEntry` validates APD decimal precision, balanced split entries, and 1-paisa imbalance rejection.
  * [store_test.go](file:///d:/TALLY_PROJECTS/business_data_view/internal/store/store_test.go): `TestResolveUUID` tests deterministic UUIDv5 derivation from external IDs (Stripe, Shopify, Bank feeds).
  * [voucher_test.go](file:///d:/TALLY_PROJECTS/business_data_view/internal/store/voucher_test.go): Test voucher missing identifier rejection and master record fiscal year validation.
* **Integration Tests (`//go:build integration`)**:
  * [store_integration_test.go](file:///d:/TALLY_PROJECTS/business_data_view/internal/store/store_integration_test.go):
    * `TestIngestVoucher_InsertAndUpdate`: Tests voucher insertion and `alter_id` update handling.
    * `TestIngestLedger_InsertAndUpdate`: Tests ledger master ingestion, state/GSTIN attributes, and `party_type` derivation.
    * `TestIngestStockItem_InsertAndUpdate`: Tests stock item master ingestion and opening balance/value parsing.
    * `TestIngestGroup_And_Godown`: Tests group and godown master creation.
    * `TestIngestCompany_And_Discovery`: Tests company upserts, GSTIN/PAN discovery, and `ReconcileCompanyOpenStatus`.
    * `TestReconcileCompanyOpenStatus_MultiTenantIsolation`: Tests multi-tenant owner scoping ensuring one owner's reconcile does not wipe another owner's company status.
    * `TestIngestGodown_WithAlterIDAndTombstone`: Tests godown master creation with `alter_id` and soft-delete tombstone reconciliation.
    * `TestReconcileTombstones_SuccessPaths`: Tests bulk `is_deleted` tombstoning of deleted vouchers, ledgers, stock items, groups, and godowns.
    * `TestValidateUserCompanyAccess`: Tests tenant company access verification and dev mode bypass (`uuid.Nil`).
    * `TestSyncCursors_SetAndGet`: Tests watermark cursor persistence.
  * [tenant_integration_test.go](file:///d:/TALLY_PROJECTS/business_data_view/internal/store/tenant_integration_test.go): `TestRLS_CrossTenantIsolation` tests PostgreSQL Row-Level Security (`SET LOCAL app.company_id = ...`) ensuring complete cross-tenant boundary isolation.
  * [anomalies_integration_test.go](file:///d:/TALLY_PROJECTS/business_data_view/internal/store/anomalies_integration_test.go): Tests PostgreSQL compliance analytical views (e.g. `analytics.cash_threshold_violations` for Section 40A(3) cash limits).
  * [migrations_integration_test.go](file:///d:/TALLY_PROJECTS/business_data_view/internal/store/migrations_integration_test.go): Tests `golang-migrate` SQL migrations up, down (`m.Down()`), and idempotency.

### 2. `internal/auth` (Authentication & Security)
* [auth_test.go](file:///d:/TALLY_PROJECTS/business_data_view/internal/auth/auth_test.go): Table-driven test suite for `JWTAuthMiddleware` (valid token, missing header dev allowed/disallowed, malformed format, expired token, invalid signature) and `ConnectorAuthMiddleware`.

### 3. `internal/multisource` (Multi-Channel Integrations)
* [multisource_test.go](file:///d:/TALLY_PROJECTS/business_data_view/internal/multisource/multisource_test.go): Table-driven test suite for synthetic voucher construction from Stripe charges, Shopify orders (shipping & tax breakdown, invalid string parsing), and Bank feed inflows/outflows.

### 4. `internal/repl` (Interactive CLI Sanitization)
* [repl_test.go](file:///d:/TALLY_PROJECTS/business_data_view/internal/repl/repl_test.go): Table-driven test suite for `IsQueryAllowed` validating read-only `SELECT` queries, CTEs, multiline SQL, semicolons in string literals, tab/comment whitespace mutation keyword bypass attempts (`SELECT\tSET\t1`, `SELECT/**/DROP`), and rejecting stacked DML/DDL queries.

### 5. `internal/service` (Reconciliation Service)
* [reconcile_test.go](file:///d:/TALLY_PROJECTS/business_data_view/internal/service/reconcile_test.go): Tests `ReconcileMonth` invalid inputs, uninitialized pool error handling, and `TestReconcileMonth_Integration` for matching totals vs mismatch detection.

### 6. `internal/tallyxml` (Streaming Tally XML Parser)
* [parser_test.go](file:///d:/TALLY_PROJECTS/business_data_view/internal/tallyxml/parser_test.go) & [company_test.go](file:///d:/TALLY_PROJECTS/business_data_view/internal/tallyxml/company_test.go): Tests XML streaming voucher parser (`StreamParseVouchers`), split debit amount accumulation, cost center/inventory allocations, signed opening balance parsing, unit rate parsing, TDL envelope generation, and PAN derivation.

### 7. `internal/config` (Environment Configuration Loader)
* [config_test.go](file:///d:/TALLY_PROJECTS/business_data_view/internal/config/config_test.go): `TestLoadEnv` tests custom `.env` file parsing, string quotation handling, missing file behavior, and pre-existing environment variable precedence overrides.

### 8. `internal/agent` (OpenAI Responses API Agent Tooling)
* [agent_test.go](file:///d:/TALLY_PROJECTS/business_data_view/internal/agent/agent_test.go): `TestSchemaFor` tests JSON schema generation (`SchemaFor`) under OpenAI strict mode (`additionalProperties: false`, required fields), `TestNewToolSet` tests tool registration, lookup, and duplicate tool panic enforcement.

### 9. `examples/openai_sdk_helper/agent` (OpenAI Responses SDK Helper Reference)
* [agent_test.go](file:///d:/TALLY_PROJECTS/business_data_view/examples/openai_sdk_helper/agent/agent_test.go): Comprehensive test suite verifying strict JSON schema generation across nested structs, array item schemas, type-array nullability (`[type, null]`), API response status checking (`checkStatus`), output text extraction (`OutputText`), tool parameter ordering, duplicate panic enforcement, and `DisableStrict` tool parameter overrides.

### 10. `cmd/server` (Cloud Core API & E2E Pipeline)
* [server_test.go](file:///d:/TALLY_PROJECTS/business_data_view/cmd/server/server_test.go): Unit tests for HTTP request 401 Unauthorized, 400 Bad Request JSON payload validation, `TestHandleAIDigest_InvalidJSONPayload`, and AI digest fallback handler.
* [server_e2e_test.go](file:///d:/TALLY_PROJECTS/business_data_view/cmd/server/server_e2e_test.go) (`//go:build e2e`): End-to-end HTTP pipeline test posting multi-source voucher payloads and asserting `200 OK` responses + store database persistence.

---

## 🛠️ Environment Configuration for Integration Tests

When running tests marked with `//go:build integration` or `//go:build e2e`, set the `TEST_DATABASE_URL` environment variable pointing to a target test database:

```powershell
# Windows PowerShell
$env:TEST_DATABASE_URL="postgres://postgres:postgres@localhost:5432/business_data_view_test?sslmode=disable"
go test -tags "integration e2e" -v ./...
```

```bash
# Linux / macOS Bash
export TEST_DATABASE_URL="postgres://postgres:postgres@localhost:5432/business_data_view_test?sslmode=disable"
go test -tags "integration e2e" -v ./...
```

*(If `TEST_DATABASE_URL` is omitted, integration tests will gracefully skip without failing the unit test run).*

---

## 📚 Technical Test Specifications

For in-depth live sync architectural details and verification suites, see:
- [LIVE_SYNC_TESTING.md](LIVE_SYNC_TESTING.md) — Live Tally Prime & PostgreSQL sync integration testing guide and specifications.
