# Developer Guide 02: Architecture & Design Philosophy

**Target Audience:** Software Engineers, System Architects, Security Auditors, and Technical Leads working on `business_data_view`.  
**Scope:** Master standalone technical overview covering core engineering philosophy, monorepo architecture, relational domain model, multi-tenant isolation & security, end-to-end data ingestion, multi-source financial processing, Vertex AI LLM agent integration, dual frontend architecture, trade-offs matrix, testing workflows, runtime configuration, directory map, and symbol index.

---

## 1. Core Engineering Philosophy & Fundamental Axioms

The `business_data_view` platform is engineered around a strict set of architectural constraints and design principles aimed at maximum technical correctness, operational reliability, data consistency, and auditability for financial accounting data.

### Application Objective

The Tally Mirror Application maintains a PostgreSQL replica of Tally accounting data that is verifiably identical to Tally as of each completed sync — a point-in-time reconciled guarantee, not a continuous one. Extraction from Tally is comprehensive by design: all business-relevant data is captured up front, so future reporting, compliance, or AI-driven use cases never require re-architecting the sync pipeline. Between sync runs, the mirror may lag behind Tally as edits or deletions occur in the source; at each sync, reconciliation — trial balance comparison followed by deletion detection where needed — restores that verified state.

### 1.1 Fundamental Axioms

1. **Schema-First, SQL-First Development:** The relational database model in PostgreSQL is the primary representation of the financial domain. Application code is built around handwritten raw SQL and [`pgx/v5`](file:///D:/TALLY_PROJECTS/business_data_view/internal/store/store.go#L12-L15), avoiding ORMs, dynamic query builders, or reflection-based persistence.
2. **Explicit Over Magic:** No hidden query generators or magic wrappers. SQL queries, database migrations, and transactional boundaries are handwritten, explicit, and fully visible.
3. **No Service/Repository Wrappers:** No arbitrary DDD-style repository interfaces, abstraction layers, or service wrappers. Database access is handled via targeted helper functions taking a [`DBTX`](file:///D:/TALLY_PROJECTS/business_data_view/internal/store/store.go#L19-L23) interface compatible with both [`*pgxpool.Pool`](file:///D:/TALLY_PROJECTS/business_data_view/internal/store/store.go#L25-L28) and `pgx.Tx`.
4. **Paisa-Precise Money Handling:** Floating-point arithmetic (`float32`/`float64`) for financial figures is strictly forbidden. Monetary figures are stored in PostgreSQL as `NUMERIC(28,10)` and handled in Go using CockroachDB [`apd/v3`](file:///D:/TALLY_PROJECTS/business_data_view/internal/store/balance.go#L8) arbitrary-precision decimal math. All condition flags (`Inexact`, `Overflow`, `Underflow`, `NaN`, `InvalidOperation`) MUST be explicitly validated.
5. **PostgreSQL as Single Source of Truth:** Multi-tenant financial ledger state, sync cursors, tombstones, and statutory reporting views reside strictly within PostgreSQL with Row-Level Security (RLS).
6. **Prioritization Cascade:**
   $$\text{Correctness} \longrightarrow \text{Simplicity} \longrightarrow \text{Maintainability} \longrightarrow \text{Performance} \longrightarrow \text{Cleverness}$$

---

## 2. Monorepo System Architecture & Binaries Topology

`business_data_view` is structured as a Go monorepo containing four primary executable targets ([`cmd/`](file:///D:/TALLY_PROJECTS/business_data_view/cmd)) and modular internal packages ([`internal/`](file:///D:/TALLY_PROJECTS/business_data_view/internal)).

```
┌────────────────────────────────────────────────────────────────────────┐
│                        SYSTEM ARCHITECTURE TOPOLOGY                    │
│                                                                        │
│  ┌─────────────────────────┐             ┌──────────────────────────┐  │
│  │   cmd/tally_connector   │             │        cmd/server        │  │
│  │ (Desktop Courier Daemon)│             │     (Cloud Core API)     │  │
│  └────────────┬────────────┘             └────────────┬─────────────┘  │
│               │                                       │                │
│               │             ┌──────────────────┐      │                │
│               └────────────>│internal/tallywire│<─────┘                │
│                             │(Shared API JSON) │                       │
│                             └──────────────────┘                       │
│  ┌─────────────────────────┐             ┌──────────────────────────┐  │
│  │        cmd/admin        │             │         cmd/repl         │  │
│  │  (Account Bootstrap)    │             │   (Interactive Shell)    │  │
│  └─────────────────────────┘             └──────────────────────────┘  │
└────────────────────────────────────────────────────────────────────────┘
```

### 2.1 Executable Binaries ([`cmd/`](file:///D:/TALLY_PROJECTS/business_data_view/cmd))

| Binary | Source Path | Deployment Context | Primary Responsibilities |
| :--- | :--- | :--- | :--- |
| `server.exe` | [`cmd/server/main.go`](file:///D:/TALLY_PROJECTS/business_data_view/cmd/server/main.go) | Cloud Server / Docker Container | HTTP API engine, JWT & Connector Auth middleware, Postgres connection pooling, embedded migrations (`iofs`), statutory reports, compliance analytics, Vertex AI LLM digests, embedded SvelteKit Web SPA ([`web/server`](file:///D:/TALLY_PROJECTS/business_data_view/web/server)). |
| `tally_connector.exe` | [`cmd/tally_connector/main.go`](file:///D:/TALLY_PROJECTS/business_data_view/cmd/tally_connector/main.go) | Desktop machine with Tally Prime | ETL daemon, TDL XML query execution against Tally Prime (`http://localhost:9000`), streaming parser, watermark tracking, tombstone sweeps, embedded local control panel UI ([`web/connector`](file:///D:/TALLY_PROJECTS/business_data_view/web/connector)), Windows Service runner. |
| `admin.exe` | [`cmd/admin/main.go`](file:///D:/TALLY_PROJECTS/business_data_view/cmd/admin/main.go) | CLI / Server Admin | Administrative account bootstrapping (`create-user`), forced migration recovery (`migrate-force`), credential management, password hashing using `bcrypt`. |
| `repl.exe` | [`cmd/repl/main.go`](file:///D:/TALLY_PROJECTS/business_data_view/cmd/repl/main.go) | Developer CLI | Terminal-based SQL REPL shell, database diagnostics, company status inspection, guarded read-only queries with word boundary regex validation ([`repl.IsQueryAllowed`](file:///D:/TALLY_PROJECTS/business_data_view/internal/repl/repl.go#L216-L246)). |

---

## 3. Relational Domain Model & Database Schema Overview

The database schema in PostgreSQL represents the authoritative relational domain model, managed via embedded raw SQL migrations in [`migrations/`](file:///D:/TALLY_PROJECTS/business_data_view/migrations) (`0001_init.up.sql` through `0010_fix_analytics_postdated_filter.up.sql`) embedded using [`migrations/embed.go`](file:///D:/TALLY_PROJECTS/business_data_view/migrations/embed.go).

### 3.1 PostgreSQL Schemas & Tables

- **Core Accounting & Operations Schema (`tally.*`):**
  - `tally.users`: System user accounts, email/password credentials hashed with `bcrypt`.
  - `tally.companies`: Tenant companies mapped uniquely by `tally_guid`, tracking `currently_open` status and fiscal year bounds.
  - `tally.connector_credentials`: Connector API keys (`hashed_key` stored as SHA-256), linked to `user_id` and bound to `company_id`.
  - `tally.vouchers` & `tally.voucher_lines`: Double-entry financial vouchers and line items (`NUMERIC(28,10)` amounts, `side` debit/credit `TEXT`, `is_deemed_positive` boolean).
  - `tally.ledgers` & `tally.groups`: Master chart of accounts hierarchy and opening balances.
  - `tally.stock_items` & `tally.godowns`: Inventory master records and storage locations.
  - `tally.sync_cursors`: Per-tenant, per-entity `last_alter_id` monotonic watermarks.
  - `tally.sync_runs`: Observability log tracking sync status (`running`, `completed`, `failed`), record counts, and errors.
  - `tally.tombstones`: Active entity GUID tracking to sweep deleted vouchers, ledgers, groups, stock items, or godowns.

- **Statutory Financial Reporting Schema (`reports.*`):**
  - `reports.trial_balance`: Aggregates opening balances, debit totals, credit totals, and net closing balances by ledger and parent group.
  - `reports.pnl`: Computes Profit & Loss income and expenditure hierarchy.
  - `reports.balance_sheet`: Synthesizes Assets, Liabilities, and Capital account balances.

- **Compliance & Anomaly Detection Schema (`analytics.*`):**
  - `analytics.negative_ledger_balances`: Flags accounts violating natural balance orientations (e.g., cash/bank with credit balance).
  - `analytics.cash_vouchers_over_threshold`: Highlights cash transactions exceeding statutory thresholds (e.g. Income Tax limits).
  - `analytics.unused_ledgers` & `analytics.unusual_voucher_amounts`: Audits inactive master ledgers and statistical transaction outliers.

### 3.2 Double-Entry Invariant & Balance Triggers

To guarantee financial correctness, PostgreSQL enforces double-entry balance per statement via `AFTER STATEMENT` triggers (`trg_voucher_balance_check_insert/update/delete`) defined in [`migrations/0001_init.up.sql`](file:///D:/TALLY_PROJECTS/business_data_view/migrations/0001_init.up.sql):
$$\sum \text{Debits} - \sum \text{Credits} = 0$$
Because the triggers evaluate after each statement, ingestion code (`IngestVoucher`) MUST insert all lines for a voucher in a single multi-row `INSERT` statement. If a statement leaves an unbalanced voucher state, PostgreSQL raises a trigger exception and aborts the statement.

---

## 4. Multi-Tenant Security & Authentication Architecture

`business_data_view` implements end-to-end multi-tenant isolation at both the HTTP middleware layer and the database engine layer.

```
┌────────────────────────────────────────────────────────────────────────┐
│                        MULTI-TENANT SECURITY MODEL                     │
│                                                                        │
│  HTTP Request (Bearer JWT / X-Connector-Key + X-Company-GUID)          │
│                                │                                       │
│                                ▼                                       │
│  ┌──────────────────────────────────────────────────────────────────┐  │
│  │ Auth Middleware (auth.JWTAuthMiddleware / ConnectorAuth)        │  │
│  │  - Validates JWT or SHA-256 Hashed Connector Key                 │  │
│  │  - Resolves Owner User ID and Verifies Company GUID Ownership    │  │
│  └─────────────────────────────┬────────────────────────────────────┘  │
│                                │                                       │
│                                ▼                                       │
│  ┌──────────────────────────────────────────────────────────────────┐  │
│  │ store.WithTenantTx (Transaction Handler)                         │  │
│  │  - Opens PostgreSQL Transaction (pgx.Tx)                         │  │
│  │  - Executes: SET LOCAL app.company_id = 'owner_company_uuid'     │  │
│  └─────────────────────────────┬────────────────────────────────────┘  │
│                                │                                       │
│                                ▼                                       │
│  ┌──────────────────────────────────────────────────────────────────┐  │
│  │ PostgreSQL Engine (Row-Level Security ENABLED)                   │  │
│  │  - Policies filter ALL queries using app.company_id              │  │
│  │  - Prevents cross-tenant data leaks at the DB protocol level     │  │
│  └──────────────────────────────────────────────────────────────────┘  │
└────────────────────────────────────────────────────────────────────────┘
```

### 4.1 Dual Authentication Mechanisms

1. **User JWT Bearer Authentication ([`internal/auth/jwt_auth.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/auth/jwt_auth.go)):**
   - Used by the Cloud Web SPA (`web/server`). Claims contain `user_id` and session metadata. Validated per request.
2. **Connector Key Authentication ([`internal/auth/connector_auth.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/auth/connector_auth.go)):**
   - Used by `tally_connector` daemons. Connector sends HTTP header `X-Connector-API-Key` (64-character hex string generated via `crypto/rand`). Accepts `X-Company-ID` or `X-Company-GUID` for target scoping.
   - Server hashes the key with SHA-256 and matches against `tally.connector_credentials.hashed_key`.
   - Uses in-memory key caching for sub-millisecond lookup. When keys are created or revoked, [`auth.ClearKeyCache()`](file:///D:/TALLY_PROJECTS/business_data_view/internal/auth/connector_auth.go#L30-L33) purges cached credentials.

### 4.2 Credential Pre-Binding & Dynamic Discovery

- **Pending State:** Newly generated connector keys start in a pre-discovery state (`company_id IS NULL`).
- **Auto-Binding:** When `tally_connector` executes its first company discovery cycle (`POST /api/v1/masters/companies`), Cloud Core validates tenant ownership, auto-binds `company_id` on the credential record, and purges the key cache.
- **Tenant Isolation via RLS:** All multi-tenant database operations execute inside [`store.WithTenantTx`](file:///D:/TALLY_PROJECTS/business_data_view/internal/store/tenant.go#L14-L33), issuing `SET LOCAL app.company_id = '...'` before query execution.

---

## 5. End-to-End Data Ingestion & Processing Flow

Data flows from desktop Tally Prime installations into PostgreSQL through a structured multi-stage pipeline:

```
┌─────────────────┐       XML / TDL       ┌──────────────────┐
│ Tally Prime     │ ────────────────────> │ tally_connector  │
│ Desktop (:9000) │ <──────────────────── │ (Desktop Courier)│
└─────────────────┘   Polling / Watermark └────────┬─────────┘
                                                   │ HTTPS / JSON
                                                   │ (X-Company-GUID, X-Connector-API-Key)
                                                   ▼
┌────────────────────────────────────────────────────────────┐
│ Cloud Core Server (cmd/server)                             │
│                                                            │
│  1. ConnectorAuthMiddleware (Validate Key & Company GUID)  │
│  2. JsonMaxBytesReader (Limit Request Body Size)           │
│  3. Ingestion Handler (internal/handler/ingestion.go)      │
│  4. Store WithTenantTx (Set app.company_id RLS variable)   │
│  5. Savepoint Loop Batch Insertion                         │
│  6. PostgreSQL Deferred Trigger Balance Verification       │
└──────────────────────────────┬─────────────────────────────┘
                               │
                               ▼
┌────────────────────────────────────────────────────────────┐
│ PostgreSQL Database (Single Source of Truth)               │
│                                                            │
│  - tally.vouchers & tally.voucher_lines                    │
│  - tally.ledgers, tally.groups, tally.stock_items          │
│  - tally.sync_cursors (alter_id watermark tracking)        │
│  - reports.* & analytics.* (Statutory & Compliance Views)  │
└──────────────────────────────┴─────────────────────────────┘
```

### 5.1 Step-by-Step Pipeline Execution

1. **TDL Query Generation:** `tally_connector` issues TDL XML queries to Tally Prime (`http://localhost:9000`) requesting records where `ALTERID > last_alter_id`.
2. **Streaming XML Parser ([`internal/tallyxml`](file:///D:/TALLY_PROJECTS/business_data_view/internal/tallyxml/parser.go)):** XML response is processed directly from `io.Reader` using `xml.NewDecoder`, keeping memory footprint bounded ($\le 32 \text{ MB}$).
3. **Wire DTO Conversion ([`internal/tallywire`](file:///D:/TALLY_PROJECTS/business_data_view/internal/tallywire/types.go)):** Entities map to canonical JSON structs (`VoucherEntry`, `LedgerEntry`, `CompanyEntry`).
4. **HTTPS Transport:** Payloads are posted to `cmd/server` with request body limits enforced via `http.MaxBytesReader`.
5. **Auth & RLS Context:** `ConnectorAuthMiddleware` validates the connector key, resolves `user_id` and `company_id`, and opens a tenant transaction (`store.WithTenantTx`).
6. **Savepoint Loop & Batch Ingestion:** Vouchers insert in savepoint loops (`spTx := tx.Begin()`). Failed individual records trigger savepoint rollback without failing the entire transaction.
7. **Constraint Validation:** Deferred trigger `trg_voucher_balance_check` verifies double-entry balance upon commit.
8. **Monotonic Watermark Advancement:** [`store.SetCursor`](file:///D:/TALLY_PROJECTS/business_data_view/internal/store/cursor.go) updates `tally.sync_cursors` with `MAX(alter_id)` across the batch.

---

## 6. Multi-Source Ingestion Engine (Stripe, Shopify, Bank Feeds)

In addition to Tally Prime ETL, `business_data_view` supports non-Tally external channels via [`internal/multisource`](file:///D:/TALLY_PROJECTS/business_data_view/internal/multisource):

- **Synthetic Voucher Generation:** Stripe charges, Shopify sales orders, and CSV bank feed statements are converted into synthetic double-entry `VoucherEntry` structs.
- **Unified Pipeline Enforcement:** Synthetic vouchers pass through the exact same transactional store functions ([`store.IngestVoucher`](file:///D:/TALLY_PROJECTS/business_data_view/internal/store/voucher.go#L34-L321)), decimal precision checks ([`apd/v3`](file:///D:/TALLY_PROJECTS/business_data_view/internal/store/balance.go#L8)), and deferred database balance triggers as native Tally vouchers.

---

## 7. Vertex AI LLM Agent & Executive Audit Digest Engine

The application includes an AI audit digest service in [`internal/agent`](file:///D:/TALLY_PROJECTS/business_data_view/internal/agent) built using the Google Go ADK v2 (`google.golang.org/adk/v2`) and `google.golang.org/genai`:

- **ADK v2 Runner Architecture:** [`agent.Agent`](file:///D:/TALLY_PROJECTS/business_data_view/internal/agent/agent.go#L16-L22) wraps an LLM agent instance and in-memory runner runtime engine ([`agent.Run`](file:///D:/TALLY_PROJECTS/business_data_view/internal/agent/agent.go#L80-L107)), equipped with helper utilities for structured JSON schemas ([`agent.ResponseSchemaConfig`](file:///D:/TALLY_PROJECTS/business_data_view/internal/agent/structured.go#L11-L16)) and function tool wrappers ([`agent.NewFunctionTool`](file:///D:/TALLY_PROJECTS/business_data_view/internal/agent/tool.go#L10-L19)).
- **Audit Digest Generation:** Triggered via `POST /api/v1/ai/digest` ([`handler.AIDigest`](file:///D:/TALLY_PROJECTS/business_data_view/internal/handler/ai_agent.go#L18-L74)), the handler passes audit anomaly JSON directly in the prompt text to produce executive markdown audit digests.

---

## 8. Frontend Architecture & Web UI

`business_data_view` embeds two independent web frontends compiled into Go binaries via `//go:embed all:dist`:

```
web/
├── server/     -> SvelteKit static SPA (embedded in server.exe)
└── connector/  -> Vite SPA (embedded in tally_connector.exe)
```

### 8.1 Frontends Overview

1. **Server Reporting Portal ([`web/server`](file:///D:/TALLY_PROJECTS/business_data_view/web/server)):**
   - SvelteKit static SPA providing executive dashboards, trial balance, P&L, balance sheet, and compliance analytics UI.
   - **Auth & Route Guards:** Validates JWT bearer tokens. Implements a global 401 interceptor in [`web/server/src/lib/api.ts`](file:///D:/TALLY_PROJECTS/business_data_view/web/server/src/lib/api.ts) that clears expired tokens and redirects using SvelteKit `base` path (`$app/paths`).
2. **Connector Control Panel ([`web/connector`](file:///D:/TALLY_PROJECTS/business_data_view/web/connector)):**
   - Vite SPA running locally on port `:9090`. Uses 64-hex Connector API Key authentication in [`web/connector/src/lib/connector_api.ts`](file:///D:/TALLY_PROJECTS/business_data_view/web/connector/src/lib/connector_api.ts).
3. **Svelte 5 Reactive Framework:**
   - Component state uses Svelte 5 Runes (`$state`, `$derived`, `$effect`).
   - Context-guarded API calls (`if (!companyId) return;`) prevent un-scoped initial requests.
   - All page components implement the route completeness triad: Real Data Fetch, Loading Skeleton, and Diagnostic Error Panel.

---

## 9. Major Architectural Trade-Offs

| Decision | Chosen Approach | Alternative Considered | Rationale & Technical Trade-Off |
| :--- | :--- | :--- | :--- |
| **ORM vs Raw SQL** | Handwritten SQL + [`pgx/v5`](file:///D:/TALLY_PROJECTS/business_data_view/internal/store/store.go) | GORM / Ent / SQLBoiler | Maximizes SQL control, exact execution plans, deferred triggers, and RLS session variable support. Requires manual column scanning. |
| **Transaction Interface** | [`DBTX`](file:///D:/TALLY_PROJECTS/business_data_view/internal/store/store.go#L19-L23) without `CopyFrom` | Standard `*sql.DB` or `CopyFrom` | `CopyFrom` binary protocol corrupts savepoint transaction protocol state in pgx on error. Savepoints use batch parameterized `Exec`. |
| **Money Representation** | [`apd.Decimal`](file:///D:/TALLY_PROJECTS/business_data_view/internal/store/balance.go) + `NUMERIC(28,10)` | `float64` or Minor Units (paisa) | Absolute precision for multi-currency, tax fractions (GST/TDS), and large trial balance aggregations without integer overflow or rounding float errors. |
| **Frontend Embedding** | `//go:embed` Svelte SPAs | Separate Node.js web server | Single-binary deployment (`server.exe` and `tally_connector.exe`), simplified ops, zero external web server dependencies. |
| **Sync Protocol** | Incremental `AlterID` Polling | Real-time Webhooks / Sockets | Tally Prime desktop has no outbound webhook support. Polling `AlterID` watermarks provides robust delta sync with zero data loss. |

---

## 10. Testing Architecture, Quality Enforcement & Developer Tooling

The repository enforces strict testing standards and quality gates:

### 10.1 Build Tag Separation

- **In-Memory Unit Tests (`go test ./...`):** Plain unit tests run fast in memory without external database or network dependencies.
- **Database Integration Tests (`//go:build integration`):** Dials a real PostgreSQL test database (`TEST_DATABASE_URL`) to verify store operations, savepoint loops, and RLS policies.
- **End-to-End Pipeline Tests (`//go:build e2e`):** Tests full HTTP ingestion pipelines from `tally_connector` through `cmd/server` to PostgreSQL.

### 10.2 Quality Gates & Diagnostics

- **Go Race Detector:** All packages MUST pass `go test -race ./...` cleanly.
- **Diagnostic Tooling ([`scripts/`](file:///D:/TALLY_PROJECTS/business_data_view/scripts)):**
  - `check_tally_stats.go`: Inspects ledger and voucher line counts across sync runs.
  - `check_db_queries.go`: Validates SQL query execution plans and index usage.
  - `check_ledger_guids.go` & `check_voucher_lines.go`: Diagnoses ledger GUID integrity and double-entry line balance consistency.

---

## 11. Runtime Configuration & Environment Variables Reference

Configuration is managed via [`internal/config`](file:///D:/TALLY_PROJECTS/business_data_view/internal/config) which reads from environment variables or dedicated `.env` files (Root `.env` for Cloud Server & CLI tools; `cmd/tally_connector/.env` for Desktop Connector daemon):

| Variable | Target Environment File | Scope / Target | Description & Default Value |
| :--- | :--- | :--- | :--- |
| `DATABASE_URL` | Root `.env` | Server / REPL / Seed | PostgreSQL primary connection string (`postgres://user:pass@localhost:5432/finance_platform`). |
| `MIGRATION_DATABASE_URL` | Root `.env` | Migrator | Elevated privilege connection string for applying DDL migrations. |
| `TEST_DATABASE_URL` | Root `.env` | Integration Tests | Isolated database instance for running `//go:build integration` tests. |
| `PORT` | Root `.env` | Cloud Core Server | HTTP listening port for `server.exe` (Default: `8080`). |
| `JWT_SECRET` | Root `.env` | Cloud Core Server | Secret key for signing and verifying user JWT authentication tokens. |
| `ALLOW_DEMO_MODE` | Root `.env` | Cloud Core Server | Boolean flag enabling unauthenticated anonymous read-only access for demo viewing. |
| `GOOGLE_CLOUD_PROJECT` | Root `.env` | AI Agent | GCP Project ID for Vertex AI Gemini agent authentication. |
| `GOOGLE_CLOUD_LOCATION` | Root `.env` | AI Agent | GCP Region location for Vertex AI (e.g. `us-central1`). Mandatory for `agent.NewClient`. |
| `GEMINI_MODEL` | Root `.env` | AI Agent | Vertex AI Gemini model identifier (Default: `gemini-3.6-flash`). |
| `CLOUD_URL` | `cmd/tally_connector/.env` | Tally Connector | Target URL of Cloud Core API (`http://localhost:8080`). |
| `TALLY_URL` | `cmd/tally_connector/.env` | Tally Connector | Local Tally Prime XML HTTP endpoint (`http://localhost:9000`). |
| `CONNECTOR_API_KEY` | `cmd/tally_connector/.env` | Tally Connector | 64-character hex authentication API key matching `tally.connector_credentials`. |

---

## 12. Directory Map & Direct Symbol Index

```
business_data_view/
├── cmd/
│   ├── admin/           -> admin.exe CLI user management & password hashing
│   ├── repl/            -> repl.exe terminal shell & SQL query guard
│   ├── server/          -> server.exe cloud core API, statutory reports, Svelte SPA
│   └── tally_connector/ -> tally_connector.exe Windows Service ETL daemon
├── internal/
│   ├── agent/       -> Vertex AI Gemini LLM agent client & tools
│   ├── auth/        -> JWT & Connector API key middleware, ClearKeyCache
│   ├── config/      -> Config struct & environment parser
│   ├── handler/     -> Ingestion, Reports, Analytics, Admin, Health HTTP handlers
│   ├── multisource/ -> Stripe, Shopify, BankFeed synthetic voucher builders
│   ├── repl/        -> SQL query evaluator & IsQueryAllowed security guard
│   ├── service/     -> ReconcileService monthly balance reconciliation
│   ├── store/       -> Store, DBTX, WithTenantTx, IngestVoucher, IngestLedger
│   ├── tallywire/   -> VoucherEntry, LedgerEntry, CompanyEntry DTOs
│   └── tallyxml/    -> StreamParseVouchers, ParseCompanyDiscovery streaming XML
├── migrations/      -> Embedded SQL migrations (0001_init.up.sql - 0010_fix_analytics_postdated_filter.up.sql)
├── scripts/         -> Diagnostic shell utilities (check_tally_stats, check_db_queries, etc.)
├── tests/           -> Live Tally Prime and integration test suites
└── web/
    ├── server/      -> Reporting Portal SvelteKit SPA (embedded in server.exe)
    └── connector/   -> Local Control Panel Vite SPA (embedded in tally_connector.exe)
```

### 12.1 Direct Code Symbol Index

- **Database Store & Transactions:** [`store.Store`](file:///D:/TALLY_PROJECTS/business_data_view/internal/store/store.go#L26-L28), [`store.DBTX`](file:///D:/TALLY_PROJECTS/business_data_view/internal/store/store.go#L19-L23), [`store.WithTenantTx`](file:///D:/TALLY_PROJECTS/business_data_view/internal/store/tenant.go#L14-L33), [`store.ValidateDoubleEntry`](file:///D:/TALLY_PROJECTS/business_data_view/internal/store/balance.go#L12-L43), [`store.IngestVoucher`](file:///D:/TALLY_PROJECTS/business_data_view/internal/store/voucher.go#L34-L321).
- **Authentication & Security:** [`auth.JWTAuthMiddleware`](file:///D:/TALLY_PROJECTS/business_data_view/internal/auth/jwt_auth.go#L25-L79), [`auth.ConnectorAuthMiddleware`](file:///D:/TALLY_PROJECTS/business_data_view/internal/auth/connector_auth.go#L35-L113), [`auth.ClearKeyCache`](file:///D:/TALLY_PROJECTS/business_data_view/internal/auth/connector_auth.go#L30-L33).
- **XML Parsing & Wire Contracts:** [`tallyxml.StreamParseVouchers`](file:///D:/TALLY_PROJECTS/business_data_view/internal/tallyxml/parser.go), [`tallyxml.ParseCompanyDiscovery`](file:///D:/TALLY_PROJECTS/business_data_view/internal/tallyxml/company.go), [`tallywire.VoucherEntry`](file:///D:/TALLY_PROJECTS/business_data_view/internal/tallywire/types.go#L57-L76).
- **HTTP Handlers:** [`handler.PostVouchers`](file:///D:/TALLY_PROJECTS/business_data_view/internal/handler/ingestion.go#L20), [`handler.TrialBalance`](file:///D:/TALLY_PROJECTS/business_data_view/internal/handler/reports_financial.go#L40), [`handler.Anomalies`](file:///D:/TALLY_PROJECTS/business_data_view/internal/handler/analytics_compliance.go#L40), [`handler.DayBook`](file:///D:/TALLY_PROJECTS/business_data_view/internal/handler/reports_registers.go#L39), [`handler.AIDigest`](file:///D:/TALLY_PROJECTS/business_data_view/internal/handler/ai_agent.go#L18).
- **Multi-Source & AI Agent:** [`multisource.BuildStripeChargeVoucher`](file:///D:/TALLY_PROJECTS/business_data_view/internal/multisource/multisource.go#L16-L70), [`agent.Run`](file:///D:/TALLY_PROJECTS/business_data_view/internal/agent/agent.go#L80-L107).
- **Database Migrations:** [`migrations/0001_init.up.sql`](file:///D:/TALLY_PROJECTS/business_data_view/migrations/0001_init.up.sql) (PostgreSQL RLS setup & deferred balance trigger `trg_voucher_balance_check`), [`migrations/embed.go`](file:///D:/TALLY_PROJECTS/business_data_view/migrations/embed.go).
- **Frontend Clients:** [`web/server/src/lib/api.ts`](file:///D:/TALLY_PROJECTS/business_data_view/web/server/src/lib/api.ts) (Global 401 interceptor & JWT auth), [`web/connector/src/lib/connector_api.ts`](file:///D:/TALLY_PROJECTS/business_data_view/web/connector/src/lib/connector_api.ts) (Connector Key auth).
