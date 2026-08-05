# Workflow 07: Tenant Company Context Resolution

## 1. Metadata & Classification

| Property | Value |
| :--- | :--- |
| **Workflow ID** | `07_tenant_company_context_resolution` |
| **Title** | Tenant Company Context Resolution |
| **Tier** | **Tier 2** (Multi-Tenant Isolation, Owner Scoping, RLS Session Injection) |
| **Primary Category** | Multi-Tenant Security & Navigation |
| **Last Reviewed Date** | 2026-08-05 |
| **Covered Code Base Tags** | `// workflow: tenant-context` |

---

## 2. Intent & Contract

### 2.1 Purpose & Intent
This workflow resolves the active tenant company context for an authenticated user when they open the web application. It queries companies owned by or accessible to the user (`owner_user_id` or `tally.company_access`), binds the active company ID in frontend application state (`+layout.svelte`), and supplies `company_id` to subsequent reporting endpoints to execute RLS session initialization (`SET LOCAL app.company_id = '<uuid>'`).

### 2.2 Triggers
- Frontend application layout mount [`web/server/src/routes/+layout.svelte`](file:///D:/TALLY_PROJECTS/business_data_view/web/server/src/routes/+layout.svelte).
- User selects a different company from the dropdown selector in the navigation header.

### 2.3 Expected End State
1. Authenticated user receives list of active companies [`tally.companies`](file:///D:/TALLY_PROJECTS/business_data_view/internal/store/company.go#L63-L74) owned by `owner_user_id` or granted via `tally.company_access`.
2. First company or selected company UUID set in Svelte 5 context.
3. Protected pages verify `if (!companyId) return;` before firing downstream reporting API calls.

---

## 3. Ordered Execution Trace

```mermaid
sequenceDiagram
    autonumber
    participant Layout as web/server/src/routes/+layout.svelte
    participant API as web/server/src/lib/api.ts
    participant Server as cmd/server/main.go
    participant JWT as internal/auth/jwt_auth.go
    participant Handler as internal/handler/auth.go
    participant Store as internal/store/company.go
    participant DB as PostgreSQL (tally.companies)

    Layout->>Layout: $effect context guard initialization
    Layout->>API: getCompanies()
    API->>Server: GET /api/v1/companies (Header: Authorization Bearer <jwt>)
    Server->>JWT: JWTAuthMiddleware(secret)
    JWT->>JWT: Extract user_id from token claims & place in Context
    JWT->>Handler: GetCompanies(pool)
    Handler->>Store: ListUserCompanies(ctx, pool, userID)
    Store->>DB: SELECT c.company_id, c.display_name ... FROM tally.companies c WHERE ...
    DB-->>Handler: Return []Company
    Handler-->>API: 200 OK { companies: [...] }
    API-->>Layout: Set active company ID & update dropdown state
```

### 3.1 Step-by-Step Activity Across Files

1. **[`web/server/src/routes/+layout.svelte`](file:///D:/TALLY_PROJECTS/business_data_view/web/server/src/routes/+layout.svelte)**
   - Component initializes reactive effect `$effect(() => { fetchCompanies(); })`.
   - Calls `api.getCompanies()` from [`web/server/src/lib/api.ts`](file:///D:/TALLY_PROJECTS/business_data_view/web/server/src/lib/api.ts).

2. **[`cmd/server/main.go`](file:///D:/TALLY_PROJECTS/business_data_view/cmd/server/main.go)**
   - Routes request to `handler.GetCompanies(pool)` wrapped in `jwtAuth` middleware.

3. **[`internal/auth/jwt_auth.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/auth/jwt_auth.go#L25-L79)**
   - Validates JWT bearer token, extracts `user_id` claim, and places `auth.UserIDKey` into `r.Context()`.

4. **[`internal/handler/auth.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/handler/auth.go#L81-L148)**
   - `GetCompanies(pool)` extracts `userID` from context.
   - Executes query:
     `SELECT c.company_id, c.display_name, c.tally_guid, COALESCE(c.books_begin_from::text, '2024-04-01'), c.currently_open FROM tally.companies c WHERE c.is_active = TRUE AND (c.owner_user_id = $1 OR EXISTS (SELECT 1 FROM tally.company_access ca WHERE ca.company_id = c.company_id AND ca.user_id = $1)) ORDER BY c.display_name`.
   - Returns JSON array of authorized company objects.

5. **[`web/server/src/routes/+layout.svelte`](file:///D:/TALLY_PROJECTS/business_data_view/web/server/src/routes/+layout.svelte)**
   - Stores resolved company array and sets active `companyId` in layout context. Child pages consume `companyId` via context subscriptions.

---

## 4. Data Touched & Relational Schema

### 4.1 PostgreSQL Tables
- **`tally.companies`**: Filtered by `owner_user_id = $1` or `tally.company_access`.
- **`tally.company_access`**: `company_id`, `user_id`, `access_level`.

---

## 5. Transactions, Concurrency & Security

1. **Owner & Explicit Access User Scoping (Rule 2)**:
   - Handler queries MUST strictly filter by `owner_user_id = $1` or `tally.company_access`. Returning companies across tenants or using `LIMIT 1` unscoped queries is prohibited.
2. **Context-Guarded API Effects (Rule 14)**:
   - Child page `$effect` blocks MUST include `if (!companyId) return;` to prevent sending un-scoped API requests with undefined query parameters on initial page load.

---

## 6. Known Weak Points & Edge Cases

1. **User With Zero Registered Companies**:
   - If user has logged in but no Tally company has been synced yet, `getCompanies` returns empty array `{ companies: [] }`. Layout displays an "Awaiting Connector Sync" empty state card instructing user to run `cmd/tally_connector`.

---

## 7. Tests & Verification

- **Multi-Tenant Integration Tests**: [`internal/store/tenant_integration_test.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/store/tenant_integration_test.go) (`TestListUserCompanies_MultiTenantIsolation`).

---

## 8. Related Workflows

- **[`01_company_discovery_and_credential_binding.md`](file:///D:/TALLY_PROJECTS/business_data_view/docs/workflows/01_company_discovery_and_credential_binding.md)**: Populates `tally.companies` records resolved by this workflow.
- **[`06_user_authentication_and_jwt_session.md`](file:///D:/TALLY_PROJECTS/business_data_view/docs/workflows/06_user_authentication_and_jwt_session.md)**: Authenticates user identity before resolving context.
- **[`08_financial_statement_reporting.md`](file:///D:/TALLY_PROJECTS/business_data_view/docs/workflows/08_financial_statement_reporting.md)**: Consumes active `company_id` to set `app.company_id` RLS session variables.
