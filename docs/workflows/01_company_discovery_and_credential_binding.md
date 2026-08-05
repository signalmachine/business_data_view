# Workflow 01: Company Discovery & Dynamic Credential Auto-Binding

## 1. Metadata & Classification

| Property | Value |
| :--- | :--- |
| **Workflow ID** | `01_company_discovery_and_credential_binding` |
| **Title** | Company Discovery & Dynamic Credential Auto-Binding |
| **Tier** | **Tier 2** (Auth, Multi-tenant Isolation, Dynamic Credential Binding) |
| **Primary Category** | ETL & Master Ingestion |
| **Last Reviewed Date** | 2026-08-05 |
| **Covered Code Base Tags** | `// workflow: company-discovery` |

---

## 2. Intent & Contract

### 2.1 Purpose & Intent
This workflow discovers active Tally Prime companies on the client machine via the desktop courier daemon ([`cmd/tally_connector`](file:///D:/TALLY_PROJECTS/business_data_view/cmd/tally_connector/main.go)), posts company metadata to the Cloud Core API (`POST /api/v1/masters/companies`), upserts company records into `tally.companies`, reconciles company open status (`currently_open`), and auto-binds pending connector credentials (`company_id IS NULL` in `tally.connector_credentials`) to newly registered tenant companies.

### 2.2 Triggers
- **Connector Ticker Interval**: Scheduled sync daemon execution in [`cmd/tally_connector/main.go`](file:///D:/TALLY_PROJECTS/business_data_view/cmd/tally_connector/main.go#L30-L50).
- **Manual Trigger**: Admin or user clicking "Trigger Sync" on the desktop control panel (`web/connector`).

### 2.3 Expected End State
1. All open companies in Tally Prime are recorded in `tally.companies` under `owner_user_id` with `currently_open = TRUE`.
2. Closed or absent companies for that tenant are updated to `currently_open = FALSE`.
3. If the connector API key was un-bound (`company_id IS NULL`), `tally.connector_credentials` is auto-updated to bind `company_id`.
4. In-memory API key resolution cache [`auth.ClearKeyCache()`](file:///D:/TALLY_PROJECTS/business_data_view/internal/auth/connector_auth.go#L31-L33) is purged to ensure subsequent requests resolve the newly bound company context.

---

## 3. Ordered Execution Trace

```mermaid
sequenceDiagram
    autonumber
    participant Daemon as cmd/tally_connector
    participant XMLParser as internal/tallyxml
    participant DTO as internal/tallywire
    participant Server as cmd/server
    participant Auth as internal/auth/connector_auth.go
    participant Handler as internal/handler/ingestion.go
    participant Store as internal/store/company.go
    participant DB as PostgreSQL (tally.companies)

    Daemon->>XMLParser: BuildCompanyDiscoveryExport()
    Daemon->>TallyPrime: HTTP POST (localhost:9000 XML)
    TallyPrime-->>Daemon: Return XML (Company List & Metadata)
    Daemon->>XMLParser: ParseCompanyDiscovery(xmlBytes)
    Daemon->>DTO: Convert to []tallywire.CompanyEntry
    Daemon->>Server: HTTP POST /api/v1/masters/companies (X-Connector-API-Key)
    Server->>Auth: ConnectorAuthMiddleware(pool)
    Auth->>Auth: Compute SHA-256(hashedKey) & Query tally.connector_credentials
    Auth->>Handler: PostCompanies(pool)
    Handler->>Handler: Enforce http.MaxBytesReader(8MB) & Decode JSON
    Handler->>Store: IngestDiscoveredCompany(ctx, tx, params)
    Store->>DB: INSERT ON CONFLICT (tally_guid) DO UPDATE
    Handler->>DB: UPDATE tally.connector_credentials SET company_id = $1 WHERE company_id IS NULL
    Handler->>Auth: ClearKeyCache()
    Handler->>Store: ReconcileCompanyOpenStatus(ctx, tx, ownerUserID, openGUIDs)
    Store->>DB: UPDATE tally.companies SET currently_open = (tally_guid = ANY($1)) WHERE owner_user_id = $2
    Handler->>Daemon: 200 OK Response
```

### 3.1 Step-by-Step Activity Across Files

1. **[`cmd/tally_connector/main.go`](file:///D:/TALLY_PROJECTS/business_data_view/cmd/tally_connector/main.go#L447-L528)**
   - Daemon ticker invokes `syncCompanies(ctx)`.
   - Calls `tallyxml.BuildCompanyDiscoveryExport()` to construct TDL XML payload requesting company names, GUIDs, GSTINs, PANs, and company numbers.

2. **[`internal/tallyxml/company.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/tallyxml/company.go#L21-L86)**
   - `BuildCompanyDiscoveryExport()` generates TDL request envelope.
   - `ParseCompanyDiscovery(reader)` streams XML response and parses `<COMPANY>` nodes into `DiscoveredCompany` structs. Derived PAN is extracted via `DerivePANFromGSTIN(gstin)`.

3. **[`internal/tallywire/company.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/tallywire/company.go)**
   - Maps XML structures into wire DTO `CompanyEntry` objects.
   - Packages request into JSON body `{ "companies": [...] }`.

4. **[`internal/auth/connector_auth.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/auth/connector_auth.go#L35-L113)**
   - Middleware extracts `X-Connector-API-Key` request header.
   - Computes SHA-256 hash `hex.EncodeToString(sha256.Sum256([]byte(apiKey)))`.
   - Checks `keyCache`; on miss, queries `tally.connector_credentials WHERE hashed_key = $1 AND is_active = TRUE`.
   - Attaches resolved `user_id` and `company_id` to HTTP context via `auth.CompanyIDKey` and `auth.UserIDKey`.

5. **[`internal/handler/ingestion.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/handler/ingestion.go#L592-L670)**
   - `PostCompanies(pool)` wraps body reader with `http.MaxBytesReader(w, r.Body, 8<<20)` (Rule 4).
   - Resolves `ownerUserID`: checks context `UserIDKey` or queries `tally.companies` for existing `company_id`. Explicitly fails with HTTP 401 if owner cannot be resolved (Rule 2).
   - Starts parent transaction `tx, err := pool.Begin(ctx)`.
   - Loops over `payload.Companies`:
     - Calls [`store.IngestDiscoveredCompany(ctx, tx, params)`](file:///D:/TALLY_PROJECTS/business_data_view/internal/store/company.go#L41-L61).
     - If `CurrentlyOpen` is true, updates `tally.connector_credentials` setting `company_id = discoveredID` where `company_id IS NULL`.
     - Purges in-memory key cache via [`auth.ClearKeyCache()`](file:///D:/TALLY_PROJECTS/business_data_view/internal/auth/connector_auth.go#L31-L33).
     - Appends GUID to `openGUIDs`.
   - Calls [`store.ReconcileCompanyOpenStatus(ctx, tx, ownerUserID, openGUIDs)`](file:///D:/TALLY_PROJECTS/business_data_view/internal/store/company.go#L63-L74) to set `currently_open = FALSE` for any company owned by `ownerUserID` not present in `openGUIDs`.
   - Commits transaction `tx.Commit(ctx)`.

---

## 4. Data Touched & Relational Schema

### 4.1 PostgreSQL Tables & Triggers

- **`tally.companies`**:
  - Columns: `company_id` (UUID PK), `display_name`, `tally_guid` (UNIQUE), `gstin`, `pan`, `tally_company_number`, `owner_user_id` (FK `tally.users`), `currently_open` (BOOL), `last_seen_in_tally` (TIMESTAMPTZ).
  - Schema Constraints: `UNIQUE (tally_guid)`, `FK owner_user_id REFERENCES tally.users(id) ON DELETE CASCADE`.
  - Database Triggers: `trg_auto_grant_company_owner` (`AFTER INSERT ON tally.companies`) executes `tally.fn_auto_grant_company_owner()` to insert an ownership record into `tally.company_access`.

- **`tally.connector_credentials`**:
  - Columns: `credential_id` (UUID PK), `company_id` (UUID FK nullable), `user_id` (UUID FK), `hashed_key` (TEXT UNIQUE), `is_active` (BOOL), `expires_at` (TIMESTAMPTZ).

- **`tally.credential_events`**:
  - Columns: `id` (UUID PK), `hashed_key` (TEXT FK), `event_type` (`'issued'`, `'first_connected'`, `'authenticated'`, `'company_bound'`, `'rotated'`, `'revoked'`, `'expired'`), `occurred_at` (TIMESTAMPTZ), `metadata` (JSONB).

---

## 5. Transactions, Concurrency & Security

1. **Explicit Owner Scoping (Rule 2)**:
   - `ReconcileCompanyOpenStatus` requires `ownerUserID`. Unscoped `UPDATE tally.companies SET currently_open = FALSE` is strictly prohibited.
2. **Pre-Binding Security Guard (Rule 2 & Rule 27)**:
   - When a connector credential has `company_id IS NULL`, handler MUST NOT fall back to `SELECT id FROM tally.users LIMIT 1`. Fails explicitly with 401 if owner user ID cannot be determined from authenticated key context.
3. **Key Cache Purging**:
   - `auth.ClearKeyCache()` invalidates synchronized `sync.Map` cache entries immediately upon dynamic credential binding so subsequent requests do not use stale context.
4. **Deduplication Invariant (Rule 27)**:
   - SQL `ON CONFLICT (tally_guid) DO UPDATE` ensures `tally.companies` entries remain strictly 1:1 per Tally installation GUID.

---

## 6. Known Weak Points & Edge Cases

1. **Multiple Open Tally Companies Under Same Credential**:
   - If Tally Prime has multiple companies open concurrently, `tally.connector_credentials.company_id` is updated to the last processed open company. Connector requests must pass `X-Company-GUID` or `X-Company-ID` headers to target a specific company.
2. **Empty Discovery Response**:
   - If Tally Prime is running but has zero companies open, `openGUIDs` is empty. `ReconcileCompanyOpenStatus` marks all companies for that user as `currently_open = FALSE` without dropping historical data.

---

## 7. Tests & Verification

- **Store Integration Tests**: [`internal/store/store_integration_test.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/store/store_integration_test.go#L334-L379) (`TestIngestCompany_And_Discovery`, `TestReconcileCompanyOpenStatus_MultiTenantIsolation`).
- **Auth Middleware Tests**: [`internal/auth/auth_test.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/auth/auth_test.go) (`TestConnectorAuthMiddleware_PreBinding`).
- **Run Verification Tag**: `//go:build integration`

---

## 8. Related Workflows

- **[`07_tenant_company_context_resolution.md`](file:///D:/TALLY_PROJECTS/business_data_view/docs/workflows/07_tenant_company_context_resolution.md)**: Consumes companies discovered in Workflow 01 to build UI tenant context and company selection lists.
- **[`13_admin_provisioning_and_cli.md`](file:///D:/TALLY_PROJECTS/business_data_view/docs/workflows/13_admin_provisioning_and_cli.md)**: Generates initial un-bound connector API keys (`company_id IS NULL`) which are dynamically bound during this workflow's discovery run.
- **[`15_desktop_control_panel_local_ui.md`](file:///D:/TALLY_PROJECTS/business_data_view/docs/workflows/15_desktop_control_panel_local_ui.md)**: Displays active discovered company status on the desktop control panel dashboard.
