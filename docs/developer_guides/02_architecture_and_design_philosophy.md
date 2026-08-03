# Developer Guide 02: Architecture & Design Philosophy

**Target Audience:** Software Engineers, System Architects, and Technical Leads working on `business_data_view`.  
**Scope:** Core architectural principles, system components, monorepo structure, data flow, engineering philosophy, multi-tenant isolation, database transaction safety, and design trade-offs.

---

## 1. Core Engineering Philosophy

The `business_data_view` platform is engineered around a strict set of architectural constraints and design principles aimed at maximum technical correctness, operational reliability, data consistency, and auditability for financial accounting data.

### 1.1 Fundamental Axioms

1. **Schema-First, SQL-First Development:** The relational database model in PostgreSQL is the primary representation of the financial domain. Application code is built around raw SQL and [`pgx/v5`](file:///D:/TALLY_PROJECTS/business_data_view/internal/store/store.go#L12-L15), not ORMs or heavy object models.
2. **Explicit Over Magic:** No ORM magic, no hidden query generators, no dynamic reflection-based persistence. SQL queries, database migrations, and transactional boundaries are handwritten and fully visible.
3. **No Service/Repository Wrappers:** No arbitrary DDD-style repository interfaces, abstraction layers, or service wrappers. Database access is handled via targeted helper functions taking a [`DBTX`](file:///D:/TALLY_PROJECTS/business_data_view/internal/store/store.go#L19-L23) interface compatible with both [`*pgxpool.Pool`](file:///D:/TALLY_PROJECTS/business_data_view/internal/store/store.go#L25-L28) and `pgx.Tx`.
4. **Paisa-Precise Money Handling:** Floating-point arithmetic (`float32`/`float64`) for financial figures is strictly forbidden. Monetary figures are stored in PostgreSQL as `NUMERIC(28,10)` and handled in Go using CockroachDB [`apd/v3`](file:///D:/TALLY_PROJECTS/business_data_view/internal/store/balance.go#L8) arbitrary-precision decimal package.
5. **PostgreSQL as Single Source of Truth:** Multi-tenant financial ledger state, sync cursors, tombstones, and statutory reporting views reside strictly within PostgreSQL with Row-Level Security (RLS).
6. **Prioritization Cascade:**
   $$\text{Correctness} \longrightarrow \text{Simplicity} \longrightarrow \text{Maintainability} \longrightarrow \text{Performance} \longrightarrow \text{Cleverness}$$

---

## 2. Monorepo System Architecture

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
| `admin.exe` | [`cmd/admin/main.go`](file:///D:/TALLY_PROJECTS/business_data_view/cmd/admin/main.go) | CLI / Server Admin | Administrative account bootstrapping (`create-user`), credential management, password hashing using `bcrypt`. |
| `repl.exe` | [`cmd/repl/main.go`](file:///D:/TALLY_PROJECTS/business_data_view/cmd/repl/main.go) | Developer CLI | Terminal-based SQL REPL shell, database diagnostics, company status inspection, guarded read-only queries with word boundary regex validation ([`repl.IsQueryAllowed`](file:///D:/TALLY_PROJECTS/business_data_view/internal/repl/repl.go#L216-L246)). |

---

## 3. Internal Package Responsibilities ([`internal/`](file:///D:/TALLY_PROJECTS/business_data_view/internal))

The core business logic is modularized into specialized packages inside [`internal/`](file:///D:/TALLY_PROJECTS/business_data_view/internal):

```
internal/
├── agent/        # Google Go ADK v2 (Vertex AI Gemini) AI digest agent & tool functions
├── auth/         # JWT verification, Connector API Key hashing (SHA-256) & RLS context middleware
├── config/       # Environment variable loader (.env) & application configuration
├── handler/      # HTTP handlers for auth, ingestion, reports, analytics, admin, & health
├── multisource/  # Synthetic voucher generators for non-Tally data (Stripe, Shopify, Bank feeds)
├── repl/         # Interactive REPL command evaluation and query guards
├── service/      # Monthly balance reconciliation service
├── store/        # PostgreSQL store, pgxpool, DBTX interface, APD balance checks, tenant transactions
├── tallywire/    # Strongly-typed JSON wire contracts exchanged between connector and server
└── tallyxml/     # Streaming memory-bounded Tally Prime XML HTTP parser & FY calculation
```

### 3.1 Detailed Package Summary

- [`internal/agent`](file:///D:/TALLY_PROJECTS/business_data_view/internal/agent): Provides Vertex AI Gemini LLM agent integration via `google.golang.org/adk/v2` and `google.golang.org/genai`. Manages tool definitions and structured financial anomaly summaries.
- [`internal/auth`](file:///D:/TALLY_PROJECTS/business_data_view/internal/auth): Contains [`JWTAuthMiddleware`](file:///D:/TALLY_PROJECTS/business_data_view/internal/auth/jwt_auth.go#L25-L79) for server web SPA authorization and [`ConnectorAuthMiddleware`](file:///D:/TALLY_PROJECTS/business_data_view/internal/auth/connector_auth.go#L35-L113) for high-performance connector API key verification with SHA-256 hashing and key caching.
- [`internal/config`](file:///D:/TALLY_PROJECTS/business_data_view/internal/config): Responsible for environment variable parsing, database DSN construction, and runtime configuration validation ([`LoadConfig`](file:///D:/TALLY_PROJECTS/business_data_view/internal/config/config.go)).
- [`internal/handler`](file:///D:/TALLY_PROJECTS/business_data_view/internal/handler): Implements all REST HTTP endpoints including [`PostVouchers`](file:///D:/TALLY_PROJECTS/business_data_view/internal/handler/ingestion.go#L20), [`TrialBalance`](file:///D:/TALLY_PROJECTS/business_data_view/internal/handler/reports.go#L40), [`Anomalies`](file:///D:/TALLY_PROJECTS/business_data_view/internal/handler/analytics.go#L18), and admin account endpoints.
- [`internal/multisource`](file:///D:/TALLY_PROJECTS/business_data_view/internal/multisource): Constructs synthetic double-entry vouchers for non-Tally external channels such as Stripe payments, Shopify sales, and bank feeds.
- [`internal/repl`](file:///D:/TALLY_PROJECTS/business_data_view/internal/repl): Implements the interactive terminal shell evaluator and regex-based SQL security guard [`IsQueryAllowed`](file:///D:/TALLY_PROJECTS/business_data_view/internal/repl/repl.go#L216-L246) to prevent accidental data mutation in read-only environments.
- [`internal/service`](file:///D:/TALLY_PROJECTS/business_data_view/internal/service): Executes background reconciliation routines ([`ReconcileService`](file:///D:/TALLY_PROJECTS/business_data_view/internal/service/reconcile.go)) for monthly opening and closing ledger balances.
- [`internal/store`](file:///D:/TALLY_PROJECTS/business_data_view/internal/store): Core database layer exposing [`DBTX`](file:///D:/TALLY_PROJECTS/business_data_view/internal/store/store.go#L19-L23), [`WithTenantTx`](file:///D:/TALLY_PROJECTS/business_data_view/internal/store/tenant.go#L15-L34), [`IngestVoucher`](file:///D:/TALLY_PROJECTS/business_data_view/internal/store/voucher.go#L34-L337), [`IngestLedger`](file:///D:/TALLY_PROJECTS/business_data_view/internal/store/ledger.go#L14-L56), and [`ValidateDoubleEntry`](file:///D:/TALLY_PROJECTS/business_data_view/internal/store/balance.go#L12-L42).
- [`internal/tallywire`](file:///D:/TALLY_PROJECTS/business_data_view/internal/tallywire): Defines canonical JSON wire DTO structs ([`VoucherEntry`](file:///D:/TALLY_PROJECTS/business_data_view/internal/tallywire/types.go#L57-L75), [`LedgerEntry`](file:///D:/TALLY_PROJECTS/business_data_view/internal/tallywire/types.go#L78-L95), [`CompanyEntry`](file:///D:/TALLY_PROJECTS/business_data_view/internal/tallywire/types.go#L138-L145)) transferred over HTTPS between `tally_connector` and `server`.
- [`internal/tallyxml`](file:///D:/TALLY_PROJECTS/business_data_view/internal/tallyxml): Memory-bounded streaming XML parser ([`StreamParseVouchers`](file:///D:/TALLY_PROJECTS/business_data_view/internal/tallyxml/parser.go)) and TDL envelope generator for communicating with Tally Prime XML HTTP server.

---

## 4. End-to-End Data Ingestion & Processing Flow

Data flows from local Tally Prime desktop installations into the PostgreSQL cloud database through a structured multi-stage pipeline:

```
┌─────────────────┐       XML / TDL       ┌──────────────────┐
│ Tally Prime     │ ────────────────────> │ tally_connector  │
│ Desktop (:9000) │ <──────────────────── │ (Desktop Courier)│
└─────────────────┘   Polling / Watermark └────────┬─────────┘
                                                   │ HTTPS / JSON
                                                   │ (X-Company-GUID, Connector Key)
                                                   ▼
┌────────────────────────────────────────────────────────────┐
│ Cloud Core Server (cmd/server)                             │
│                                                            │
│  1. ConnectorAuthMiddleware (Validate Key & Company GUID)  │
│  2. JsonMaxBytesReader (Limit Request Size)               │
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

### 4.1 Flow Steps

1. **TDL Query Generation:** `tally_connector` sends TDL XML requests to Tally Prime XML HTTP port (`:9000`) requesting master entities or vouchers where `ALTERID > last_alter_id`.
2. **Streaming Parser ([`internal/tallyxml`](file:///D:/TALLY_PROJECTS/business_data_view/internal/tallyxml/parser.go)):** XML response is processed using `xml.NewDecoder` directly from the stream, keeping memory footprint bounded ($\le 32 \text{ MB}$).
3. **Wire Transformation ([`internal/tallywire`](file:///D:/TALLY_PROJECTS/business_data_view/internal/tallywire/types.go)):** Parsed entities are converted into strongly-typed JSON wire payloads (`VoucherEntry`, `LedgerEntry`, `CompanyEntry`, etc.).
4. **Cloud Core Transit:** Connector posts JSON payloads over HTTPS to `cmd/server`.
5. **Security & Authentication ([`internal/auth`](file:///D:/TALLY_PROJECTS/business_data_view/internal/auth/connector_auth.go)):** `ConnectorAuthMiddleware` validates the SHA-256 hashed connector key and verifies tenant ownership of `X-Company-GUID`.
6. **Tenant Transaction ([`store.WithTenantTx`](file:///D:/TALLY_PROJECTS/business_data_view/internal/store/tenant.go#L15-L34)):** Opens a PostgreSQL transaction, executes `SET LOCAL app.company_id = '...'` for RLS, and inserts records.
7. **Constraint Enforcement:** PostgreSQL deferred constraint trigger `trg_voucher_balance_check` in [`migrations/0001_init.up.sql`](file:///D:/TALLY_PROJECTS/business_data_view/migrations/0001_init.up.sql) verifies double-entry balance ($\sum \text{Debits} - \sum \text{Credits} = 0$) at commit time.
8. **Cursor Advancement:** On successful commit, `tally.sync_cursors` is updated via [`store.SetCursor`](file:///D:/TALLY_PROJECTS/business_data_view/internal/store/cursor.go) with `MAX(alter_id)` to advance the watermark monotonically.

---

## 5. Major Architectural Trade-Offs

| Decision | Chosen Approach | Alternative Considered | Rationale & Technical Trade-Off |
| :--- | :--- | :--- | :--- |
| **ORM vs Raw SQL** | Handwritten SQL + [`pgx/v5`](file:///D:/TALLY_PROJECTS/business_data_view/internal/store/store.go) | GORM / Ent / SQLBoiler | Maximizes SQL control, exact execution plans, deferred triggers, and RLS session variable support. Requires manual column scanning. |
| **Transaction Interface** | [`DBTX`](file:///D:/TALLY_PROJECTS/business_data_view/internal/store/store.go#L19-L23) without `CopyFrom` | Standard `*sql.DB` or `CopyFrom` | `CopyFrom` binary protocol corrupts savepoint transaction protocol state in pgx on error. Savepoints use batch parameterized `Exec`. |
| **Money Representation** | [`apd.Decimal`](file:///D:/TALLY_PROJECTS/business_data_view/internal/store/balance.go) + `NUMERIC(28,10)` | `float64` or Minor Units (paisa) | Absolute precision for multi-currency, tax fractions (GST/TDS), and large trial balance aggregations without integer overflow or rounding float errors. |
| **Frontend Embedding** | `//go:embed` Svelte SPA | Separate Node.js web server | Single-binary deployment (`server.exe` and `tally_connector.exe`), simplified ops, zero external web server dependencies. |
| **Sync Protocol** | Incremental `AlterID` Polling | Real-time Webhooks / Sockets | Tally Prime desktop has no outbound webhook support. Polling `AlterID` watermarks provides robust delta sync with zero data loss. |

---

## 6. Directory Map & Code Symbol Index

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
├── migrations/      -> Embedded SQL migrations (0001_init.up.sql - 0006_credential_user_id.up.sql)
└── web/
    ├── server/      -> Reporting Portal SvelteKit SPA (embedded in server.exe)
    └── connector/   -> Local Control Panel Vite SPA (embedded in tally_connector.exe)
```

### 6.1 Direct Symbol Links

- **Database Store:** [`store.Store`](file:///D:/TALLY_PROJECTS/business_data_view/internal/store/store.go#L26-L28), [`store.DBTX`](file:///D:/TALLY_PROJECTS/business_data_view/internal/store/store.go#L19-L23), [`store.WithTenantTx`](file:///D:/TALLY_PROJECTS/business_data_view/internal/store/tenant.go#L15-L34), [`store.ValidateDoubleEntry`](file:///D:/TALLY_PROJECTS/business_data_view/internal/store/balance.go#L12-L42), [`store.IngestVoucher`](file:///D:/TALLY_PROJECTS/business_data_view/internal/store/voucher.go#L34-L337).
- **Authentication & Security:** [`auth.JWTAuthMiddleware`](file:///D:/TALLY_PROJECTS/business_data_view/internal/auth/jwt_auth.go#L25-L79), [`auth.ConnectorAuthMiddleware`](file:///D:/TALLY_PROJECTS/business_data_view/internal/auth/connector_auth.go#L35-L113), [`auth.ClearKeyCache`](file:///D:/TALLY_PROJECTS/business_data_view/internal/auth/connector_auth.go#L30-L33).
- **XML Parsing & Wire Format:** [`tallyxml.StreamParseVouchers`](file:///D:/TALLY_PROJECTS/business_data_view/internal/tallyxml/parser.go), [`tallyxml.ParseCompanyDiscovery`](file:///D:/TALLY_PROJECTS/business_data_view/internal/tallyxml/company.go), [`tallywire.VoucherEntry`](file:///D:/TALLY_PROJECTS/business_data_view/internal/tallywire/types.go#L57-L75).
- **HTTP Handlers:** [`handler.PostVouchers`](file:///D:/TALLY_PROJECTS/business_data_view/internal/handler/ingestion.go#L20), [`handler.TrialBalance`](file:///D:/TALLY_PROJECTS/business_data_view/internal/handler/reports.go#L40), [`handler.Anomalies`](file:///D:/TALLY_PROJECTS/business_data_view/internal/handler/analytics.go#L18).
- **Database Migrations:** [`migrations/0001_init.up.sql`](file:///D:/TALLY_PROJECTS/business_data_view/migrations/0001_init.up.sql) (PostgreSQL RLS setup & deferred balance trigger `trg_voucher_balance_check`).
