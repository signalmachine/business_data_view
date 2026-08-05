# Final Implementation Plan: Financial Reporting Layer Fixes

**Document:** `docs/pending/final_fix_plan.md`  
**Target Scope:** Trial Balance, Profit & Loss (P&L), Balance Sheet, Connector Stock Ingestion, API Wire Contracts, and Svelte UI PeriodPicker Integration.  
**Architectural Mandate:** **Zero Business Logic in Frontend.** All accounting logic, COGS derivations, Working Capital math, group hierarchy rollups, decimal rounding via `apd/v3`, and date-range aggregations reside **exclusively in the Go backend and PostgreSQL view layer**. The Svelte SPA acts strictly as a thin presentation layer rendering pre-formatted strings returned by Go handlers.

---

## 1. Executive Summary & Root Cause Corrections

Previous iterations resolved group hierarchy anchoring (`0011` migration) but left several critical bugs in report generation and accounting logic:

1. **Closing Stock Revenue Inflation (P&L)**: Closing stock was credited under `primary_group = 'Sales Accounts'`, artificially inflating Sales Revenue. **Fix**: Reclassify Closing Stock credit under `Direct Expenses` to reduce Cost of Goods Sold ($\text{COGS} = \text{Opening Stock} + \text{Purchases} + \text{Direct Expenses} - \text{Closing Stock}$).
2. **Incorrect Working Capital Formula**: Working Capital was computed as $\text{Total Assets} - \text{Total Liabilities}$ (which equals Equity/Net Worth). **Fix**: Compute Working Capital in Go backend strictly as $\text{Current Assets} - \text{Current Liabilities}$.
3. **Missing Date-Range Filtering**: SQL views and Go handlers ignored `from_date` and `to_date`, causing report queries to calculate all-time cumulative figures and making the UI `<PeriodPicker />` non-functional. **Fix**: Wire `from_date` and `to_date` through SQL queries/views, Go handlers, `api.ts`, and Svelte route components.
4. **Fragile Asset/Liability Substring Matching**: Balance Sheet relied on fuzzy string matches (e.g. `strings.Contains(pgLower, "bank")`), causing loan groups like "Reserve Bank Loan" to be misclassified as Assets. **Fix**: Use deterministic primary group nature and SQL metadata in Go backend.
5. **Loose Substring Matches in `PnL()`**: `"direct expense"` matched `"Indirect Expenses"`. **Fix**: Use exact string matching in Go handler switch blocks.
6. **Missing Net Profit Flow**: Net Profit was not integrated into the Balance Sheet liabilities/assets. **Fix**: Flow Net Profit to Liabilities (if positive) or Assets (if negative) in Go handler.
7. **Rule 5 `apd/v3` Error Swallowing**: Condition flags and string parse errors were silently ignored. **Fix**: Enforce strict error propagation (`if err != nil || cond.Any() { return 500 }`).
8. **Frontend Type Precision**: `types.ts` allowed `number | string`, leading to client-side IEEE 754 floating-point arithmetic. **Fix**: Enforce strict `string` monetary types across frontend contracts, removing all client-side numeric math.

---

## 2. Phase 1: SQL Database Layer (Migration `0014_financial_reporting_fixes`)

Create migration `migrations/0014_financial_reporting_fixes.up.sql` and `migrations/0014_financial_reporting_fixes.down.sql`.

### 2.1 Up Migration (`migrations/0014_financial_reporting_fixes.up.sql`)

```sql
-- 0014_financial_reporting_fixes.up.sql

DROP VIEW IF EXISTS reports.balance_sheet;
DROP VIEW IF EXISTS reports.pnl;
DROP VIEW IF EXISTS reports.trial_balance;
DROP VIEW IF EXISTS reports.ledgers_all;
DROP VIEW IF EXISTS reports.stock_valuation_entries;

-- Pure passthrough view for physical ledgers
CREATE OR REPLACE VIEW reports.ledgers_all WITH (security_invoker = true) AS
SELECT company_id, ledger_guid, name AS ledger_name, parent_group, opening_balance, is_deleted, FALSE AS is_virtual
FROM tally.ledgers;

-- Single source of truth for stock valuation entries consumed across reporting views.
-- Canonical debit/credit convention: positive = debit, negative = credit.
CREATE OR REPLACE VIEW reports.stock_valuation_entries WITH (security_invoker = true) AS
-- Opening Stock: Trading Account debit
SELECT
    company_id,
    md5(company_id::text || ':opening-stock')::uuid AS ledger_guid,
    'Opening Stock' AS ledger_name,
    'Current Assets' AS parent_group,
    'Direct Expenses' AS primary_group,
    COALESCE(SUM(opening_value), 0)::numeric(28,10) AS amount
FROM tally.stock_items
WHERE NOT is_deleted
GROUP BY company_id
HAVING SUM(opening_value) <> 0

UNION ALL

-- Closing Stock: Balance Sheet Asset
SELECT
    company_id,
    md5(company_id::text || ':closing-stock-asset')::uuid,
    'Closing Stock',
    'Current Assets',
    'Current Assets',
    COALESCE(SUM(closing_value), 0)::numeric(28,10)
FROM tally.stock_items
WHERE NOT is_deleted
GROUP BY company_id
HAVING SUM(closing_value) <> 0

UNION ALL

-- Closing Stock: Trading Account Credit offsetting COGS (classified under Direct Expenses as a negative debit)
SELECT
    company_id,
    md5(company_id::text || ':closing-stock-cogs-credit')::uuid,
    'Closing Stock (Valuation Credit)',
    'Current Assets',
    'Direct Expenses',
    -1 * COALESCE(SUM(closing_value), 0)::numeric(28,10)
FROM tally.stock_items
WHERE NOT is_deleted
GROUP BY company_id
HAVING SUM(closing_value) <> 0;

-- Trial Balance View (Master Ledger Balances)
CREATE OR REPLACE VIEW reports.trial_balance WITH (security_invoker = true) AS
SELECT
    l.company_id, l.ledger_guid, l.ledger_name, l.parent_group, l.opening_balance,
    COALESCE(SUM(CASE WHEN v.voucher_guid IS NOT NULL AND vl.side = 'debit' THEN vl.amount ELSE 0 END), 0) AS total_debit,
    COALESCE(SUM(CASE WHEN v.voucher_guid IS NOT NULL AND vl.side = 'credit' THEN vl.amount ELSE 0 END), 0) AS total_credit,
    l.opening_balance
      + COALESCE(SUM(CASE WHEN v.voucher_guid IS NOT NULL AND vl.side = 'debit' THEN vl.amount
                          WHEN v.voucher_guid IS NOT NULL AND vl.side = 'credit' THEN -vl.amount ELSE 0 END), 0) AS closing_balance,
    l.is_virtual
FROM reports.ledgers_all l
LEFT JOIN tally.voucher_lines vl ON vl.company_id = l.company_id AND vl.ledger_guid = l.ledger_guid
LEFT JOIN tally.vouchers v ON v.company_id = vl.company_id AND v.voucher_guid = vl.voucher_guid
 AND NOT v.is_deleted AND NOT v.is_cancelled AND NOT v.is_optional AND NOT v.is_scenario AND NOT v.is_postdated
WHERE NOT l.is_deleted
GROUP BY l.company_id, l.ledger_guid, l.ledger_name, l.parent_group, l.opening_balance, l.is_virtual

UNION ALL

SELECT company_id, ledger_guid, ledger_name, parent_group,
       0::numeric(28,10), 0::numeric(28,10), 0::numeric(28,10), amount, TRUE
FROM reports.stock_valuation_entries
WHERE primary_group = 'Current Assets';

-- P&L View
CREATE OR REPLACE VIEW reports.pnl WITH (security_invoker = true) AS
SELECT
    l.company_id, l.ledger_guid, l.name AS ledger_name, l.parent_group,
    COALESCE(gh.root_primary_group, l.parent_group) AS primary_group,
    CASE
        WHEN COALESCE(gh.root_primary_group, l.parent_group) IN ('Sales Accounts', 'Direct Incomes', 'Indirect Incomes')
        THEN -l.opening_balance + COALESCE(SUM(CASE WHEN v.voucher_guid IS NOT NULL AND vl.side = 'credit' THEN vl.amount
                                                    WHEN v.voucher_guid IS NOT NULL AND vl.side = 'debit' THEN -vl.amount ELSE 0 END), 0)
        ELSE l.opening_balance + COALESCE(SUM(CASE WHEN v.voucher_guid IS NOT NULL AND vl.side = 'debit' THEN vl.amount
                                                   WHEN v.voucher_guid IS NOT NULL AND vl.side = 'credit' THEN -vl.amount ELSE 0 END), 0)
    END AS net_amount
FROM tally.ledgers l
LEFT JOIN reports.group_hierarchy gh ON l.company_id = gh.company_id AND l.parent_group = gh.group_name
LEFT JOIN tally.voucher_lines vl ON vl.company_id = l.company_id AND vl.ledger_guid = l.ledger_guid
LEFT JOIN tally.vouchers v ON v.company_id = vl.company_id AND v.voucher_guid = vl.voucher_guid
 AND NOT v.is_deleted AND NOT v.is_cancelled AND NOT v.is_optional AND NOT v.is_scenario AND NOT v.is_postdated
WHERE NOT l.is_deleted
  AND (
      COALESCE(gh.root_primary_group, l.parent_group) IN ('Sales Accounts', 'Purchase Accounts', 'Direct Expenses', 'Indirect Expenses', 'Direct Incomes', 'Indirect Incomes')
      OR COALESCE(gh.is_revenue, FALSE) = TRUE
  )
GROUP BY l.company_id, l.ledger_guid, l.name, l.parent_group, COALESCE(gh.root_primary_group, l.parent_group), l.opening_balance

UNION ALL

SELECT
    company_id, ledger_guid, ledger_name, parent_group, primary_group, amount AS net_amount
FROM reports.stock_valuation_entries
WHERE primary_group = 'Direct Expenses';

-- Balance Sheet View
CREATE OR REPLACE VIEW reports.balance_sheet WITH (security_invoker = true) AS
SELECT
    l.company_id, l.ledger_guid, l.name AS ledger_name, l.parent_group,
    COALESCE(gh.root_primary_group, l.parent_group) AS primary_group,
    l.opening_balance
      + COALESCE(SUM(CASE WHEN v.voucher_guid IS NOT NULL AND vl.side = 'debit' THEN vl.amount
                          WHEN v.voucher_guid IS NOT NULL AND vl.side = 'credit' THEN -vl.amount ELSE 0 END), 0) AS closing_balance,
    FALSE AS is_virtual
FROM tally.ledgers l
LEFT JOIN reports.group_hierarchy gh ON l.company_id = gh.company_id AND l.parent_group = gh.group_name
LEFT JOIN tally.voucher_lines vl ON vl.company_id = l.company_id AND vl.ledger_guid = l.ledger_guid
LEFT JOIN tally.vouchers v ON v.company_id = vl.company_id AND v.voucher_guid = vl.voucher_guid
 AND NOT v.is_deleted AND NOT v.is_cancelled AND NOT v.is_optional AND NOT v.is_scenario AND NOT v.is_postdated
WHERE NOT l.is_deleted
  AND (
      COALESCE(gh.root_primary_group, l.parent_group) NOT IN ('Sales Accounts', 'Purchase Accounts', 'Direct Expenses', 'Indirect Expenses', 'Direct Incomes', 'Indirect Incomes')
      AND COALESCE(gh.is_revenue, FALSE) = FALSE
  )
GROUP BY l.company_id, l.ledger_guid, l.name, l.parent_group, COALESCE(gh.root_primary_group, l.parent_group), l.opening_balance

UNION ALL

SELECT company_id, ledger_guid, ledger_name, parent_group, primary_group, amount, TRUE
FROM reports.stock_valuation_entries
WHERE primary_group = 'Current Assets';
```

### 2.2 Down Migration (`migrations/0014_financial_reporting_fixes.down.sql`)

Reverts views to `0013` definitions cleanly.

---

## 3. Phase 2: Connector Parser & Store Ingestion

1. **`internal/tallyxml/parser.go`**: Verify `StockItem` fetch list includes `<FETCH>ClosingBalance</FETCH>` and `<FETCH>ClosingValue</FETCH>`.
2. **`cmd/tally_connector/main.go`**: Verify XML decoding tags for `CLOSINGBALANCE` and `CLOSINGVALUE`.
3. **`internal/tallywire/types.go`**: Include `closing_balance` and `closing_value` in `StockItemEntry`.
4. **`internal/store/ledger.go`**: Verify `IngestStockItem` parses opening/closing values via `apd.NewFromString` without invoking ledger sign-inversion helpers (stock valuations remain non-inverted).

---

## 4. Phase 3: Go Reporting Handlers & Business Logic (`internal/handler/reports_financial.go`)

*Note: All business logic, subtotal calculations, Working Capital derivations, Net Profit integrations, and Paisa-precision decimal math are performed strictly in Go handlers using `apd/v3`.*

### 4.1 Date Parsing Helper
Add a helper in `reports_financial.go` to extract and validate `from_date` and `to_date` query parameters (`YYYY-MM-DD`).

### 4.2 `TrialBalance()` Handler Updates
* Read `from_date` and `to_date` from `r.URL.Query()`.
* When date parameters are provided, add a parameterized SQL `WHERE v.date >= $2 AND v.date <= $3` filter on voucher joining.
* Enforce Rule 5 `apd/v3` error propagation (`if err != nil || cond.Any() { log.Printf(...); http.Error(...); return }`).

### 4.3 `PnL()` Handler Updates
* Parse `from_date` and `to_date`. Filter vouchers by date range when provided.
* Use exact string matching in primary group switch:
  ```go
  switch pg {
  case "Sales Accounts", "Direct Incomes", "Indirect Incomes":
      salesItems = append(salesItems, pnlSectionItemDTO{Name: item.LedgerName, ParentGroup: item.ParentGroup, Amount: formatAmountDec(&amtDec)})
      _, _ = apdCtx.Add(&salesTotalDec, &salesTotalDec, &amtDec)
  case "Purchase Accounts", "Direct Expenses":
      cogsItems = append(cogsItems, pnlSectionItemDTO{Name: item.LedgerName, ParentGroup: item.ParentGroup, Amount: formatAmountDec(&amtDec)})
      _, _ = apdCtx.Add(&cogsTotalDec, &cogsTotalDec, &amtDec)
  case "Indirect Expenses":
      indirectItems = append(indirectItems, pnlSectionItemDTO{Name: item.LedgerName, ParentGroup: item.ParentGroup, Amount: formatAmountDec(&amtDec)})
      _, _ = apdCtx.Add(&indirectTotalDec, &indirectTotalDec, &amtDec)
  default:
      log.Printf("[PnL Warning] unrecognized primary_group %q for ledger %q — excluded from P&L", pg, item.LedgerName)
  }
  ```
* Enforce strict Rule 5 `apd/v3` condition flag checking.

### 4.4 `BalanceSheet()` Handler Updates
* Parse `as_of_date` / `to_date`.
* Wrap Balance Sheet items query and Net Profit query inside a **single `store.WithTenantTx`** closure.
* **Deterministic Asset / Liability Classification**:
  Replace substring matching (`strings.Contains(pgLower, "bank")`) with deterministic set matching:
  ```go
  isAsset := pg == "Current Assets" || pg == "Fixed Assets" || pg == "Investments" ||
      pg == "Bank Accounts" || pg == "Cash-in-hand" || pg == "Stock-in-hand" ||
      pg == "Loans & Advances (Asset)" || pg == "Sundry Debtors" || pg == "Deposits (Asset)" ||
      pg == "Misc. Expenses (ASSET)" || pg == "Branch / Divisions"

  isLiability := pg == "Capital Account" || pg == "Current Liabilities" ||
      pg == "Loans (Liability)" || pg == "Sundry Creditors" || pg == "Duties & Taxes" ||
      pg == "Provisions" || pg == "Secured Loans" || pg == "Unsecured Loans" ||
      pg == "Bank OD A/c" || pg == "Bank OCC A/c" || pg == "Reserves & Surplus"
  ```
* **Net Profit Integration**:
  Flow positive Net Profit to Liabilities (`Profit & Loss A/c (Current Period)`) and negative Net Profit (Loss) to Assets.
* **Working Capital Calculation**:
  Track `currentAssetsDec` and `currentLiabilitiesDec` explicitly and compute Working Capital as:
  $$\text{Working Capital} = \text{Current Assets} - \text{Current Liabilities}$$
  ```go
  var workingCapitalDec apd.Decimal
  _, _ = apdCtx.Sub(&workingCapitalDec, &currentAssetsDec, &currentLiabilitiesDec)
  ```
* Enforce strict Rule 5 `apd/v3` error handling on all decimal parses.

---

## 5. Phase 4: Frontend Presentation Layer Integration

*Note: Svelte frontend components perform NO financial calculations or business logic. They purely pass query parameters (`company_id`, `from_date`, `to_date`) to the Go API and render pre-formatted strings.*

### 5.1 API Wrapper (`web/server/src/lib/api.ts`)
Update report API functions to accept optional `fromDate` and `toDate`:
```ts
trialBalance: (companyId?: string, hideZero?: boolean, fromDate?: string, toDate?: string) =>
    request<TrialBalanceResponse>(
        `/v1/reports/trial-balance?company_id=${companyId || ''}${hideZero ? '&hide_zero=true' : ''}${fromDate ? `&from_date=${fromDate}` : ''}${toDate ? `&to_date=${toDate}` : ''}`
    ),
pnl: (companyId?: string, fromDate?: string, toDate?: string) =>
    request<PnLReport>(`/v1/reports/pnl?company_id=${companyId || ''}${fromDate ? `&from_date=${fromDate}` : ''}${toDate ? `&to_date=${toDate}` : ''}`),
balanceSheet: (companyId?: string, toDate?: string) =>
    request<BalanceSheetReport>(`/v1/reports/balance-sheet?company_id=${companyId || ''}${toDate ? `&to_date=${toDate}` : ''}`),
```

### 5.2 TypeScript Data Contracts (`web/server/src/lib/types.ts`)
Clean up loose types to strictly require `string` for monetary fields, enforcing that all formatted values originate from the Go backend:
```ts
export interface PnLSectionItem {
    name: string;
    parent_group?: string;
    amount: string;
}

export interface PnLSection {
    section_name: string;
    total: string;
    items: PnLSectionItem[];
}

export interface PnLReport {
    sales_revenue: PnLSection;
    cost_of_goods_sold: PnLSection;
    gross_profit: string;
    indirect_expenses: PnLSection;
    net_profit: string;
}

export interface BalanceSheetReport {
    assets: { name: string; amount: string }[];
    total_assets: string;
    liabilities: { name: string; amount: string }[];
    total_liabilities: string;
    working_capital: string;
    is_balanced?: boolean;
    imbalance_amount?: string;
}
```

### 5.3 Svelte Route Components
In `trial_balance/+page.svelte`, `pnl/+page.svelte`, and `balance_sheet/+page.svelte`:
* Bind reactive `$effect` blocks to `appState.fromDate` and `appState.toDate`.
* Pass `appState.fromDate` and `appState.toDate` to `api.reports.*` calls when `PeriodPicker` changes dates.
* Render pre-formatted string amounts directly from API response DTOs.

---

## 6. Phase 5: Verification & Diagnostic Checklist

Execute the following checks against live database records (`Dunder Office Supplies and Services`):

1. **Trial Balance Zero Difference Check**:
   ```sql
   SELECT SUM(closing_balance::numeric) AS trial_balance_net_diff
   FROM reports.trial_balance WHERE company_id = '6f3527cf-62e2-4daa-aeef-cd1f68a0e12c';
   -- MUST return exactly 0.00
   ```

2. **P&L COGS & Sales Revenue Verification**:
   ```sql
   SELECT primary_group, SUM(net_amount::numeric) AS total
   FROM reports.pnl WHERE company_id = '6f3527cf-62e2-4daa-aeef-cd1f68a0e12c'
   GROUP BY primary_group ORDER BY primary_group;
   -- Confirm Closing Stock reduces Direct Expenses / COGS and does NOT appear in Sales Accounts.
   ```

3. **Balance Sheet Equivalence & Working Capital Check**:
   Query `GET /api/v1/reports/balance-sheet?company_id=6f3527cf-62e2-4daa-aeef-cd1f68a0e12c` and assert:
   * `is_balanced` is `true`.
   * `imbalance_amount` is `"0.00"`.
   * `working_capital` matches $\text{Current Assets} - \text{Current Liabilities}$.

4. **Date Range Filtering Test**:
   Query P&L for a narrow date range (e.g. `from_date=2024-04-01&to_date=2024-06-30`) and verify returned totals match expected Q1 voucher totals rather than lifetime numbers.

5. **Race Detector & Unit Test Pass**:
   Run `go test -race ./...` to verify zero data races and full handler compliance.
