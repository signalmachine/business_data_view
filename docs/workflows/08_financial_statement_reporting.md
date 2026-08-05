# Workflow 08: Financial Statement Reporting

## 1. Metadata & Classification

| Property | Value |
| :--- | :--- |
| **Workflow ID** | `08_financial_statement_reporting` |
| **Title** | Financial Statement Reporting (Trial Balance, P&L, Balance Sheet) |
| **Tier** | **Tier 2** (Financial Accuracy, RLS Tenant Transaction Boundaries, Paisa Precision `apd/v3`, Reactive `$derived` Totals) |
| **Primary Category** | Reporting & Accounting |
| **Last Reviewed Date** | 2026-08-05 |
| **Covered Code Base Tags** | `// workflow: financial-reporting` |

---

## 2. Intent & Contract

### 2.1 Purpose & Intent
This workflow generates hierarchical financial statements (Trial Balance, Profit & Loss, Balance Sheet) for an authenticated user's active tenant company. It executes SQL queries against RLS-protected database views (`reports.trial_balance`, `reports.pnl`, `reports.balance_sheet`, `reports.group_hierarchy`) within `store.WithTenantTx` closures, parses exact numeric values using CockroachDB [`apd/v3`](file:///D:/TALLY_PROJECTS/business_data_view/internal/handler/reports_financial.go#L14) (checking `cond.Any()` condition flags), constructs multi-level JSON tree structures, and renders dynamic totals in Svelte 5 frontend components using reactive `$derived` bindings.

### 2.2 Triggers
- User navigates to Trial Balance ([`web/server/src/routes/reports/trial-balance/+page.svelte`](file:///D:/TALLY_PROJECTS/business_data_view/web/server/src/routes/reports/trial-balance/+page.svelte)), P&L, or Balance Sheet routes.
- User modifies date filters (`from_date`, `to_date`) or toggles "Hide Zero Balances".

### 2.3 Expected End State
1. PostgreSQL RLS session variable `app.company_id` set via `store.WithTenantTx`.
2. Financial view returned as JSON hierarchy.
3. Frontend component renders loading state, inline error banner (if failed), and dynamic summary totals computed via Svelte 5 `$derived` state (Rule 13, Rule 21).

---

## 3. Ordered Execution Trace

```mermaid
sequenceDiagram
    autonumber
    participant UI as web/server/src/routes/reports/trial-balance/+page.svelte
    participant API as web/server/src/lib/api.ts
    participant Server as cmd/server/main.go
    participant JWT as internal/auth/jwt_auth.go
    participant Handler as internal/handler/reports_financial.go
    participant Store as internal/store/tenant.go
    participant APD as cockroachdb/apd/v3
    participant DB as PostgreSQL (reports.trial_balance)

    UI->>UI: $effect context guard (if (!companyId) return)
    UI->>API: getTrialBalance(companyId, fromDate, toDate, hideZero)
    API->>Server: GET /api/v1/reports/trial-balance?company_id=<uuid>&from_date=...
    Server->>JWT: JWTAuthMiddleware(secret)
    JWT->>Handler: TrialBalance(pool)
    Handler->>Store: ValidateUserCompanyAccess(r.Context(), pool, userID, companyID)
    Handler->>Store: WithTenantTx(r.Context(), pool, companyID, txFunc)
    Store->>DB: BEGIN + SET LOCAL app.company_id = '<uuid>' (Unlocks RLS)
    Handler->>DB: SELECT * FROM reports.trial_balance WHERE company_id = $1
    DB-->>Handler: Return SQL Rows
    
    loop For Each Row
        Handler->>APD: NewFromString(closing_balance) -> Check parseErr & cond.Any()
        Handler->>Handler: Build hierarchical node tree (Group -> Parent -> Ledger)
    end
    
    Handler-->>API: 200 OK { nodes: [...], total_closing_debit, total_closing_credit, is_balanced }
    API-->>UI: Populate data store
    UI->>UI: Compute summary totals via let totalDebit = $derived(...)
    UI->>UI: Render Data Grid & Completeness Triad UI
```

### 3.1 Step-by-Step Activity Across Files

1. **[`web/server/src/routes/reports/trial-balance/+page.svelte`](file:///D:/TALLY_PROJECTS/business_data_view/web/server/src/routes/reports/trial-balance/+page.svelte)**
   - Page component initializes context-guarded `$effect` (Rule 14 & Rule 21):
     `$effect(() => { if (!companyId) return; fetchReport(); })`.
   - Calls `api.getTrialBalance(companyId, fromDate, toDate, hideZero)` from [`web/server/src/lib/api.ts`](file:///D:/TALLY_PROJECTS/business_data_view/web/server/src/lib/api.ts).

2. **[`cmd/server/main.go`](file:///D:/TALLY_PROJECTS/business_data_view/cmd/server/main.go)**
   - Routes request to `handler.TrialBalance(pool)` under `jwtAuth`.

3. **[`internal/handler/reports_financial.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/handler/reports_financial.go#L63-L421)**
   - `TrialBalance(pool)` parses `company_id` UUID and verifies user access via [`store.ValidateUserCompanyAccess`](file:///D:/TALLY_PROJECTS/business_data_view/internal/store/tenant.go#L37-L63).
   - Executes query wrapped inside [`store.WithTenantTx(r.Context(), pool, companyID, func(tx pgx.Tx) error { ... })`](file:///D:/TALLY_PROJECTS/business_data_view/internal/store/tenant.go#L14-L33) (Rule 1):
     - Session query `SET LOCAL app.company_id = '<uuid>'` is executed inside transaction before querying RLS views.
     - Queries `reports.trial_balance` or dynamic date-filtered SQL aggregation.
   - For each row, scans numeric columns into string buffers and parses with `dec.SetString(s)` / `apd.NewFromString(s)`:
     - Inspects `cond.Any()` flags on decimal amounts (Rule 5). Performs `apdCtx := apd.BaseContext.WithPrecision(34)` additions.
   - Builds nested JSON tree structure (`nodes`).

4. **[`web/server/src/routes/reports/trial_balance/+page.svelte`](file:///D:/TALLY_PROJECTS/business_data_view/web/server/src/routes/reports/trial_balance/+page.svelte)**
   - Receives JSON payload and renders data grid.
   - Summaries are computed dynamically using Svelte 5 `$derived` state (`$derived(reportResponse?.total_closing_debit || '0.00')`). Static or fabricated HTML totals are strictly prohibited (Rule 13).

---

## 4. Data Touched & Relational Schema

### 4.1 PostgreSQL RLS Views
- **`reports.trial_balance`**: `WITH (security_invoker = true)`.
- **`reports.pnl`**: `WITH (security_invoker = true)`.
- **`reports.balance_sheet`**: `WITH (security_invoker = true)`.
- **`reports.group_hierarchy`**: Recursive parent-child group mapping.
- RLS Policy: `CREATE POLICY tenant_isolation_policy ON ... USING (company_id = NULLIF(current_setting('app.company_id', true), '')::uuid)`.

---

## 5. Transactions, Concurrency & Security

1. **Mandatory Tenant Session Injection (Rule 1)**:
   - Querying RLS-protected tables directly against `*pgxpool.Pool` without setting `app.company_id` causes RLS policies to silently filter all rows and return empty results. All read queries MUST use `store.WithTenantTx`.
2. **Paisa Precision (Rule 5)**:
   - Financial report totals use `github.com/cockroachdb/apd/v3`. Condition flags (`!cond.Any()`) are inspected after every arithmetic operation.
3. **No Hardcoded Totals in UI (Rule 13)**:
   - Summary rows MUST calculate totals dynamically from reactive `$derived` bindings.

---

## 6. Known Weak Points & Edge Cases

1. **Bypassing `WithTenantTx` on RLS Views**:
   - Querying `reports.trial_balance` directly with `pool.Query` returns 0 rows due to RLS session variable absence. Always use `store.WithTenantTx`.

---

## 7. Tests & Verification

- **Financial Reporting Tests**: [`internal/handler/handler_test.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/handler/handler_test.go) (`TestTrialBalance_RLSIsolation`).
- **Store Integration Tests**: [`internal/store/tenant_integration_test.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/store/tenant_integration_test.go).

---

## 8. Related Workflows

- **[`03_double_entry_voucher_ingestion.md`](file:///D:/TALLY_PROJECTS/business_data_view/docs/workflows/03_double_entry_voucher_ingestion.md)**: Supplies underlying transaction line items aggregated by these financial statements.
- **[`07_tenant_company_context_resolution.md`](file:///D:/TALLY_PROJECTS/business_data_view/docs/workflows/07_tenant_company_context_resolution.md)**: Supplies active `company_id` for RLS tenant transaction binding.
- **[`10_monthly_balance_reconciliation_service.md`](file:///D:/TALLY_PROJECTS/business_data_view/docs/workflows/10_monthly_balance_reconciliation_service.md)**: Reconciles monthly balance integrity supporting these financial statements.
