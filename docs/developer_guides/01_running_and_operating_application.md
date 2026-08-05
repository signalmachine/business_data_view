# Developer Guide 01: Running & Operating the Application

**Target Audience:** Software Engineers, DevOps, and System Administrators working on `business_data_view`.  
**Scope:** End-to-end operational workflows covering fresh database initialization, platform admin setup, first-time Tally syncs, multi-tenant customer onboarding, day-to-day operations, local control panel management, and developer CLI tools.

---

## 1. Executive Overview

`business_data_view` is a high-performance, multi-tenant accounting and analytics platform that synchronizes data from local Tally Prime desktop instances into a PostgreSQL cloud database.

### System Components:
1. **Core Accounting Engine (`cmd/server`):** Go HTTP REST API server. Handles authentication (JWT & Connector Keys), database migrations, multi-tenant data ingestion, financial report aggregations (P&L, Trial Balance, Balance Sheet), and serves the embedded Web SPA frontend.
2. **Desktop Courier Daemon (`cmd/tally_connector`):** Go ETL daemon running on local desktop machines where Tally Prime is active. Queries local Tally Prime XML HTTP (port 9000), sanitizes XML streams, and posts incremental batches to Cloud Core.
3. **Admin CLI (`cmd/admin`):** Bootstrapping tool used to seed initial user accounts and management credentials.
4. **Interactive REPL CLI (`cmd/repl`):** Developer diagnostic tool for inspecting database state, sync cursors, and running guarded SQL queries.
5. **Web Frontend SPA (`web/server`):** SvelteKit single-page application embedded directly into the `cmd/server` binary via `//go:embed`.
6. **Connector Local Control Panel (`web/connector`):** Vite/Svelte SPA embedded in `cmd/tally_connector` providing a local management dashboard on `http://localhost:9090`.

---

## 2. Phase 1: Application Initialization (Fresh Database Setup)

Follow these steps when deploying against a clean or newly created PostgreSQL database.

### Step 1.1: Environment Configuration
Create or verify `.env` in the root repository directory:

```ini
# PostgreSQL Connection String (Application Read/Write)
DATABASE_URL=postgres://app_user:app_pass@localhost:5432/finance_platform?sslmode=disable

# Migration Database Connection String (Elevated DDL Privileges)
# Optional: Falls back to DATABASE_URL if unset
MIGRATION_DATABASE_URL=postgres://migrator:migrator_pass@localhost:5432/finance_platform?sslmode=disable

# Cryptographic JWT Secret (Minimum 32 characters in production)
JWT_SECRET=a_very_long_secure_secret_key_at_least_32_chars

# Server HTTP Port
PORT=8080

# Anonymous Read-Only Demo Mode (Must be false in production)
ALLOW_DEMO_MODE=false
```

> [!WARNING]
> **Security Warning:** `ALLOW_DEMO_MODE=true` enables unauthenticated read-only access to financial reports. Ensure `ALLOW_DEMO_MODE=false` in production environments.


### Step 1.2: Launch Main Application Server
Start the main accounting engine:

```bash
go run ./cmd/server
```

**Automated Behaviors:**
* Connects to PostgreSQL connection pool (`*pgxpool.Pool`).
* Automatically runs embedded SQL migrations (`migrations/0001_init.up.sql` through `0010_fix_analytics_postdated_filter.up.sql`).
* Creates all database schemas (`tally`, `reports`, `analytics`), tables, deferred constraint triggers, indexes, views, and Row-Level Security (RLS) policies.
* Starts listening on `http://localhost:8080`.

### Step 1.3: Bootstrap Platform Admin Account & Database Recovery (CLI — Run Once)
In a separate terminal, run the admin CLI command to create the initial admin account:

```bash
go run ./cmd/admin create-user --email admin@example.com --password AdminSecurePassword123 --admin
```

#### Clearing Dirty Migration Flags (`migrate-force`):
If a previous migration attempt failed or was interrupted leaving the database in a dirty state (`version = N, dirty = true`), use `migrate-force` to force a clean version state:

```bash
# Clear dirty state and force migration version (e.g. version 8)
go run ./cmd/admin migrate-force --version=8
```

**Result:**
* Creates an entry in `tally.users` with a bcrypt-hashed password and sets `is_admin = TRUE` (pass `--admin` for platform admin access or omit for standard user).
* Clears dirty database migration flags without raw SQL edits in `psql`.

---

## 3. Phase 2: First Business Onboarding & First Sync

### Step 2.1: Log In to Web Application UI
1. Open your browser and navigate to `http://localhost:8080/app/login`.
2. Log in with `admin@example.com` / `AdminSecurePassword123`.
3. The server issues a JWT token, and the browser redirects to the dashboard.

### Step 2.2: Generate Connector API Key
1. In the Web UI, navigate to **Settings → Credentials** (or send `POST /api/v1/admin/credentials` with payload `{"label": "Office Connector"}`).
2. The UI generates a 64-character hex API key (e.g. `a1b2c3d4...64chars`).
3. Copy the key.

**Server Behavior:**
* Stores SHA-256 hash (`hashed_key`) in `tally.connector_credentials` with `company_id = NULL` (pre-discovery) and `user_id` linked to the logged-in user.

### Step 2.3: Start Tally Connector Daemon
On the local computer running Tally Prime (with Tally Prime open on port 9000):

1. Configure environment variables in `cmd/tally_connector/.env` (copied from `cmd/tally_connector/.env.example`):
   ```ini
   CLOUD_URL=http://localhost:8080
   TALLY_URL=http://localhost:9000
   CONNECTOR_API_KEY=a1b2c3d4...64chars
   ```
2. Launch the connector:
   ```bash
   go run ./cmd/tally_connector
   ```

### Step 2.4: Automated Discovery, Auto-Binding & Incremental Sync
The connector executes the following cycle automatically:

1. **Company Discovery:** Connector queries Tally Prime XML HTTP (`port 9000`) and discovers open companies (e.g., *"Dunder Office Supplies"*).
2. **Auto-Binding:** Posts open companies to `POST /api/v1/masters/companies`. Cloud Core creates *"Dunder Office Supplies"* in `tally.companies` under `owner_user_id` and automatically updates `tally.connector_credentials.company_id` to bind to the new company ID.
3. **Master Entity Sync:** Fetches cloud cursor watermarks (`GET /api/v1/sync/status`) and streams master groups, ledgers, stock items, and godowns.
4. **Voucher Sync:** Streams historical vouchers in 250-voucher batches from `AlterID = 0` up to current.
5. **Tombstone Sweep:** Queries active voucher GUIDs from Tally Prime and marks deleted vouchers in Cloud Core as `is_deleted = TRUE`.
6. **UI Financial Reports:** Open `http://localhost:8080/app/` to view live financial statements (Trial Balance, P&L, Balance Sheet, Ledger drill-downs, and AI Digests).

---

## 4. Phase 3: Day-to-Day Operations & Multi-Tenant Scaling

### 4.1 Continuous Background Syncing
* The `tally_connector` daemon runs continuously in the background (as a Windows Service or daemon).
* Every polling interval (default: 5 minutes), it queries Tally Prime and Cloud Core.
* **Watermark Delta Ingestion:** Only new or updated records (`AlterID > last_alter_id`) are fetched and transmitted.

### 4.2 Local Control Panel UI (`http://localhost:9090`)
The `tally_connector` daemon runs an embedded local control panel interface bound to `127.0.0.1:9090` (loopback interface, accessible on the local connector host machine only).
* Open `http://localhost:9090` (or `http://127.0.0.1:9090`) in your browser on the connector host.
* View real-time sync status, active company name, watermark cursors, and update Cloud Core URL or API keys dynamically.

### 4.3 Windows Service Management
`cmd/tally_connector` can be installed and managed as a native background Windows Service:

```bash
# Install Service
go run ./cmd/tally_connector install

# Start Service
go run ./cmd/tally_connector start

# Stop Service
go run ./cmd/tally_connector stop

# Uninstall Service
go run ./cmd/tally_connector uninstall
```

### 4.4 Onboarding Additional Business Customers (Customer 2, Customer 3, etc.)
To onboard new customers without command-line access:

1. **Create Customer User Account (Web UI):**
   * Call `POST /api/v1/admin/users` from the Web UI:
     ```json
     {
       "email": "customer2@example.com",
       "password": "CustomerPassword123"
     }
     ```
2. **Generate Connector API Key for Customer 2:**
   * Generate a connector key linked to `customer2@example.com`.
3. **Deploy Connector at Customer Site:**
   * Run `tally_connector` at Customer 2's location using Customer 2's API key.
   * Customer 2's companies and financial data are automatically created and isolated under Customer 2's `user_id`.

### 4.5 Multi-Company Isolation (`X-Company-GUID`)
When a customer runs Tally Prime with multiple open companies:
* `tally_connector` sets the `X-Company-GUID: <guid>` HTTP header on all API requests.
* `ConnectorAuthMiddleware` dynamically verifies that the requested company GUID is owned by the authenticated `user_id`.
* Prevents cross-tenant data leaks and ensures strict multi-company separation.

### 4.6 Handling Restarts & Outages
* **Server Restarts (`cmd/server`):**
  * When `cmd/server` restarts, it verifies database schema integrity and resumes listening immediately.
* **Connector Restarts (`cmd/tally_connector`):**
  * Reads the highest processed `AlterID` watermarks from Cloud Core (`GET /api/v1/sync/status`) and resumes sync seamlessly without re-ingesting historical data.

---

## 5. Developer Diagnostic Tools & Monitoring

### Interactive REPL CLI (`cmd/repl`)
Developers can launch the interactive REPL CLI to inspect database state, check company statuses, and run guarded read-only SQL queries:

```bash
go run ./cmd/repl
```

### Verification Commands
Run complete unit and thread-safety tests across all monorepo packages:

```bash
go test -race ./...
```

### Health & Observability Endpoints
* **Public Health Check:** `GET /api/v1/health` (Returns database connectivity status).
* **Extended Admin Health:** `GET /api/v1/admin/health` (Requires JWT — Returns connection pool stats and connector credential status).
* **Sync Runs Audit Trail:** `GET /api/v1/admin/sync-runs` (Returns sync execution history and status).
