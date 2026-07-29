# Master Implementation Plan: Unified Ledger Monorepo Rebuild

This document defines the master plan for refactoring and rebuilding the synchronization, ingestion, and analytics application. The rebuild follows a **monorepo** pattern, compiling into multiple target executables (connectors and servers) with clean boundaries, utilizing **PostgreSQL** exclusively for both OLTP writes and OLAP reporting/analytics.

The core database is designed as a **Unified Canonical Ledger** (living in the `tally` schema). Tally is treated as just one of many potential data sources (alongside Stripe, Shopify, custom bank feeds, etc.). Any source data is normalized at the ingestion boundary into standard double-entry vouchers.

---

## 1. Core Architectural Boundaries

To ensure security, maintainability, and clean separation of concerns, the application is divided into separate connectors and a unified cloud core:

```
┌────────────────────────────────────────────────────────────────────────┐
│                        MONOREPO SOURCE CODE TREE                       │
│                                                                        │
│   ┌─────────────────────────┐            ┌─────────────────────────┐   │
│   │  cmd/tally_connector/   │            │      cmd/server/        │   │
│   │    (Tally Connector)    │            │     (Cloud Core API)    │   │
│   └────────────┬────────────┘            └────────────┬────────────┘   │
│                │                                      │                │
│                │            ┌────────────────────┐    │                │
│                └───────────>│ internal/tallywire/│<───┘                │
│                             │ (Shared JSON API)  │                     │
│                             └────────────────────┘                     │
└────────────────────────────────────────────────────────────────────────┘
                                     │
                     Builds into     │     Builds into
                     two binaries    │
                ┌────────────────────┴────────────────────┐
                ▼                                         ▼
     ┌─────────────────────┐                   ┌─────────────────────┐
     │ tally_connector.exe │                   │    finance_server   │
     │ (Tally Desktop      │                   │  (Cloud Core App)   │
     │     Connector)      │                   └──────────┬──────────┘
     └──────────┬──────────┘                              │
                │                                         │
     Runs on local Windows                     Runs on Cloud VM
     Talks to Tally XML/HTTP                   API Auth, DB Writes,
     Sends JSON over HTTPS                     PostgreSQL (pgx/v5), Svelte UX, AI
                                               (Ingests Tally, Stripe, etc.)
```

### 1.1 The Tally Connector (`tally_connector.exe`)
* **Objective:** Serve as a stateless ETL courier specifically for local Tally Prime instances.
* **Responsibilities:**
  * Poll Tally Prime's local XML-HTTP server (default `http://localhost:9000`).
  * Query the Cloud API for the active sync cursor (`last_alter_id` for vouchers).
  * Translate Tally XML records into normalized JSON structures.
  * POST JSON payloads to the Cloud Ingestion API.
  * Execute exponential backoffs and retry mechanisms directly if network disruption occurs.
  * *Boundary Rule:* All code dealing directly with Tally XML, local AlterIDs, or local Windows services belongs here.

### 1.2 The Cloud Application (`finance_server`)
* **Objective:** Act as the single source of truth, canonical ledger, analytical engine, and multi-user portal.
* **Responsibilities:**
  * Authenticate incoming connector/client requests (Tally API keys, Stripe Webhook signatures, etc.), verifying credentials and binding them to the correct `company_id` and `owner_user_id`.
  * Validate JSON payloads (e.g., verify that debits and credits balance to zero using side-aware APD arithmetic, check data types).
  * Persist ledger masters and voucher entries into PostgreSQL using native `pgx/v5` (`*pgxpool.Pool` and `pgx.Tx`) with `pgx.CopyFrom` for high-throughput line ingestion and transactional isolation.
  * Expose PostgreSQL-backed analytical views (Trial Balance, P&L, Balance Sheet, compliance anomalies) across all data sources.
  * Expose REST/JSON APIs for reporting, human authentication, and AI-driven conversational agents.
  * Serve the Svelte-based interactive frontend.

---

## 2. Directory Structure of the Monorepo

```
business_data_view/
├── go.mod                     # Root Go module
├── go.sum
├── cmd/
│   ├── tally_connector/       # Tally Connector entry point
│   │   └── main.go            # Compiles to: tally_connector.exe
│   └── server/                # Cloud Server entry point
│       └── main.go            # Compiles to: finance_server (Linux/Docker)
├── internal/
│   ├── tallywire/             # Shared JSON API structures for Tally ingestion
│   ├── stripewire/            # Shared JSON structures for Stripe webhook ingestion
│   ├── tallyxml/              # Connector-only: XML parsers and Tally XML generators
│   ├── store/                 # Server-only: PostgreSQL pgx/v5 DBTX transaction store (Canonical Ledger)
│   │   ├── company.go
│   │   ├── cursor.go
│   │   ├── ledger.go
│   │   └── voucher.go
│   ├── auth/                  # Server-only: Human session and connector key auth
│   └── repl/                  # SHARED: REPL shell for local testing and dev
├── migrations/                # Server-only: Postgres SQL migration files
└── web/                       # Server-only: Svelte web frontend source code
```

---

## 3. Phased Implementation Plan

The rebuild is structured into 8 logical phases, designed to establish the data contract and write path first, followed by analytics, local interface testing, and finally the cloud web portal.

### Phase 1: Database & Schema Design ([01_database_and_schema.md](01_database_and_schema.md))
* **Goal:** Set up multi-tenant relational database schemas in PostgreSQL and define native `pgx/v5` connection pooling with strict double-entry and non-negative amount constraints.
* **Deliverables:** SQL migration scripts (`tally`, `reports`, `analytics`), role separation (`migrator` migration owner vs `app_user` runtime user with `NOSUPERUSER NOBYPASSRLS`), `DEFERRABLE INITIALLY DEFERRED` double-entry balance constraint trigger (`trg_voucher_balance_check`), `SECURITY DEFINER` auto-grant owner trigger (`trg_auto_grant_company_owner`), native `pgx/v5` `DBTX` connection pool (`*pgxpool.Pool`), `party_ledger_guid` stability on `tally.vouchers`, single `hashed_key` primary key on `tally.connector_credentials`, per-master sync cursor table (`tally.sync_cursors`), multi-user access junction table (`tally.company_access`) with dual-scoped RLS policies (`company_id` / `user_id`), ledger `tax_subtype` classification, optimized `(company_id, ledger_guid)` indexes on `voucher_lines`, uniform PostgreSQL Row-Level Security (RLS) policies across all tenant tables, automated RLS structural invariant assertion queries, and diagnostic health check views (`analytics.orphan_voucher_lines`, `analytics.unbalanced_vouchers`).

### Phase 2: Tally Connector ([02_tally_data_connector.md](02_tally_data_connector.md))
* **Goal:** Build the desktop client that extracts Tally XML, converts it to JSON, and coordinates stateless synchronization runs with bounded memory.
* **Deliverables:** Tally XML streaming parsers with strict date validation, XML payload escaping (`xml.EscapeText`), full active GUID universe export (`ActiveVoucherGUIDExport`), HTTP connector client, and chunked streaming daemon loop with exponential backoff retries.

### Phase 3: Cloud Ingestion API & Upsert Store ([03_cloud_ingestion_api.md](03_cloud_ingestion_api.md))
* **Goal:** Expose secure HTTP endpoints to receive voucher/master batches, authenticate connectors, and write idempotently to Postgres.
* **Deliverables:** API key authentication middleware setting session `SET LOCAL app.company_id = $1` GUC in transactions, `http.MaxBytesReader` request payload limits (32MB), high-precision `apd.Context` (precision 34), normalized double-entry line side checks, isolated PostgreSQL `SAVEPOINT` per-voucher batch ingestion error protection, multi-source atomic `ON CONFLICT` PostgreSQL UPSERT functions with deterministic UUID derivation (`IngestVoucher`, `IngestLedger`, `IngestStockItem`, `IngestCompany`) resetting `is_deleted` flags on master updates, complete error propagation across write paths, high-throughput `pgx.CopyFrom` bulk ingestion for voucher lines and child tables (`voucher_bill_allocations`, `voucher_cost_centers`, `voucher_inventory_lines`, `voucher_batch_allocations`), persistent observability tracking (`tally.sync_runs`), sync cursor advancement (`SetCursor`), partial-success response JSON with `rejected` validation arrays, `WithTenantTx` transaction helper, and bulk-optimized tombstone deletion reconciliation (`HandleReconcileTombstones`).

### Phase 4: PostgreSQL Reporting & Compliance Layer ([04_statutory_and_compliance_queries.md](04_statutory_and_compliance_queries.md))
* **Goal:** Implement statutory views, standard ledger books, financial statements (P&L and Balance Sheet), monthly reconcilers, and compliance anomaly checkers natively inside PostgreSQL.
* **Deliverables:** Go monthly reconciler service using native `pgx/v5`, SQL migrations creating PostgreSQL views for standard statements (Day Book, Cash/Bank books, Trial Balance, Sales/Purchase registers, Ledger Vouchers, Profit & Loss `reports.pnl`, Balance Sheet `reports.balance_sheet`) with `COALESCE(g.primary_group, l.parent_group)` safeguards and `is_postdated = false` filtering, signed `opening_balance` convention, and tenant-isolated compliance anomaly check views joined on GUID (`analytics.gst_tax_mismatch`, `analytics.tds_no_pan_violations`, `analytics.related_party_proxies`, `analytics.cash_threshold_violations`, numeric-cast GUID-grouped `analytics.benfords_law_check`, `analytics.same_day_reversals`, and cash-filtered `analytics.structured_payments`).

### Phase 5: REPL Development Interface ([05_repl_development_interface.md](05_repl_development_interface.md))
* **Goal:** Build a robust command-line REPL interface in the monorepo to test, query, and verify the sync logic without a web frontend.
* **Deliverables:** Interactive Go-based REPL shell supporting read-only role (`tally_repl_readonly`) connections via `*pgxpool.Pool` with `google/uuid` support and transaction-scoped `SET LOCAL app.company_id = $1` session state for RLS compliance.

### Phase 6: Cloud Web App & Svelte UI ([06_cloud_reporting_app_and_svelte.md](06_cloud_reporting_app_and_svelte.md))
* **Goal:** Build the multi-user web portal with JWT-based human auth, a Svelte frontend, and AI-driven reporting utilities.
* **Deliverables:** Svelte dashboard, API routes for frontend data fetching (`/api/v1/reports/trial-balance`, `/api/v1/reports/pnl`, `/api/v1/reports/balance_sheet`), user session managers bound to `tally.company_access` permission rules, and Google Go ADK v2 (Vertex AI Gemini) endpoint bindings.

### Phase 7: Migration & Production Deployment Guide ([07_migration_and_deployment_guide.md](07_migration_and_deployment_guide.md))
* **Goal:** Establish production deployment blueprints, automated PostgreSQL migration runners, database performance tuning, and Windows desktop service installation guidelines.
* **Deliverables:** Programmatic Go migration runner (`golang-migrate` with native `pgx/v5`), Docker Compose stack separating `DATABASE_URL` (`app_user`) and `MIGRATION_DATABASE_URL` (`migrator`), server multi-stage Dockerfile, production `postgresql.conf` memory & WAL tuning parameters, continuous backup WAL archiving and Point-in-Time Recovery (PITR) strategy, and Windows Service handler (`kardianos/service`).

### Phase 8: Testing & Automated Verification Suite ([08_testing_and_verification_suite.md](08_testing_and_verification_suite.md))
* **Goal:** Implement unit testing suites, containerized integration test harnesses, and continuous balance verification checks.
* **Deliverables:** APD double-entry arithmetic unit tests, ephemeral PostgreSQL container test harness (`testcontainers-go`) configured with `app_user` role pools, automated RLS invariant assertion tests (`TestRLSInvariants`), synthetic anomaly injection view verification, and continuous paisa-precision audit gates.

### Phase 9: Multi-Source Integration Specification ([09_multi_source_integration_spec.md](09_multi_source_integration_spec.md))
* **Goal:** Define explicit accounting translation specifications for ingesting non-Tally data streams into the canonical ledger.
* **Deliverables:** Technical mapping rules for Stripe (charges, fees, payouts, refunds), Shopify (orders, shipping, sales tax, inventory), and Automated Bank Feeds (inflows, outflows, suspense routing) into balanced double-entry vouchers with standard JSONB metadata envelopes.

---

## 4. Verification & Testing Strategy

To ensure accounting data accuracy to the paisa, the monorepo employs the following verification gates:
1. **Double-Entry Balance Checks:** Any incoming voucher is rejected before hitting Postgres if `SUM(amount) != 0` for its ledger entries.
2. **Table-Driven Integration Tests:** Test suites run against actual running PostgreSQL containers (e.g., via `testcontainers-go`) using `pgx/v5` native connections.
3. **Synthetic Anomaly Injection:** Testing the analytics checks (Phase 4) by purposefully injecting unbalanced, backdated, or out-of-sequence transactions into Postgres and validating that the PostgreSQL views flag them.
4. **REPL Dry-Runs:** The CLI REPL allows running sync cycles in verbose mode, outputting translated JSON payloads to terminal files before sending them to the Cloud API.

