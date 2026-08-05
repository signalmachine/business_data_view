# 12: Application Workflows & Workflow Modification Guide

This guide provides an exhaustive, end-to-end technical breakdown of every application workflow in **Business Data View**. Workflow discovery originates at the application's **composition roots** in `cmd/`, tracing through HTTP handlers, wire contracts, streaming parsers, domain services, security middleware, and PostgreSQL database queries down to frontend Svelte 5 reactive components.

---

## 🏛️ Composition Roots & Application Entry Points

In Go, files named `main.go` under `cmd/` serve as the **composition roots** of the system. These files load configuration, run migrations, instantiate database pools, construct dependencies, apply security middleware, and initialize execution loops.

| Entry Point | Target Component | Architectural Responsibility |
| :--- | :--- | :--- |
| [`cmd/server/main.go`](file:///D:/TALLY_PROJECTS/business_data_view/cmd/server/main.go) | **Cloud Core API Engine** | PostgreSQL pool, auto-migrations, REST handlers, JWT & Connector Auth middleware, embedded SPA server. |
| [`cmd/tally_connector/main.go`](file:///D:/TALLY_PROJECTS/business_data_view/cmd/tally_connector/main.go) | **Desktop ETL Courier Daemon** | Tally Prime XML HTTP polling, incremental master & voucher sync, tombstone sweeps, local control panel UI. |
| [`cmd/admin/main.go`](file:///D:/TALLY_PROJECTS/business_data_view/cmd/admin/main.go) | **Admin Provisioning CLI** | Bcrypt password hashing, SHA-256 Connector API key generation, database migrations, user management. |
| [`cmd/repl/main.go`](file:///D:/TALLY_PROJECTS/business_data_view/cmd/repl/main.go) | **SQL REPL Diagnostic Shell** | Interactive tenant-scoped SQL execution shell with word-boundary security guard validation. |

---

## 🔄 Exhaustive Application Workflows Breakdown

---

### Workflow 1: Company Discovery & Dynamic Credential Auto-Binding

**Purpose**: Discovers open Tally Prime companies on the client machine, posts metadata to Cloud Core, and auto-binds pending connector credentials (`company_id IS NULL`) to newly registered tenant companies.

#### File Flow Direction:
[`cmd/tally_connector/main.go`](file:///D:/TALLY_PROJECTS/business_data_view/cmd/tally_connector/main.go) -> [`internal/tallyxml/company.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/tallyxml/company.go) -> [`internal/tallywire/company.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/tallywire/company.go) -> [`cmd/server/main.go`](file:///D:/TALLY_PROJECTS/business_data_view/cmd/server/main.go) -> [`internal/auth/connector.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/auth/connector.go) -> [`internal/handler/ingestion.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/handler/ingestion.go) -> [`internal/store/company.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/store/company.go) -> PostgreSQL Database (`tally.companies` & `tally.connector_credentials`)

#### Step-by-Step Activity Across Files:
1. [`cmd/tally_connector/main.go`](file:///D:/TALLY_PROJECTS/business_data_view/cmd/tally_connector/main.go): The daemon ticker invokes `syncCompanies(ctx)`.
2. [`internal/tallyxml/company.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/tallyxml/company.go): `BuildCompanyDiscoveryExport()` generates a TDL XML request payload. The daemon posts this to Tally Prime (`http://localhost:9000`).
3. [`internal/tallyxml/company.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/tallyxml/company.go): `ParseCompanyDiscovery(body)` parses Tally's response XML into company structs (extracting GUID, Name, GSTIN, PAN, Company Number).
4. [`internal/tallywire/company.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/tallywire/company.go): Converts discovered companies into `CompanyEntry` JSON DTOs and constructs an HTTP POST request to `/api/v1/masters/companies` with header `X-Connector-API-Key`.
5. [`cmd/server/main.go`](file:///D:/TALLY_PROJECTS/business_data_view/cmd/server/main.go): Receives HTTP request and routes it through `connectorAuth`.
6. [`internal/auth/connector.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/auth/connector.go): Computes SHA-256 hash of `X-Connector-API-Key` header, queries `tally.connector_credentials`, and attaches credential metadata to context.
7. [`internal/handler/ingestion.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/handler/ingestion.go): `PostCompanies(pool)` reads request body (enforcing `http.MaxBytesReader`) and iterates through entries calling store functions.
8. [`internal/store/company.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/store/company.go): `IngestDiscoveredCompany(ctx, db, company, keyHash)` executes SQL `ON CONFLICT (tally_guid) DO UPDATE` in `tally.companies`. If the connector key has `company_id IS NULL`, it automatically updates `tally.connector_credentials` setting `company_id` to the newly upserted company UUID.

---

### Workflow 2: Incremental Master Entity Synchronization (Groups, Ledgers, Stock Items, Godowns)

**Purpose**: Fetches cloud cursor watermarks (`alter_id`), queries Tally Prime for updated master entities, streams XML, transforms records to JSON, and upserts them into Cloud Core.

#### File Flow Direction:
[`cmd/tally_connector/main.go`](file:///D:/TALLY_PROJECTS/business_data_view/cmd/tally_connector/main.go) -> [`cmd/server/main.go`](file:///D:/TALLY_PROJECTS/business_data_view/cmd/server/main.go) -> [`internal/handler/ingestion.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/handler/ingestion.go) -> [`internal/store/cursor.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/store/cursor.go) -> [`internal/tallyxml/envelope.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/tallyxml/envelope.go) -> [`internal/tallywire/dto.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/tallywire/dto.go) -> [`internal/auth/connector.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/auth/connector.go) -> [`internal/handler/ingestion.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/handler/ingestion.go) -> [`internal/store/ledger.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/store/ledger.go) -> PostgreSQL Database (`tally.ledgers`, `tally.groups`, `tally.stock_items`, `tally.godowns`, `tally.sync_cursors`)

#### Step-by-Step Activity Across Files:
1. [`cmd/tally_connector/main.go`](file:///D:/TALLY_PROJECTS/business_data_view/cmd/tally_connector/main.go): `runSyncCycle(ctx)` calls `fetchCloudCursor(ctx, masterType, companyGUID)` via `GET /api/v1/sync/status`.
2. [`cmd/server/main.go`](file:///D:/TALLY_PROJECTS/business_data_view/cmd/server/main.go) -> [`internal/handler/ingestion.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/handler/ingestion.go) -> [`internal/store/cursor.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/store/cursor.go): `GetSyncStatus` returns the highest `alter_id` stored in `tally.sync_cursors` for the tenant.
3. [`internal/tallyxml/envelope.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/tallyxml/envelope.go): `BuildTDLEnvelope(companyName, tdlType, cursor)` constructs TDL XML requesting records where `ALTERID > cursor`. Courier posts XML to Tally Prime.
4. [`cmd/tally_connector/main.go`](file:///D:/TALLY_PROJECTS/business_data_view/cmd/tally_connector/main.go): Streams Tally XML response using `xml.NewDecoder` paired with `tallyxml.NewXMLSanitizingReader` to scrub control characters. Maps XML into `tallywire` JSON DTOs (`LedgerEntry`, `GroupEntry`, etc.).
5. [`internal/tallywire/dto.go`](file:///D:/TALLY_PROJECTS/business_data_view/cmd/tally_connector/main.go): Transmits JSON batch to Cloud Core endpoint (e.g. `POST /api/v1/masters/ledgers`).
6. [`internal/auth/connector.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/auth/connector.go): Authenticates key and validates `X-Company-GUID`.
7. [`internal/handler/ingestion.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/handler/ingestion.go): Decodes JSON payload, computes `maxAlterID` in batch, and calls store ingestion functions inside a transaction.
8. [`internal/store/ledger.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/store/ledger.go) & [`internal/store/cursor.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/store/cursor.go): Upserts records (`ON CONFLICT (company_id, tally_guid) DO UPDATE`) and advances cursor watermark via `SetCursor` if `maxAlterID > currentCursor`.

---

### Workflow 3: Double-Entry Voucher Ingestion & Trigger Balance Validation

**Purpose**: Ingests accounting vouchers from Tally Prime into Cloud Core, maintaining paisa precision (`apd/v3`) and enforcing PostgreSQL double-entry statement balance triggers ($\sum \text{Debits} - \sum \text{Credits} = 0$).

#### File Flow Direction:
[`cmd/tally_connector/main.go`](file:///D:/TALLY_PROJECTS/business_data_view/cmd/tally_connector/main.go) -> [`internal/tallyxml/voucher.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/tallyxml/voucher.go) -> [`internal/tallywire/dto.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/tallywire/dto.go) -> [`cmd/server/main.go`](file:///D:/TALLY_PROJECTS/business_data_view/cmd/server/main.go) -> [`internal/auth/connector.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/auth/connector.go) -> [`internal/handler/ingestion.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/handler/ingestion.go) -> [`internal/store/voucher.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/store/voucher.go) -> PostgreSQL Database (`tally.vouchers`, `tally.voucher_lines`, `tally.sync_runs`)

#### Step-by-Step Activity Across Files:
1. [`cmd/tally_connector/main.go`](file:///D:/TALLY_PROJECTS/business_data_view/cmd/tally_connector/main.go): `syncVouchers(ctx)` queries cloud voucher cursor, builds TDL XML request envelope, and sends it to Tally Prime.
2. [`internal/tallyxml/voucher.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/tallyxml/voucher.go): Streams XML response, parses `<VOUCHER>` elements, resolves multi-currency items, ledger entries, bill allocations, inventory entries, and batch details.
3. [`internal/tallywire/dto.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/tallywire/dto.go): Groups vouchers into 250-record JSON batch payloads and POSTs to `/api/v1/vouchers`.
4. [`internal/auth/connector.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/auth/connector.go): Validates connector key and resolves tenant `company_id`.
5. [`internal/handler/ingestion.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/handler/ingestion.go): Wraps request body with `http.MaxBytesReader(w, r.Body, 8<<20)`. Creates a tracking record in `tally.sync_runs`. On processing error, updates `sync_runs` status to `'failed'` outside rolled-back data transaction.
6. [`internal/store/voucher.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/store/voucher.go): `IngestVoucher(ctx, db, companyID, entry)` parses monetary strings using `apd/v3` (`dec.SetString`), explicitly checking `cond.Any()` condition flags. Upserts voucher header in `tally.vouchers` and inserts ALL line items in a **single multi-row `INSERT` statement** into `tally.voucher_lines`. This single-statement batching prevents PostgreSQL `AFTER STATEMENT` balance check triggers (`trg_voucher_balance_check_insert`) from firing on partial voucher states.

---

### Workflow 4: Multi-FY Voucher & Master Entity Tombstone Sweep

**Purpose**: Scans local Tally Prime for active GUIDs across past fiscal years (multi-FY) and master collections, posting active GUID lists to Cloud Core to mark missing records as soft-deleted (`is_deleted = TRUE`).

#### File Flow Direction:
[`cmd/tally_connector/main.go`](file:///D:/TALLY_PROJECTS/business_data_view/cmd/tally_connector/main.go) -> [`internal/tallyxml/voucher.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/tallyxml/voucher.go) -> [`cmd/server/main.go`](file:///D:/TALLY_PROJECTS/business_data_view/cmd/server/main.go) -> [`internal/auth/connector.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/auth/connector.go) -> [`internal/handler/ingestion.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/handler/ingestion.go) -> [`internal/store/tombstone.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/store/tombstone.go) -> PostgreSQL Database (`tally.vouchers`, `tally.ledgers`, `tally.stock_items`, `tally.groups`, `tally.godowns`)

#### Step-by-Step Activity Across Files:
1. [`cmd/tally_connector/main.go`](file:///D:/TALLY_PROJECTS/business_data_view/cmd/tally_connector/main.go): `syncTombstones(ctx)` derives current Indian Fiscal Year (`DeriveIndiaFiscalYear`) and iterates through the past 5 fiscal years.
2. [`internal/tallyxml/voucher.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/tallyxml/voucher.go): `BuildVoucherKeysExport` generates XML requesting only `GUID` and `ALTERID` keys for each fiscal year. `ParseVoucherKeys` extracts active GUIDs.
3. [`cmd/tally_connector/main.go`](file:///D:/TALLY_PROJECTS/business_data_view/cmd/tally_connector/main.go): Repeats key extraction for master entities (`Ledger`, `StockItem`, `Group`, `Godown`) using `parseMasterKeys`. Calls `postTombstonePayload` sending JSON to `/api/v1/sync/tombstones`.
4. [`internal/auth/connector.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/auth/connector.go): Authenticates request.
5. [`internal/handler/ingestion.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/handler/ingestion.go): `PostTombstones` receives record type, fiscal year, and `active_guids` array.
6. [`internal/store/tombstone.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/store/tombstone.go): Executes scoped SQL update `UPDATE tally.vouchers SET is_deleted = TRUE WHERE company_id = $1 AND tally_guid NOT IN (SELECT unnest($2::text[]))`. Ensures historical ledger audit references remain intact.

---

### Workflow 5: Multi-Source Financial Data Ingestion (Stripe, Shopify, Bank Feeds)

**Purpose**: Ingests non-Tally financial transaction data (Stripe payouts, Shopify sales, CSV bank feeds) into synthetic double-entry vouchers.

#### File Flow Direction:
[`internal/multisource/multisource.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/multisource/multisource.go) -> [`internal/tallywire/dto.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/tallywire/dto.go) -> [`internal/handler/ingestion.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/handler/ingestion.go) -> [`internal/store/voucher.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/store/voucher.go) -> PostgreSQL Database (`tally.vouchers`, `tally.voucher_lines`)

#### Step-by-Step Activity Across Files:
1. [`internal/multisource/multisource.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/multisource/multisource.go): Receives raw JSON or CSV data streams from Stripe, Shopify, or Bank feeds. Parses monetary values into `apd.Decimal`, strictly validating condition flags (`!cond.Any()`).
2. [`internal/multisource/multisource.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/multisource/multisource.go): Maps source events (e.g. Stripe charge fee vs net payout) into balanced synthetic `VoucherEntry` structs with matching debit and credit line items.
3. [`internal/tallywire/dto.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/tallywire/dto.go): Formats synthetic vouchers into standard ingestion DTOs.
4. [`internal/handler/ingestion.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/handler/ingestion.go): Invokes store ingestion pipeline.
5. [`internal/store/voucher.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/store/voucher.go): Writes synthetic vouchers into `tally.vouchers` and `tally.voucher_lines`, maintaining double-entry balance trigger compliance.

---

### Workflow 6: User Authentication & JWT Session Issuance

**Purpose**: Authenticates web portal users against stored `bcrypt` password hashes and issues signed JWT bearer tokens for session management.

#### File Flow Direction:
[`web/server/src/routes/login/+page.svelte`](file:///D:/TALLY_PROJECTS/business_data_view/web/server/src/routes/login/+page.svelte) -> [`web/server/src/lib/api.ts`](file:///D:/TALLY_PROJECTS/business_data_view/web/server/src/lib/api.ts) -> [`cmd/server/main.go`](file:///D:/TALLY_PROJECTS/business_data_view/cmd/server/main.go) -> [`internal/handler/auth.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/handler/auth.go) -> [`internal/store/tenant.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/store/tenant.go) -> PostgreSQL Database (`tally.users`) -> [`internal/auth/jwt.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/auth/jwt.go) -> Client Browser `localStorage`

#### Step-by-Step Activity Across Files:
1. [`web/server/src/routes/login/+page.svelte`](file:///D:/TALLY_PROJECTS/business_data_view/web/server/src/routes/login/+page.svelte): User submits email and password form.
2. [`web/server/src/lib/api.ts`](file:///D:/TALLY_PROJECTS/business_data_view/web/server/src/lib/api.ts): Executes HTTP POST to `/api/v1/auth/login` with JSON payload `{ email, password }`.
3. [`cmd/server/main.go`](file:///D:/TALLY_PROJECTS/business_data_view/cmd/server/main.go): Routes request to `handleAuthLogin(pool, jwtSecret)`.
4. [`internal/handler/auth.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/handler/auth.go): `AuthLogin` decodes JSON body (enforcing size limits) and queries database.
5. [`internal/store/tenant.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/store/tenant.go): Fetches `id`, `password_hash`, `email`, and `is_admin` from `tally.users` where `email = $1`.
6. [`internal/handler/auth.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/handler/auth.go): Verifies submitted password against `password_hash` using `golang.org/x/crypto/bcrypt`.
7. [`internal/auth/jwt.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/auth/jwt.go): Generates signed JWT token containing `user_id` and `is_admin` claims.
8. [`web/server/src/lib/api.ts`](file:///D:/TALLY_PROJECTS/business_data_view/web/server/src/lib/api.ts): Stores JWT in `localStorage` under `jwt_token` key.

---

### Workflow 7: Tenant Company Context Resolution

**Purpose**: Resolves companies accessible to an authenticated user and binds active company context for UI reporting.

#### File Flow Direction:
[`web/server/src/routes/app/+layout.svelte`](file:///D:/TALLY_PROJECTS/business_data_view/web/server/src/routes/app/+layout.svelte) -> [`web/server/src/lib/api.ts`](file:///D:/TALLY_PROJECTS/business_data_view/web/server/src/lib/api.ts) -> [`cmd/server/main.go`](file:///D:/TALLY_PROJECTS/business_data_view/cmd/server/main.go) -> [`internal/auth/jwt.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/auth/jwt.go) -> [`internal/handler/auth.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/handler/auth.go) -> [`internal/store/company.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/store/company.go) -> PostgreSQL Database (`tally.companies`)

#### Step-by-Step Activity Across Files:
1. [`web/server/src/routes/app/+layout.svelte`](file:///D:/TALLY_PROJECTS/business_data_view/web/server/src/routes/app/+layout.svelte): Layout component initializes and triggers context fetch effect.
2. [`web/server/src/lib/api.ts`](file:///D:/TALLY_PROJECTS/business_data_view/web/server/src/lib/api.ts): Sends GET `/api/v1/companies` with header `Authorization: Bearer <jwt>`.
3. [`internal/auth/jwt.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/auth/jwt.go): Middleware validates JWT signature and places `user_id` in request context.
4. [`internal/handler/auth.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/handler/auth.go): `GetCompanies` extracts `user_id` from context and queries store.
5. [`internal/store/company.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/store/company.go): Executes `SELECT company_id, name, tally_guid FROM tally.companies WHERE owner_user_id = $1 AND is_active = TRUE`.
6. [`web/server/src/routes/app/+layout.svelte`](file:///D:/TALLY_PROJECTS/business_data_view/web/server/src/routes/app/+layout.svelte): Updates active company selector dropdown in navigation header.

---

### Workflow 8: Financial Statement Reporting (Trial Balance, P&L, Balance Sheet)

**Purpose**: Fetches financial reports from PostgreSQL database views with strict RLS tenant isolation (`app.company_id`), parses exact numeric representations (`apd/v3`), and renders dynamic statement totals in Svelte 5.

#### File Flow Direction:
[`web/server/src/routes/app/reports/trial-balance/+page.svelte`](file:///D:/TALLY_PROJECTS/business_data_view/web/server/src/routes/app/reports/trial-balance/+page.svelte) -> [`web/server/src/lib/api.ts`](file:///D:/TALLY_PROJECTS/business_data_view/web/server/src/lib/api.ts) -> [`cmd/server/main.go`](file:///D:/TALLY_PROJECTS/business_data_view/cmd/server/main.go) -> [`internal/auth/jwt.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/auth/jwt.go) -> [`internal/handler/reports_financial.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/handler/reports_financial.go) -> [`internal/store/tenant.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/store/tenant.go) -> PostgreSQL Database (`reports.trial_balance`, `reports.pnl`, `reports.balance_sheet`) -> [`web/server/src/routes/app/reports/trial-balance/+page.svelte`](file:///D:/TALLY_PROJECTS/business_data_view/web/server/src/routes/app/reports/trial-balance/+page.svelte)

#### Step-by-Step Activity Across Files:
1. [`web/server/src/routes/app/reports/trial-balance/+page.svelte`](file:///D:/TALLY_PROJECTS/business_data_view/web/server/src/routes/app/reports/trial-balance/+page.svelte): Page component initializes context-guarded `$effect` (`if (!companyId) return;`).
2. [`web/server/src/lib/api.ts`](file:///D:/TALLY_PROJECTS/business_data_view/web/server/src/lib/api.ts): Issues GET `/api/v1/reports/trial-balance?company_id=<uuid>`.
3. [`internal/auth/jwt.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/auth/jwt.go): Authenticates JWT bearer token.
4. [`internal/handler/reports_financial.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/handler/reports_financial.go): Extracts `company_id` parameter and invokes store inside `store.WithTenantTx`.
5. [`internal/store/tenant.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/store/tenant.go): Starts transaction and executes `SET LOCAL app.company_id = '<uuid>'`. This unlocks PostgreSQL Row-Level Security policies on `reports.*` views.
6. [`internal/handler/reports_financial.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/handler/reports_financial.go): Queries SQL view `SELECT * FROM reports.trial_balance`. Scans numeric strings into `apd.Decimal`, verifying `cond.Any()` condition flags. Constructs JSON response.
7. [`web/server/src/routes/app/reports/trial-balance/+page.svelte`](file:///D:/TALLY_PROJECTS/business_data_view/web/server/src/routes/app/reports/trial-balance/+page.svelte): Renders data grid. Computes summary totals dynamically using reactive Svelte 5 `$derived` state (`let totalDebit = $derived(...)`).

---

### Workflow 9: Operational Registers & Ledger Voucher Exploration

**Purpose**: Allows users to filter, search, and audit transactional daybooks, sales/purchase registers, cash/bank books, and individual ledger vouchers.

#### File Flow Direction:
[`web/server/src/routes/app/reports/daybook/+page.svelte`](file:///D:/TALLY_PROJECTS/business_data_view/web/server/src/routes/app/reports/daybook/+page.svelte) -> [`web/server/src/lib/api.ts`](file:///D:/TALLY_PROJECTS/business_data_view/web/server/src/lib/api.ts) -> [`cmd/server/main.go`](file:///D:/TALLY_PROJECTS/business_data_view/cmd/server/main.go) -> [`internal/auth/jwt.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/auth/jwt.go) -> [`internal/handler/reports_registers.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/handler/reports_registers.go) -> [`internal/store/tenant.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/store/tenant.go) -> PostgreSQL Database (`tally.vouchers`, `tally.voucher_lines`, `tally.ledgers`) -> [`web/server/src/routes/app/reports/daybook/+page.svelte`](file:///D:/TALLY_PROJECTS/business_data_view/web/server/src/routes/app/reports/daybook/+page.svelte)

#### Step-by-Step Activity Across Files:
1. [`web/server/src/routes/app/reports/daybook/+page.svelte`](file:///D:/TALLY_PROJECTS/business_data_view/web/server/src/routes/app/reports/daybook/+page.svelte): User changes date filters or selects specific voucher types.
2. [`web/server/src/lib/api.ts`](file:///D:/TALLY_PROJECTS/business_data_view/web/server/src/lib/api.ts): Invokes API method (e.g. `api.getDayBook(companyId, fromDate, toDate)`).
3. [`internal/auth/jwt.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/auth/jwt.go): Authenticates request.
4. [`internal/handler/reports_registers.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/handler/reports_registers.go): `DayBook` handler validates parameters and executes query within `store.WithTenantTx`.
5. [`internal/store/tenant.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/store/tenant.go): Applies RLS session variable `app.company_id`.
6. [`internal/handler/reports_registers.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/handler/reports_registers.go): Executes parameterized raw SQL with date boundaries. Formats response lines and running balances.
7. [`web/server/src/routes/app/reports/daybook/+page.svelte`](file:///D:/TALLY_PROJECTS/business_data_view/web/server/src/routes/app/reports/daybook/+page.svelte): Updates table rows and loading/error states (completeness triad).

---

### Workflow 10: Monthly Balance Reconciliation Service

**Purpose**: Calculates monthly cumulative ledger opening and closing balances, verifying zero balance drifts across fiscal periods.

#### File Flow Direction:
[`cmd/server/main.go`](file:///D:/TALLY_PROJECTS/business_data_view/cmd/server/main.go) -> [`internal/handler/admin.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/handler/admin.go) -> [`internal/service/reconcile.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/service/reconcile.go) -> [`internal/store/balance.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/store/balance.go) -> PostgreSQL Database (`tally.monthly_ledger_balances`, `tally.vouchers`, `tally.voucher_lines`)

#### Step-by-Step Activity Across Files:
1. [`cmd/server/main.go`](file:///D:/TALLY_PROJECTS/business_data_view/cmd/server/main.go): Admin triggers POST `/api/v1/admin/reconcile`.
2. [`internal/handler/admin.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/handler/admin.go): `PostReconcile` verifies admin privileges (`is_admin = TRUE`).
3. [`internal/service/reconcile.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/service/reconcile.go): `ReconcileMonthlyBalances(ctx, pool, companyID)` iterates over months in fiscal year.
4. [`internal/store/balance.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/store/balance.go): Computes monthly debit/credit line sums per ledger using `apd/v3`. Compares computed closing balances against previous opening balances.
5. [`internal/store/balance.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/store/balance.go): Upserts monthly summary records into `tally.monthly_ledger_balances`.

---

### Workflow 11: Statutory Tax Compliance, Anomaly & Pattern Audit Engine

**Purpose**: Analyzes vouchers and ledgers for GST/TDS tax compliance mismatches, round-number anomalies, duplicate voucher numbers, and pattern discrepancies.

#### File Flow Direction:
[`web/server/src/routes/app/audits/+page.svelte`](file:///D:/TALLY_PROJECTS/business_data_view/web/server/src/routes/app/audits/+page.svelte) -> [`web/server/src/lib/api.ts`](file:///D:/TALLY_PROJECTS/business_data_view/web/server/src/lib/api.ts) -> [`cmd/server/main.go`](file:///D:/TALLY_PROJECTS/business_data_view/cmd/server/main.go) -> [`internal/auth/jwt.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/auth/jwt.go) -> [`internal/handler/analytics_compliance.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/handler/analytics_compliance.go) & [`internal/handler/analytics_anomalies.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/handler/analytics_anomalies.go) -> [`internal/store/anomalies.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/store/anomalies.go) -> PostgreSQL Database (`analytics.*` views) -> [`web/server/src/routes/app/audits/+page.svelte`](file:///D:/TALLY_PROJECTS/business_data_view/web/server/src/routes/app/audits/+page.svelte)

#### Step-by-Step Activity Across Files:
1. [`web/server/src/routes/app/audits/+page.svelte`](file:///D:/TALLY_PROJECTS/business_data_view/web/server/src/routes/app/audits/+page.svelte): User opens compliance or audit tab.
2. [`web/server/src/lib/api.ts`](file:///D:/TALLY_PROJECTS/business_data_view/web/server/src/lib/api.ts): Invokes GET `/api/v1/analytics/statutory` or GET `/api/v1/anomalies`.
3. [`internal/auth/jwt.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/auth/jwt.go): Authenticates user JWT.
4. [`internal/handler/analytics_compliance.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/handler/analytics_compliance.go) & [`internal/handler/analytics_anomalies.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/handler/analytics_anomalies.go): Validates raw JSON parameters (`json.Valid`) before execution (Rule 4). Calls store query inside `store.WithTenantTx`.
5. [`internal/store/anomalies.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/store/anomalies.go): Queries database compliance views (e.g. `analytics.gst_rate_mismatches`, `analytics.tds_deduction_anomalies`).
6. [`web/server/src/routes/app/audits/+page.svelte`](file:///D:/TALLY_PROJECTS/business_data_view/web/server/src/routes/app/audits/+page.svelte): Displays flagged transactions with tax risk indicators.

---

### Workflow 12: AI Agent Executive Audit Digest & Insights

**Purpose**: Constructs financial context from database views and invokes OpenAI SDK / Vertex AI Gemini to generate executive audit summaries and narrative insights.

#### File Flow Direction:
[`web/server/src/routes/app/dashboard/+page.svelte`](file:///D:/TALLY_PROJECTS/business_data_view/web/server/src/routes/app/dashboard/+page.svelte) -> [`web/server/src/lib/api.ts`](file:///D:/TALLY_PROJECTS/business_data_view/web/server/src/lib/api.ts) -> [`cmd/server/main.go`](file:///D:/TALLY_PROJECTS/business_data_view/cmd/server/main.go) -> [`internal/auth/jwt.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/auth/jwt.go) -> [`internal/handler/ai_agent.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/handler/ai_agent.go) -> [`internal/agent/agent.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/agent/agent.go) & [`internal/agent/client.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/agent/client.go) -> OpenAI SDK / Gemini API -> [`web/server/src/routes/app/dashboard/+page.svelte`](file:///D:/TALLY_PROJECTS/business_data_view/web/server/src/routes/app/dashboard/+page.svelte)

#### Step-by-Step Activity Across Files:
1. [`web/server/src/routes/app/dashboard/+page.svelte`](file:///D:/TALLY_PROJECTS/business_data_view/web/server/src/routes/app/dashboard/+page.svelte): User clicks "Generate AI Executive Digest".
2. [`web/server/src/lib/api.ts`](file:///D:/TALLY_PROJECTS/business_data_view/web/server/src/lib/api.ts): Issues POST `/api/v1/ai/digest` or `/api/v1/ai/insights`.
3. [`internal/handler/ai_agent.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/handler/ai_agent.go): `AIDigest` handler validates payload size (`http.MaxBytesReader` limit `1<<20`). Fetches company financial metrics.
4. [`internal/agent/agent.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/agent/agent.go) & [`internal/agent/client.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/agent/client.go): Initializes OpenAI Go SDK client (`github.com/openai/openai-go`) using the **Responses API**. Passes structured context payload.
5. External OpenAI / Gemini API: Performs structured extraction LLM inference.
6. [`internal/handler/ai_agent.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/handler/ai_agent.go): Receives structured response and returns JSON to client.
7. [`web/server/src/routes/app/dashboard/+page.svelte`](file:///D:/TALLY_PROJECTS/business_data_view/web/server/src/routes/app/dashboard/+page.svelte): Renders AI executive summary cards and anomaly highlights.

---

### Workflow 13: Admin Provisioning & Credential Generation CLI

**Purpose**: Provides CLI subcommands to provision user accounts with hashed passwords and generate 64-character hex Connector API keys.

#### File Flow Direction:
[`cmd/admin/main.go`](file:///D:/TALLY_PROJECTS/business_data_view/cmd/admin/main.go) -> [`migrations/fs.go`](file:///D:/TALLY_PROJECTS/business_data_view/migrations/fs.go) -> [`internal/config/env.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/config/env.go) -> PostgreSQL Database (`tally.users`, `tally.connector_credentials`) -> System Console Output

#### Step-by-Step Activity Across Files:
1. Shell Command Execution: Admin runs `admin create-user` or `admin create-connector-key`.
2. [`cmd/admin/main.go`](file:///D:/TALLY_PROJECTS/business_data_view/cmd/admin/main.go): Loads `.env` file via `config.LoadEnv()`.
3. [`cmd/admin/main.go`](file:///D:/TALLY_PROJECTS/business_data_view/cmd/admin/main.go): `runMigrations()` initializes PostgreSQL pool and executes embedded database migrations (`migrations.FS` via `iofs` driver).
4. `create-user` branch: Hashes plain password using `bcrypt.GenerateFromPassword`. Executes SQL `INSERT INTO tally.users ON CONFLICT (email) DO UPDATE`.
5. `create-connector-key` branch: Generates 32 random bytes (`crypto/rand`) and hex-encodes to a 64-character string. Computes SHA-256 hash (`key_hash`). Inserts hash into `tally.connector_credentials` (pending auto-binding if no company ID provided). Prints plaintext key to console once.

---

### Workflow 14: Interactive SQL REPL Diagnostic Shell

**Purpose**: Runs an interactive SQL query terminal scoped to a tenant company context, enforcing security guards against mutation keywords.

#### File Flow Direction:
[`cmd/repl/main.go`](file:///D:/TALLY_PROJECTS/business_data_view/cmd/repl/main.go) -> [`internal/repl/repl.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/repl/repl.go) -> [`internal/repl/guard.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/repl/guard.go) -> PostgreSQL Database (`pgxpool.Pool`) -> System Console Output

#### Step-by-Step Activity Across Files:
1. Shell Command Execution: User launches `repl -company=<uuid>`.
2. [`cmd/repl/main.go`](file:///D:/TALLY_PROJECTS/business_data_view/cmd/repl/main.go): Parses `-dsn` and `-company` flags, connects `pgxpool.Pool`, verifies ping, and initializes `repl.New(pool, companyID)`.
3. [`internal/repl/repl.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/repl/repl.go): Starts interactive terminal prompt loop `shell.Run()`.
4. [`internal/repl/guard.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/repl/guard.go): User enters a SQL query. `IsQueryAllowed(query)` strips comments (`/*...*/`, `--`) and tests against word-boundary regex (`\b(DROP|ALTER|INSERT|UPDATE|DELETE|TRUNCATE|GRANT|REVOKE|SET)\b`). Rejects mutating queries.
5. [`internal/repl/repl.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/repl/repl.go): Executes query under `SET LOCAL app.company_id = '<uuid>'`. Formats tabular output using `apd/v3` condition flag checking on decimal columns.

---

### Workflow 15: Desktop Control Panel Local UI

**Purpose**: Serves an embedded local web dashboard (`http://localhost:9090`) on the client desktop for monitoring daemon status, configuring Tally URLs, and triggering manual sync cycles.

#### File Flow Direction:
[`web/connector/src/App.svelte`](file:///D:/TALLY_PROJECTS/business_data_view/web/connector/src/App.svelte) -> [`web/connector/src/lib/connector_api.ts`](file:///D:/TALLY_PROJECTS/business_data_view/web/connector/src/lib/connector_api.ts) -> [`cmd/tally_connector/ui.go`](file:///D:/TALLY_PROJECTS/business_data_view/cmd/tally_connector/ui.go) -> [`cmd/tally_connector/main.go`](file:///D:/TALLY_PROJECTS/business_data_view/cmd/tally_connector/main.go) -> Local Control Panel Browser

#### Step-by-Step Activity Across Files:
1. [`cmd/tally_connector/main.go`](file:///D:/TALLY_PROJECTS/business_data_view/cmd/tally_connector/main.go): Main routine launches `go StartControlPanelServer("9090")`.
2. [`cmd/tally_connector/ui.go`](file:///D:/TALLY_PROJECTS/business_data_view/cmd/tally_connector/ui.go): Mounts HTTP routes (`/api/status`, `/api/trigger-sync`, `/api/config`) and serves embedded Vite SPA assets (`web/connector/dist`).
3. [`web/connector/src/App.svelte`](file:///D:/TALLY_PROJECTS/business_data_view/web/connector/src/App.svelte): User opens `http://localhost:9090`. Frontend issues API calls via `connector_api.ts`.
4. [`cmd/tally_connector/ui.go`](file:///D:/TALLY_PROJECTS/business_data_view/cmd/tally_connector/ui.go): Handles status requests safely under `syncStateMu` RLock, returning active company name, poll interval, and cursor watermarks.

---

## 🛠️ Step-by-Step Guide for Updating & Extending Workflows

### 1. How to Add or Modify an Ingestion Workflow

1. **Modify TDL XML Generator**:
   - [`internal/tallyxml/envelope.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/tallyxml/envelope.go) -> Update TDL XML tags or parameters for Tally Prime extraction.
2. **Update Courier Transmission Routine**:
   - [`cmd/tally_connector/main.go`](file:///D:/TALLY_PROJECTS/business_data_view/cmd/tally_connector/main.go) -> Add or modify entity sync functions (`syncMaster`, `syncVouchers`).
3. **Update Wire Contract DTO**:
   - [`internal/tallywire/dto.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/tallywire/dto.go) -> Update JSON payload structs.
4. **Register Route & Middleware**:
   - [`cmd/server/main.go`](file:///D:/TALLY_PROJECTS/business_data_view/cmd/server/main.go) -> Mount endpoint wrapped in `connectorAuth`.
5. **Implement Handler Logic**:
   - [`internal/handler/ingestion.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/handler/ingestion.go) -> Enforce `http.MaxBytesReader`. Track `sync_runs` status.
6. **Implement Database Persistence**:
   - [`internal/store/`](file:///D:/TALLY_PROJECTS/business_data_view/internal/store) -> Write raw SQL using `DBTX` interface. Parse money with `apd/v3` checking `cond.Any()`. Advance cursor monotonically (`maxAlterID > currentCursor`).

---

### 2. How to Add or Modify a Financial Reporting Workflow

1. **Add Database Migration**:
   - [`migrations/`](file:///D:/TALLY_PROJECTS/business_data_view/migrations) -> Add `.sql` file with `ENABLE ROW LEVEL SECURITY` and policies.
2. **Implement Store & Handler**:
   - [`internal/store/`](file:///D:/TALLY_PROJECTS/business_data_view/internal/store) & [`internal/handler/reports_financial.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/handler/reports_financial.go) -> Execute query inside `store.WithTenantTx` to set `app.company_id`.
3. **Register Route in Server**:
   - [`cmd/server/main.go`](file:///D:/TALLY_PROJECTS/business_data_view/cmd/server/main.go) -> Mount under `jwtAuth`.
4. **Define TypeScript Contract**:
   - [`web/server/src/lib/types.ts`](file:///D:/TALLY_PROJECTS/business_data_view/web/server/src/lib/types.ts) -> Add strict TypeScript interfaces matching backend DTOs.
5. **Create Svelte 5 Route Component**:
   - [`web/server/src/routes/app/reports/`](file:///D:/TALLY_PROJECTS/business_data_view/web/server/src/routes/app/reports/) -> Implement the **Completeness Triad** (context-guarded `$effect`, loading state, inline error banner). Calculate summary totals using dynamic `$derived` bindings.

---

## ⚡ Safety Invariants & Architectural Rules Checklist

When modifying or updating application workflows, verify compliance with these mandatory codebase rules (`AGENTS.md`):

- [ ] **Savepoint & Transaction Safety (Rule 1)**: Never execute `CopyFrom` inside savepoint transactions. Wrap RLS queries in `store.WithTenantTx`.
- [ ] **Multi-Tenant Isolation (Rule 2 & Rule 22)**: Explicitly filter by `company_id` or `owner_user_id`. Never use arbitrary `LIMIT 1` user fallback queries. Write cross-tenant isolation tests.
- [ ] **Paisa-Precision Arithmetic (Rule 5)**: Store money as `NUMERIC(28,10)` in SQL and use `github.com/cockroachdb/apd/v3` in Go. Always inspect `cond.Any()` condition flags and parse errors.
- [ ] **Sync Run Telemetry (Rule 8)**: Ensure `sync_runs` status updates to `'failed'` survive transaction rollbacks.
- [ ] **Double-Entry Balance Invariants (Rule 10)**: Insert voucher lines in a single multi-row `INSERT` statement to prevent premature `AFTER STATEMENT` balance check failures.
- [ ] **Global 401 Interceptor & Base Path (Rule 19)**: In SvelteKit frontend API clients, handle 401 redirects using `` `${base}/login` `` imported from `$app/paths`.
- [ ] **Race Detector Compliance (Rule 23)**: Run `go test -race ./...` cleanly. Ensure `sync.RWMutex` covers all shared mutable state.
- [ ] **Cursor Monotonicity (Rule 25)**: Advance `alter_id` cursors only when `maxAlterID > currentCursor`. Never reset cursors backwards.
