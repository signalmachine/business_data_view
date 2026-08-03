# Local Development & Live Tally Testing Guide

This guide details how to run, test, and experiment with the **Business Data View** monorepo against your **live local Tally Prime** instance.

---

## 1. Monorepo Live Tally Architecture

```
 ┌────────────────────────────────────────────────────────────────────────┐
 │                      LOCAL LIVE TALLY ENVIRONMENT                      │
 │                                                                        │
 │  ┌───────────────────────┐             ┌───────────────────────────┐   │
 │  │   Live Tally Prime    │             │       cmd/server          │   │
 │  │ (Local Tally Desktop) │             │     (Cloud Core API)      │   │
 │  │ http://localhost:9000 │             │   http://localhost:8080   │   │
 │  └───────────┬───────────┘             └─────────────┬─────────────┘   │
 │              │                                       │                 │
 │              │ HTTP POST XML                         │ REST / JSON     │
 │              ▼                                       ▼                 │
 │  ┌───────────────────────┐             ┌───────────────────────────┐   │
 │  │  cmd/tally_connector  │             │     web/server (Portal)   │   │
 │  │  (tally_connector.exe)│             │     web/connector (UI)    │   │
 │  │  (127.0.0.1:9090 UI)  │             │   (Svelte 5 SPA Apps)     │   │
 │  └───────────┬───────────┘             └───────────────────────────┘   │
 │              │                                       │                 │
 │              └─────────── POST /api/v1/vouchers ─────┤                 │
 │                                                      ▼                 │
 │                                        ┌───────────────────────────┐   │
 │                                        │    PostgreSQL (Local)     │   │
 │                                        │  localhost:5432           │   │
 │                                        └───────────────────────────┘   │
 └────────────────────────────────────────────────────────────────────────┘
```

---

## 2. Step-by-Step Live Tally Setup & Execution

### Step 1: Ensure Tally Prime's XML ODBC/HTTP Port is Enabled
1. Open **Tally Prime** on your local machine.
2. Ensure your target company (e.g. `Demo Company`) is opened in Tally.
3. Verify Tally's client/server XML HTTP port is enabled (Default: `http://localhost:9000`).
   *(Configuration: F1: Help -> Settings -> Connectivity -> Client/Server configuration -> Enable ODBC/HTTP on port 9000)*.

### Step 2: Start Local PostgreSQL Database
Run PostgreSQL locally using Docker or a local PostgreSQL 16 service on `localhost:5432`:
```bash
docker-compose up -d postgres
```

### Step 3: Bootstrap Admin User Account
Execute the admin CLI to initialize a user account (pass `--admin` to grant platform administrator privileges):
```bash
go run ./cmd/admin create-user --email=admin@company.com --password=SecurePassword123 --admin
# Output:
# [Admin CLI Success]: User account configured successfully.
```

### Step 4: Run the Server Core
Start the cloud server application:
```bash
go run ./cmd/server
```

### Step 5: Generate API Key & Run Desktop Connector Against Live Tally
1. Open `http://localhost:8080/app/login` in your browser and sign in with `admin@company.com` / `SecurePassword123`.
2. Go to **Admin → Company Access** (`/app/admin/companies`), click **Generate Connector Key**, and copy the hex key.
3. In a separate terminal, launch `tally_connector` specifying your local Tally URL and generated API Key:
```bash
go run ./cmd/tally_connector -tally-url http://localhost:9000 -cloud-url http://localhost:8080 -api-key <generated_key> -interval 60
```
The connector will:
1. Call `http://localhost:8080/api/v1/sync/status` to fetch the current `last_alter_id` cursor watermark.
2. Send XML collection requests to live Tally Prime on `http://localhost:9000`.
3. Stream, parse, and validate double-entry balance for modified vouchers.
4. Post batch payloads directly to PostgreSQL.

---

## 3. Local Inspection & Verification Tools

### 3.1 Web Reporting UI
Open your browser to: [http://localhost:8080](http://localhost:8080)
- Input Company ID: `00000000-0000-0000-0000-000000000001`
- View live Trial Balance, P&L, Balance Sheet, and Compliance Anomaly alerts synced from Tally.

### 3.2 Terminal REPL (`cmd/repl`)
Query live database balances directly from CLI:
```bash
go run ./cmd/repl -company 00000000-0000-0000-0000-000000000001

tally-repl> trial-balance
tally-repl> outliers
```

### 3.3 Automated Test Suites
Run unit tests for paisa-precision APD double-entry arithmetic, streaming XML parsing, and HTTP handlers:
```bash
go test -v ./...
```

To execute live database integration tests (`//go:build integration`) and E2E pipeline tests (`//go:build e2e`):
```bash
$env:TEST_DATABASE_URL="postgres://postgres:postgres@localhost:5432/business_data_view_test?sslmode=disable"
go test -tags "integration e2e" -v ./...
```

To execute the Live Tally Prime sync integration test suite against a running Tally Prime instance (`http://localhost:9000`):
```bash
$env:RUN_LIVE_TALLY="true"; go test -v -tags=integration ./tests/live/...
```

To run race condition checking across all packages:
```bash
go test -race ./...
```

For test architecture details, see:
- [Live Tally Sync Testing Guide](file:///d:/TALLY_PROJECTS/business_data_view/docs/testing/LIVE_SYNC_TESTING.md)
- [Testing Architecture & Reference Guide](file:///d:/TALLY_PROJECTS/business_data_view/docs/testing/README.md)

---

## 4. GCP Cloud Run Production Deployment Configuration

### 4.1 Cloud Run Environment Variables & VPC Connection DSN
When deploying `server.exe` (`/finance_server`) to **GCP Cloud Run** connecting to a VM-hosted PostgreSQL instance over GCP internal VPC networking:

- `DATABASE_URL`: Passed via GCP Secret Manager using internal VPC DSN:
  ```text
  postgres://app_user:app_pass@10.128.0.5:5432/finance_platform?sslmode=disable
  ```
- `JWT_SECRET`: Must be set to a cryptographically random key of at least 32 characters in production.
- `ALLOW_DEMO_MODE`: Set to `true` for public showcase mode (read-only enforcement for unauthenticated demo visitors).
- `ALLOW_DEV_ANONYMOUS`: Must be `false` (or omitted) in production.
- `PORT`: Set automatically by Cloud Run (default: `8080`).


