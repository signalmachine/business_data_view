# Workflow 09: Operational Registers & Ledger Voucher Exploration

## 1. Metadata & Classification

| Property | Value |
| :--- | :--- |
| **Workflow ID** | `09_operational_registers_and_ledger_exploration` |
| **Title** | Operational Registers & Ledger Voucher Exploration |
| **Tier** | **Tier 1** (Operational Reporting, Parameterized Date Boundary Scoping, RLS Enforcement) |
| **Primary Category** | Reporting & Exploration |
| **Last Reviewed Date** | 2026-08-05 |
| **Covered Code Base Tags** | `// workflow: registers-exploration` |

---

## 2. Intent & Contract

### 2.1 Purpose & Intent
This workflow enables users to filter, search, and audit transactional registers (Daybook, Sales Register, Purchase Register, Cash/Bank Books, and Ledger Vouchers). It receives parameter inputs (date range `from_date`/`to_date`, voucher type, ledger GUID), executes parameterized SQL queries within RLS transactions (`store.WithTenantTx`), calculates running balances using `apd/v3`, and returns structured item lists for frontend rendering.

### 2.2 Triggers
- User opens Daybook ([`web/server/src/routes/reports/day_book/+page.svelte`](file:///D:/TALLY_PROJECTS/business_data_view/web/server/src/routes/reports/day_book/+page.svelte)) or Ledger Vouchers page.
- User adjusts date range sliders, search text, or register filters.

### 2.3 Expected End State
1. Parameterized SQL query executes under `app.company_id` RLS session context.
2. Running balances computed accurately per row.
3. Frontend Svelte 5 component updates table rows, loading spinners, and error banners (Completeness Triad, Rule 21).

---

## 3. Ordered Execution Trace

```mermaid
sequenceDiagram
    autonumber
    participant UI as web/server/src/routes/reports/day_book/+page.svelte
    participant API as web/server/src/lib/api.ts
    participant Server as cmd/server/main.go
    participant Handler as internal/handler/reports_registers.go & reports_ledgers.go
    participant Store as internal/store/tenant.go
    participant DB as PostgreSQL (tally.vouchers, tally.voucher_lines)

    UI->>UI: $effect context guard (if (!companyId) return)
    UI->>API: getDaybook(companyId, fromDate, toDate, voucherType)
    API->>Server: GET /api/v1/reports/daybook?company_id=<uuid>&from_date=...
    Server->>Handler: Daybook(pool)
    Handler->>Store: WithTenantTx(r.Context(), pool, companyID, txFunc)
    Store->>DB: BEGIN + SET LOCAL app.company_id = '<uuid>'
    Handler->>DB: SELECT v.vch_date, v.voucher_number, v.voucher_type, v.party_ledger, v.amount ...
    DB-->>Handler: Return SQL Rows
    Handler->>Handler: Calculate running balances & format JSON
    Handler-->>API: 200 OK { data: [...], running_total }
    API-->>UI: Update reactive state
```

### 3.1 Step-by-Step Activity Across Files

1. **[`web/server/src/routes/reports/day_book/+page.svelte`](file:///D:/TALLY_PROJECTS/business_data_view/web/server/src/routes/reports/day_book/+page.svelte)**
   - Implements completeness triad:
     - Real Data Fetch: Context-guarded `$effect` calling `api.reports.daybook(...)`.
     - Loading State: Skeleton UI rendered while `loading = true`.
     - Error State: Inline diagnostic banner rendered on API failure.

2. **[`cmd/server/main.go`](file:///D:/TALLY_PROJECTS/business_data_view/cmd/server/main.go)**
   - Routes request to `handler.Daybook(pool)`, `handler.SalesRegister(pool)`, `handler.CashBankBooks(pool)`, or `handler.LedgerVouchers(pool)`.

3. **[`internal/handler/reports_registers.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/handler/reports_registers.go#L39-L321)** & **[`reports_ledgers.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/handler/reports_ledgers.go#L48-L280)**
   - Validates input parameters (`from_date`, `to_date`, `ledger_guid`).
   - Executes queries within [`store.WithTenantTx`](file:///D:/TALLY_PROJECTS/business_data_view/internal/store/tenant.go#L14-L33) to set `app.company_id`.
   - Performs SQL filtering on `reports.daybook`, `reports.sales_register`, `reports.cash_bank_books`, and `reports.ledger_vouchers`.
   - Scans numeric fields into `apd.Decimal`, confirming `!cond.Any()` condition flags (Rule 5).

---

## 4. Data Touched & Relational Schema

### 4.1 PostgreSQL RLS Views
- **`reports.daybook`**: Daily voucher register.
- **`reports.cash_bank_books`**: Cash and bank ledger transactions.
- **`reports.sales_register`**: Sales voucher transactions.
- **`reports.purchase_register`**: Purchase voucher transactions.
- **`reports.ledger_vouchers`**: Individual ledger voucher lines.
- RLS Policy: Session variable `app.company_id` enforced.

---

## 5. Transactions, Concurrency & Security

1. **SQL Injection Security Guard**:
   - All filter parameters (`from_date`, `to_date`, `voucher_type`, `ledger_guid`) are passed as explicit SQL positional arguments (`$1`, `$2`, `$3`). Concatenating unsanitized user strings into SQL queries is prohibited.
2. **RLS Context Safety (Rule 1)**:
   - Querying `reports.*` views MUST run inside `store.WithTenantTx` to prevent returning empty result sets due to RLS filtering.

---

## 6. Known Weak Points & Edge Cases

1. **Date Bounds Format**:
   - `parseDateRangeParams` verifies `YYYY-MM-DD` string format, failing early with HTTP 400 on invalid date strings before executing database queries.

---

## 7. Tests & Verification

- **Register Handler Tests**: [`internal/handler/handler_test.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/handler/handler_test.go) (`TestDaybook_DateRangeFiltering`).

---

## 8. Related Workflows

- **[`03_double_entry_voucher_ingestion.md`](file:///D:/TALLY_PROJECTS/business_data_view/docs/workflows/03_double_entry_voucher_ingestion.md)**: Supplies underlying transaction line items explored in registers.
- **[`08_financial_statement_reporting.md`](file:///D:/TALLY_PROJECTS/business_data_view/docs/workflows/08_financial_statement_reporting.md)**: Shares hierarchical group and ledger context with these registers.
