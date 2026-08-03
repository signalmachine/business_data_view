# Business Data View — Unified Accounting Ledger Monorepo

**Business Data View** is a high-performance, paisa-precise accounting ledger monorepo designed around PostgreSQL as the single source of truth. It ingests double-entry vouchers from live Tally Prime instances, Stripe, Shopify, and Automated Bank Feeds, maintaining double-entry arithmetic invariants, multi-tenant Row-Level Security (RLS), statutory financial reporting, compliance audit views, and an interactive web portal with AI audit digests.

---

## 🏛️ Monorepo Architecture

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
                     binaries        │
           ┌─────────────────────────┴─────────────────────────┐
           ▼                                                   ▼
┌─────────────────────┐                             ┌─────────────────────┐
│ tally_connector.exe │                             │     server.exe      │
│ (Desktop Courier)   │                             │  (Cloud Core App)   │
└──────────┬──────────┘                             └──────────┬──────────┘
           │                                                   │
  Runs on local machine                               Runs on Server/Docker
  Talks to Tally XML/HTTP (:9000)                     API Auth, DB Writes,
  Sends JSON over HTTPS (:8080)                       Postgres pgx/v5, Svelte 5 SPA UI
```

---

## Key Features & Capabilities

- **Paisa-Precise Double-Entry Engine:** Built with CockroachDB `apd/v3` arbitrary-precision decimal arithmetic and PostgreSQL `NUMERIC(28,10)` columns to eliminate floating-point rounding errors.
- **PostgreSQL Deferred Balance Trigger:** Enforces $\sum \text{Debits} - \sum \text{Credits} = 0$ at transaction commit time via `trg_voucher_balance_check`.
- **Live Tally Prime HTTP XML Ingestion:** Desktop Courier (`tally_connector.exe`) streams TDL XML exports, tracks `alter_id` watermarks, and executes tombstone deletion sweeps.
- **Multi-Source Financial Data Integration:** Ingests vouchers from Stripe, Shopify, and Automated Bank Feeds alongside live Tally Prime books.
- **Multi-Tenant Row-Level Security (RLS):** Isolated tenant access enforced at the database layer using owner user UUIDs.
- **Statutory Financial Reports:** Renders dynamic Trial Balance, Profit & Loss (P&L), and Balance Sheet statements.
- **Compliance Anomaly Engine & AI Digest:** Detects GST mismatches, TDS missing PAN violations, and cash statutory threshold violations, with LLM audit digests via Google Go ADK v2 (Vertex AI Gemini).
- **Modern Svelte 5 Web Applications:** SvelteKit static SPA embedded directly into `server.exe` and local Vite SPA embedded in `tally_connector.exe`.

---

## 📁 Repository Structure

```
business_data_view/
├── README.md                      # Main project documentation
├── Dockerfile                     # Multi-stage static Go Docker container build
├── docker-compose.yml             # Local PostgreSQL 16 & Server stack
├── postgresql.conf                # Production PostgreSQL performance tuning
├── .env.example                   # Environment configuration template
├── go.mod                         # Root Go module definition
├── go.sum
├── cmd/
│   ├── server/                    # Cloud Core API server (server.exe)
│   ├── tally_connector/           # Desktop Courier for Tally Prime (tally_connector.exe)
│   ├── repl/                      # Interactive CLI REPL shell (repl.exe)
│   └── admin/                     # Admin CLI account bootstrapping tool (admin.exe)
├── internal/
│   ├── agent/                     # Google Go ADK v2 AI agent runtime (Vertex AI Gemini, LLM model, runner, function tools)
│   ├── auth/                      # Connector API key & JWT auth middleware
│   ├── config/                    # Application environment variable configuration loader
│   ├── multisource/               # Synthetic voucher builders (Stripe, Shopify, Bank Feed)
│   ├── repl/                      # REPL command routing & terminal interface
│   ├── service/                   # Monthly balance reconciler service
│   ├── store/                     # Postgres store, DBTX pool, APD balance, CopyFrom
│   ├── tallywire/                 # Shared JSON API wire payloads
│   └── tallyxml/                  # Streaming Tally XML parser & FY calculation
├── migrations/                    # Versioned SQL migrations (golang-migrate)
│   ├── 0001_init.up.sql           # Schema, 21 tables, balance trigger, RLS policies
│   ├── 0002_reporting_views.up.sql # Statutory reports & compliance audit views
│   ├── 0003_compliance_view_fixes.up.sql # Fixes for GST & cash statutory anomaly views
│   ├── 0004_godowns_cursor_and_tombstones.up.sql # Godown sync cursors & tombstone deletion sweeps
│   └── embed.go                   # Go //go:embed migration driver wrapper
├── web/                           # Dual web frontends source root (Svelte 5 Runes)
│   ├── server/                    # Server Reporting Portal (SvelteKit static SPA embedded in server.exe)
│   └── connector/                 # Desktop Connector Control Panel (Vite SPA embedded in tally_connector.exe)
├── examples/                      # Architecture & integration helper examples
├── scripts/                       # Operational, verification, & database diagnostic scripts
│   ├── check_tally_stats.go       # Comprehensive PostgreSQL Tally data statistics report generator
│   ├── check_db_queries.go        # Database table counts & views diagnostic script
│   ├── check_ledger_guids.go      # Ledger GUID matching & mapping verification script
│   └── check_voucher_lines.go     # Voucher lines sampling & debit/credit side verification script
├── tests/                         # Integration test suites
│   └── live/                      # Live Tally Prime HTTP XML sync integration tests
└── docs/                          # Detailed architecture, API, and local guides
    ├── ARCHITECTURE.md            # In-depth technical architecture
    ├── API.md                     # REST API reference documentation
    ├── LOCAL_DEVELOPMENT.md       # Step-by-step local running & testing guide
    ├── TALLY_XML_SYNC_ENGINEERING_CORE.md # Tally Prime sync engineering core reference
    ├── testing/                   # Testing architecture & live sync guide
    ├── implementation/            # Detailed implementation plans & specs
    ├── pending/                   # Architecture RFCs & migration plans
    ├── reviews/                   # Security & code review reports
    └── web_ui/                    # Web UI design system & Svelte 5 specs
```

---

## 🚀 Quick Start: Running Locally Against Live Tally Prime

### 1. Enable Tally Prime XML HTTP Port
Ensure Tally Prime is running on your machine with your target company open, and XML HTTP port `9000` is active (*F1: Help -> Settings -> Connectivity -> Client/Server configuration -> Enable ODBC/HTTP on port 9000*).

### 2. Configure & Start PostgreSQL Database
This application connects to a local Windows PostgreSQL installation running on port `5433` (or as configured in `.env`). Ensure PostgreSQL is running on port `5433` with the `DATABASE_URL` configured in `.env`:
```bash
# Verify database connection string in .env:
DATABASE_URL=postgres://appuser:Electron167@localhost:5433/datadev
```

### 3. Bootstrap Admin User Account
Execute the admin CLI to initialize a clean user account (pass `--admin` for platform admin privileges):
```bash
go run ./cmd/admin create-user --email=admin@company.com --password=SecurePassword123 --admin
```

### 4. Start Cloud Server Core
```bash
go run ./cmd/server
```

### 5. Generate Connector API Key & Launch Desktop Connector
1. Open [http://localhost:8080/app/login](http://localhost:8080/app/login) in your browser and log in with `admin@company.com` / `SecurePassword123`.
2. Navigate to **Admin → Company Access**, click **Generate Connector Key**, and copy the 64-character hex key.
3. Launch `tally_connector`:
```bash
go run ./cmd/tally_connector -tally-url http://localhost:9000 -cloud-url http://localhost:8080 -api-key <generated_key>
```

### 6. View Live Synced Reports
- **Web UI Portal:** Open [http://localhost:8080](http://localhost:8080)
- **CLI Shell:** Run `go run ./cmd/repl -company <company_uuid>`

---

## ⚙️ Environment Variables Reference

| Variable | Target Component | Default / Description |
| :--- | :--- | :--- |
| `DATABASE_URL` | `server`, `admin`, `repl` | `postgres://app_user:app_pass@localhost:5432/finance_platform?sslmode=disable` |
| `MIGRATION_DATABASE_URL` | `server` | `postgres://migrator:migrator_pass@localhost:5432/finance_platform?sslmode=disable` |
| `TEST_DATABASE_URL` | `go test` (integration) | `postgres://app_user:app_pass@localhost:5432/finance_platform_test?sslmode=disable` |
| `PORT` | `server` | `8080` (Cloud Core API listener port) |
| `JWT_SECRET` | `server` | Secret key for JWT auth token signatures (must be ≥ 32 characters in production) |
| `GOOGLE_CLOUD_PROJECT` | `server` | GCP Project ID for Vertex AI authentication (`internal/agent`) |
| `GOOGLE_CLOUD_LOCATION` | `server` | GCP Region location for Vertex AI (e.g., `us-central1`) |
| `GEMINI_MODEL` | `server` | Gemini model identifier (default: `gemini-3.6-flash`) |
| `CLOUD_URL` | `tally_connector` | `http://localhost:8080` (Target Cloud Core API server URL) |
| `TALLY_URL` | `tally_connector` | `http://localhost:9000` (Local Tally Prime XML/HTTP interface) |
| `CONNECTOR_API_KEY` | `tally_connector` | 64-character hex key matching `connector_credentials` table |

---

## 🛠️ Building Target Binaries

To compile all targets into standalone Windows executables:
```bash
go build -o server.exe ./cmd/server
go build -o tally_connector.exe ./cmd/tally_connector
go build -o repl.exe ./cmd/repl
go build -o admin.exe ./cmd/admin
```

---

## 🧪 Testing

The repository features comprehensive unit, database integration, E2E HTTP pipeline, and race condition test suites.

### Running Unit Tests (Fast, In-Memory)
Run fast unit tests covering APD double-entry balance arithmetic, streaming XML parsing, JSON API handlers, and multi-source synthetic voucher builders:
```bash
go test -v ./...
```

### Running Database Integration & E2E Suites
Integration tests (`//go:build integration`) and E2E HTTP pipeline tests (`//go:build e2e`) verify raw PostgreSQL ingestion, RLS tenant isolation, master records, tombstones, and monthly reconciliation.

Pass `TEST_DATABASE_URL` to run against a local test PostgreSQL database instance:
```bash
$env:TEST_DATABASE_URL="postgres://postgres:postgres@localhost:5432/business_data_view_test?sslmode=disable"
go test -tags "integration e2e" -v ./...
```
### Running Live Tally Prime Sync Suite
Verify 100% count fidelity, 34-digit Trial Balance financial reconciliation, incremental sync, and tombstone deletion sweeps against a live Tally Prime instance (`http://localhost:9000`) and PostgreSQL:
```bash
$env:RUN_LIVE_TALLY="true"; go test -v -tags=integration ./tests/live/...
```

### Running Race Condition Verification
Validate concurrent execution safety across all packages using the Go race detector:
```bash
go test -race ./...
```

---

## 📚 Technical Documentation

- [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md) — Detailed relational schema model, trigger mechanics, RLS policies, and APD arithmetic.
- [docs/TALLY_XML_SYNC_ENGINEERING_CORE.md](docs/TALLY_XML_SYNC_ENGINEERING_CORE.md) — Comprehensive technical reference for Tally Prime HTTP XML sync engineering core, TDL templates, watermark mechanics, tombstone deletion guards, and parsing hygiene.
- [docs/API.md](docs/API.md) — Complete REST API reference for ingestion, statutory reports, and AI digests.
- [docs/LOCAL_DEVELOPMENT.md](docs/LOCAL_DEVELOPMENT.md) — Guide for local experimentation and testing against live Tally Prime.
- [docs/testing/LIVE_SYNC_TESTING.md](docs/testing/LIVE_SYNC_TESTING.md) — Comprehensive guide and specifications for live Tally Prime & PostgreSQL sync integration tests.
- [docs/testing/WEB_FRONTEND_TESTING_ENHANCEMENTS.md](docs/testing/WEB_FRONTEND_TESTING_ENHANCEMENTS.md) — Playwright E2E and component testing guide for dual web frontends.
- [docs/testing/README.md](docs/testing/README.md) — Unified testing architecture guide, catalog, and reference manual.

