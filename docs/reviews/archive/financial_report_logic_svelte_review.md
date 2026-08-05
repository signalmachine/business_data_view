# Financial Report Logic Audit: Svelte Frontend vs Go Backend vs SQL Views

**Document Location:** `docs/reviews/financial_report_logic_svelte_review.md`  
**Date:** August 4, 2026  
**Status:** Audit Complete (Investigation & Findings Report)  

---

## Executive Summary

An audit was conducted across the Tally-to-PostgreSQL mirror application (`business_data_view`) to determine whether financial report computation logic (Trial Balance, Profit & Loss, Balance Sheet, and Registers) is duplicated in the Svelte frontend (`web/server`), and whether the application strictly adheres to the principle that financial reports are computed entirely by database views in the PostgreSQL `reports.*` schema.

### Key Audit Findings:
1. **Frontend Duplication:**
   - **Trial Balance:** The Svelte frontend ignores pre-aggregated backend grand totals (`total_debit` / `total_credit`) and independently flattens and re-sums closing debit and credit balances in JavaScript using `$derived` and `.reduce()`.
   - **Profit & Loss (P&L):** The frontend renders main section totals from backend JSON, but when in **Group View**, it independently re-groups and re-aggregates ledger-level items by `parent_group` using `$derived` and a client-side `Map`.
   - **Balance Sheet & Registers:** The frontend acts as a **pure display** layer for Balance Sheet, Daybook, Sales Register, Purchase Register, and Cash/Bank Books.

2. **Backend vs. SQL View Division of Responsibility:**
   - Contrary to the initial assumption that PostgreSQL `reports.*` views compute the complete reports, the SQL views only aggregate data at the ledger level.
   - The Go backend handler ([`internal/handler/reports_financial.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/handler/reports_financial.go)) performs in-memory group hierarchy nesting, P&L section categorization, Asset vs. Liability side classification, and high-precision `apd.Decimal` summary arithmetic.

3. **Origin of Rule 13 in `AGENTS.md`:**
   - Rule 13 was introduced during the real data migration phase (commit [`34397d2`](file:///D:/TALLY_PROJECTS/business_data_view/docs/archive/real_data_migration.md)) to eliminate static, hardcoded mockup values (specifically static HTML totals of `₹ 8,450,000.00` and fake "Acme Enterprise" rows) that existed in early Svelte frontend components.

---

## 1. Report Route File Inventory

The Svelte page components under [`web/server/src/routes/reports/`](file:///D:/TALLY_PROJECTS/business_data_view/web/server/src/routes/reports) were inventoried:

| Report Name | Svelte Page Component Path |
| :--- | :--- |
| **Trial Balance** | [`web/server/src/routes/reports/trial_balance/+page.svelte`](file:///D:/TALLY_PROJECTS/business_data_view/web/server/src/routes/reports/trial_balance/+page.svelte) |
| **Profit & Loss (P&L)** | [`web/server/src/routes/reports/pnl/+page.svelte`](file:///D:/TALLY_PROJECTS/business_data_view/web/server/src/routes/reports/pnl/+page.svelte) |
| **Balance Sheet** | [`web/server/src/routes/reports/balance_sheet/+page.svelte`](file:///D:/TALLY_PROJECTS/business_data_view/web/server/src/routes/reports/balance_sheet/+page.svelte) |
| **Daybook** | [`web/server/src/routes/reports/day_book/+page.svelte`](file:///D:/TALLY_PROJECTS/business_data_view/web/server/src/routes/reports/day_book/+page.svelte) |
| **Sales Register** | [`web/server/src/routes/reports/sales_register/+page.svelte`](file:///D:/TALLY_PROJECTS/business_data_view/web/server/src/routes/reports/sales_register/+page.svelte) |
| **Purchase Register** | [`web/server/src/routes/reports/purchase_register/+page.svelte`](file:///D:/TALLY_PROJECTS/business_data_view/web/server/src/routes/reports/purchase_register/+page.svelte) |
| **Cash & Bank Books** | [`web/server/src/routes/reports/cash_bank_books/+page.svelte`](file:///D:/TALLY_PROJECTS/business_data_view/web/server/src/routes/reports/cash_bank_books/+page.svelte) |

---

## 2. Detailed Page-by-Page Audit Findings

### 2.1 Trial Balance Statement Component

**File:** [`web/server/src/routes/reports/trial_balance/+page.svelte`](file:///D:/TALLY_PROJECTS/business_data_view/web/server/src/routes/reports/trial_balance/+page.svelte)

#### a) API Data Shape & Interface
- **Fetch Call** ([`web/server/src/lib/api.ts#L98-L101`](file:///D:/TALLY_PROJECTS/business_data_view/web/server/src/lib/api.ts#L98-L101)):
  ```ts
  trialBalance: (companyId?: string) => 
      request<{ nodes: TrialBalanceNode[]; total_debit?: number | string; total_credit?: number | string }>(
          `/v1/reports/trial-balance${companyId ? `?company_id=${companyId}` : ''}`
      ),
  ```
- **Type Definition** ([`web/server/src/lib/types.ts#L11-L25`](file:///D:/TALLY_PROJECTS/business_data_view/web/server/src/lib/types.ts#L11-L25)):
  ```ts
  export interface TrialBalanceNode {
      id: string;
      name: string;
      parent?: string;
      is_ledger: boolean;
      opening_balance: number | string;
      opening_type: 'Dr' | 'Cr';
      debit_total: number | string;
      credit_total: number | string;
      closing_debit?: number | string;
      closing_credit?: number | string;
      closing_balance: number | string;
      closing_type: 'Dr' | 'Cr';
      children?: TrialBalanceNode[];
  }
  ```
- **Data Shape Analysis:** The backend returns a list of nested node objects (`nodes: TrialBalanceNode[]`) as well as optional pre-aggregated grand totals (`total_debit`, `total_credit`). However, the component only assigns `rawNodes = res.nodes` (line 47) and **discards** `res.total_debit` and `res.total_credit`.

#### b) Client-Side `$derived` Computation Logic
The component defines 5 reactive `$derived` bindings:

1. **`flatLedgers`** ([`trial_balance/+page.svelte#L64-L78`](file:///D:/TALLY_PROJECTS/business_data_view/web/server/src/routes/reports/trial_balance/+page.svelte#L64-L78)):
   ```ts
   let flatLedgers = $derived.by(() => {
       const list: TrialBalanceNode[] = [];
       function extract(nodes: TrialBalanceNode[]) {
           for (const n of nodes) {
               if (n.is_ledger) {
                   list.push(n);
               }
               if (n.children && n.children.length > 0) {
                   extract(n.children);
               }
           }
       }
       extract(rawNodes);
       return list;
   });
   ```
   *Description:* Flattens the hierarchical group tree recursively to extract all leaf ledger nodes.

2. **`displayNodes`** ([`trial_balance/+page.svelte#L80-L90`](file:///D:/TALLY_PROJECTS/business_data_view/web/server/src/routes/reports/trial_balance/+page.svelte#L80-L90)):
   ```ts
   let displayNodes = $derived.by(() => {
       let base = viewMode === 'ledger' ? flatLedgers : rawNodes;

       if (hideZeroBalances) {
           base = base.filter(node => {
               const { dr, cr } = getClosingBalances(node);
               return dr > 0.001 || cr > 0.001;
           });
       }
       return base;
   });
   ```
   *Description:* Toggles between group hierarchy view and flat ledger view, and filters zero balances.

3. **`totalClosingDebit`** ([`trial_balance/+page.svelte#L92-L97`](file:///D:/TALLY_PROJECTS/business_data_view/web/server/src/routes/reports/trial_balance/+page.svelte#L92-L97)):
   ```ts
   let totalClosingDebit = $derived.by(() => {
       return flatLedgers.reduce((sum, node) => {
           const { dr } = getClosingBalances(node);
           return sum + dr;
       }, 0);
   });
   ```
   *Description:* Re-sums closing debit balances across all flat ledgers using client-side JavaScript `.reduce()`.

4. **`totalClosingCredit`** ([`trial_balance/+page.svelte#L99-L104`](file:///D:/TALLY_PROJECTS/business_data_view/web/server/src/routes/reports/trial_balance/+page.svelte#L99-L104)):
   ```ts
   let totalClosingCredit = $derived.by(() => {
       return flatLedgers.reduce((sum, node) => {
           const { cr } = getClosingBalances(node);
           return sum + cr;
       }, 0);
   });
   ```
   *Description:* Re-sums closing credit balances across all flat ledgers using client-side JavaScript `.reduce()`.

5. **`netDifference`** ([`trial_balance/+page.svelte#L106`](file:///D:/TALLY_PROJECTS/business_data_view/web/server/src/routes/reports/trial_balance/+page.svelte#L106)):
   ```ts
   let netDifference = $derived(totalClosingDebit - totalClosingCredit);
   ```
   *Description:* Computes net difference for the balance badge indicator (`✓ Net Balanced` vs `⚠ Imbalance`).

6. **Helper Arithmetic Function `getClosingBalances(node)`** ([`trial_balance/+page.svelte#L17-L35`](file:///D:/TALLY_PROJECTS/business_data_view/web/server/src/routes/reports/trial_balance/+page.svelte#L17-L35)):
   ```ts
   function getClosingBalances(node: TrialBalanceNode) {
       const closingNum = Math.abs(Number(node.closing_balance || 0));
       if (closingNum === 0) return { dr: 0, cr: 0, isDr: false, isCr: false };

       let isCr = node.closing_type === 'Cr';
       if (!node.closing_type) {
           const crVal = Number(node.closing_credit || 0);
           const drVal = Number(node.closing_debit || 0);
           if (crVal > 0 && drVal === 0) isCr = true;
       }

       if (isCr) return { dr: 0, cr: closingNum, isDr: false, isCr: true };
       else return { dr: closingNum, cr: 0, isDr: true, isCr: false };
   }
   ```
   *Description:* Re-interprets signed numeric values and string `closing_type` fields into discrete `{ dr, cr }` numbers.

#### c) Row Inclusion Logic
- Filter `hideZeroBalances` excludes rows where `dr <= 0.001 && cr <= 0.001`.
- `totalClosingDebit` and `totalClosingCredit` perform full client-side array reductions over all leaf ledgers.

---

### 2.2 Profit & Loss (P&L) Statement Component

**File:** [`web/server/src/routes/reports/pnl/+page.svelte`](file:///D:/TALLY_PROJECTS/business_data_view/web/server/src/routes/reports/pnl/+page.svelte)

#### a) API Data Shape & Interface
- **Fetch Call** ([`web/server/src/lib/api.ts#L102-L103`](file:///D:/TALLY_PROJECTS/business_data_view/web/server/src/lib/api.ts#L102-L103)):
  ```ts
  pnl: (companyId?: string) => 
      request<PnLReport>(`/v1/reports/pnl${companyId ? `?company_id=${companyId}` : ''}`),
  ```
- **Type Definition** ([`web/server/src/lib/types.ts#L39-L45`](file:///D:/TALLY_PROJECTS/business_data_view/web/server/src/lib/types.ts#L39-L45)):
  ```ts
  export interface PnLReport {
      sales_revenue: PnLSection;
      cost_of_goods_sold: PnLSection;
      gross_profit: number | string;
      indirect_expenses: PnLSection;
      net_profit: number | string;
  }
  ```
- **Data Shape Analysis:** Returns pre-calculated high-level totals (`sales_revenue.total`, `cost_of_goods_sold.total`, `indirect_expenses.total`, `gross_profit`, `net_profit`) along with detailed arrays of section items (`items: PnLSectionItem[]`).

#### b) Client-Side `$derived` Computation Logic
The component defines 3 `$derived` bindings calling `processSectionItems()` ([`pnl/+page.svelte#L63-L65`](file:///D:/TALLY_PROJECTS/business_data_view/web/server/src/routes/reports/pnl/+page.svelte#L63-L65)):
```ts
let salesRevenueItems = $derived(processSectionItems(pnlData?.sales_revenue, viewMode));
let cogsItems = $derived(processSectionItems(pnlData?.cost_of_goods_sold, viewMode));
let indirectExpenseItems = $derived(processSectionItems(pnlData?.indirect_expenses, viewMode));
```
**`processSectionItems()`** ([`pnl/+page.svelte#L23-L61`](file:///D:/TALLY_PROJECTS/business_data_view/web/server/src/routes/reports/pnl/+page.svelte#L23-L61)):
```ts
function processSectionItems(section: PnLSection | undefined, mode: 'group' | 'ledger'): DisplayItem[] {
    if (!section || !section.items || section.items.length === 0) return [];

    let result: DisplayItem[] = [];

    if (mode === 'ledger') {
        result = section.items.map(item => ({
            name: item.name, parentGroup: item.parent_group, amount: item.amount, isGroup: false
        }));
    } else {
        const groupMap = new Map<string, number>();
        const groupOrder: string[] = [];

        for (const item of section.items) {
            const groupName = item.parent_group?.trim() || 'General';
            const amt = Number(item.amount || 0);
            if (!groupMap.has(groupName)) {
                groupMap.set(groupName, 0);
                groupOrder.push(groupName);
            }
            groupMap.set(groupName, (groupMap.get(groupName) || 0) + amt);
        }

        result = groupOrder.map(groupName => ({
            name: groupName, amount: groupMap.get(groupName) || 0, isGroup: true
        }));
    }

    if (hideZeroBalances) {
        result = result.filter(item => Math.abs(Number(item.amount || 0)) > 0.001);
    }
    return result;
}
```
*Description:*
- In **Group View** (`mode === 'group'`), the frontend takes individual ledger items inside each section and **re-groups / re-aggregates** them by `parent_group` using a JavaScript `Map`, accumulating amounts on the client.
- Primary section footers (`pnlData.sales_revenue.total`, `gross_profit`, `net_profit`) render backend API fields directly.

---

### 2.3 Balance Sheet Statement Component

**File:** [`web/server/src/routes/reports/balance_sheet/+page.svelte`](file:///D:/TALLY_PROJECTS/business_data_view/web/server/src/routes/reports/balance_sheet/+page.svelte)

#### a) API Data Shape & Interface
- **Fetch Call** ([`web/server/src/lib/api.ts#L104-L105`](file:///D:/TALLY_PROJECTS/business_data_view/web/server/src/lib/api.ts#L104-L105)):
  ```ts
  balanceSheet: (companyId?: string) => 
      request<BalanceSheetReport>(`/v1/reports/balance-sheet${companyId ? `?company_id=${companyId}` : ''}`),
  ```
- **Type Definition** ([`web/server/src/lib/types.ts#L47-L55`](file:///D:/TALLY_PROJECTS/business_data_view/web/server/src/lib/types.ts#L47-L55)):
  ```ts
  export interface BalanceSheetReport {
      assets: { name: string; amount: number | string }[];
      total_assets: number | string;
      liabilities: { name: string; amount: number | string }[];
      total_liabilities: number | string;
      working_capital: number | string;
      is_balanced?: boolean;
      imbalance_amount?: number | string;
  }
  ```
- **Data Shape Analysis:** Returns pre-aggregated item arrays (`assets`, `liabilities`) and section totals (`total_assets`, `total_liabilities`, `working_capital`, `imbalance_amount`).

#### b) Client-Side Computation Analysis
- **No `$derived` blocks are defined.**
- A helper `filterItems()` ([`balance_sheet/+page.svelte#L46-L50`](file:///D:/TALLY_PROJECTS/business_data_view/web/server/src/routes/reports/balance_sheet/+page.svelte#L46-L50)) toggles zero-balance row visibility:
  ```ts
  function filterItems(items: { name: string; amount: number | string }[] | undefined) {
      if (!items) return [];
      if (!hideZeroBalances) return items;
      return items.filter(item => Math.abs(Number(item.amount || 0)) > 0.001);
  }
  ```
- Grand summary totals (`TOTAL LIABILITIES`, `TOTAL ASSETS`) are rendered **directly from API fields** (`bsData?.total_liabilities`, `bsData?.total_assets`) at lines 210 and 236.

---

### 2.4 Registers (Daybook, Sales Register, Purchase Register, Cash & Bank Books)

- **Daybook** ([`day_book/+page.svelte`](file:///D:/TALLY_PROJECTS/business_data_view/web/server/src/routes/reports/day_book/+page.svelte))
- **Sales Register** ([`sales_register/+page.svelte`](file:///D:/TALLY_PROJECTS/business_data_view/web/server/src/routes/reports/sales_register/+page.svelte))
- **Purchase Register** ([`purchase_register/+page.svelte`](file:///D:/TALLY_PROJECTS/business_data_view/web/server/src/routes/reports/purchase_register/+page.svelte))
- **Cash & Bank Books** ([`cash_bank_books/+page.svelte`](file:///D:/TALLY_PROJECTS/business_data_view/web/server/src/routes/reports/cash_bank_books/+page.svelte))

**Audit Finding:** All four register components return arrays of raw transaction entries (`DayBookEntry[]`, `CashBankBookEntry[]`). They function as **pure display grids** with no `$derived` summation, classification, or custom aggregation logic.

---

## 3. Cross-Reference against Backend Go Handlers and SQL Views

### 3.1 Division of Responsibilities: Go Handlers vs. `reports.*` Views

A critical architectural finding of this audit is that **the PostgreSQL views in `reports.*` do not compute complete financial statements on their own**.

1. **PostgreSQL Views** ([`migrations/0002_reporting_views.up.sql`](file:///D:/TALLY_PROJECTS/business_data_view/migrations/0002_reporting_views.up.sql)):
   - `reports.trial_balance`: Aggregates voucher lines per ledger (`SUM(debit)`, `SUM(credit)`).
   - `reports.pnl`: Computes `net_amount` per ledger filtered to revenue/expense primary groups.
   - `reports.balance_sheet`: Computes `closing_balance` per ledger filtered to balance sheet primary groups.

2. **Go Backend Handlers** ([`internal/handler/reports_financial.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/handler/reports_financial.go)):
   The Go backend handlers execute SQL queries against `reports.*` views and perform substantial processing in Go:

   - **Trial Balance Handler** ([`reports_financial.go#L108-L236`](file:///D:/TALLY_PROJECTS/business_data_view/internal/handler/reports_financial.go#L108-L236)):
     Groups ledgers into parent group DTO nodes (`groupMap := make(map[string]*groupData)`), calculates group-level opening/debit/credit/closing totals using `apd.Decimal`, classifies balances into `"Dr"` / `"Cr"`, and sums grand totals (`totalDebitDec`, `totalCreditDec`).

   - **PnL Handler** ([`reports_financial.go#L353-L388`](file:///D:/TALLY_PROJECTS/business_data_view/internal/handler/reports_financial.go#L353-L388)):
     Classifies primary groups into 3 P&L sections (`sales_revenue`, `cost_of_goods_sold`, `indirect_expenses`) using `switch` string comparisons, calculates section totals using `apd`, and computes Gross Profit and Net Profit:
     ```go
     _, _ = apdCtx.Sub(&grossProfitDec, &salesTotalDec, &cogsTotalDec)
     _, _ = apdCtx.Sub(&netProfitDec, &grossProfitDec, &indirectTotalDec)
     ```

   - **Balance Sheet Handler** ([`reports_financial.go#L493-L517`](file:///D:/TALLY_PROJECTS/business_data_view/internal/handler/reports_financial.go#L493-L517)):
     Classifies ledgers into `Assets` vs `Liabilities` via hardcoded string matches and sign heuristics, calculates section totals, and computes working capital and balance check:
     ```go
     _, _ = apdCtx.Sub(&workingCapitalDec, &totalAssetsDec, &totalLiabilitiesDec)
     _, _ = apdCtx.Sub(&diffDec, &totalAssetsDec, &totalLiabilitiesDec)
     isBalanced := diffDec.IsZero()
     ```

---

## 4. Origin of Rule 13 in `AGENTS.md`

### Rule Text:
> *"Financial statement components MUST calculate and render statement summary totals dynamically from reactive `$derived` state bindings (`totalDebit`, `totalCredit`). Hardcoded static HTML totals (e.g., `₹ 8,450,000.00`) or fabricated mock table rows are strictly forbidden on production reporting pages."*

### Historical Traces Identified:
- [`docs/archive/real_data_migration_implementation_plan.md#L124`](file:///D:/TALLY_PROJECTS/business_data_view/docs/archive/real_data_migration_implementation_plan.md#L124):
  > **Problem — lines ~62–64:** Summary row totals are hardcoded (`₹ 8,450,000.00` for both Dr and Cr). These do not reflect the actual fetched `nodes`.
- [`docs/reviews/archive/web_frontend_review_1.md#L95`](file:///D:/TALLY_PROJECTS/business_data_view/docs/reviews/archive/web_frontend_review_1.md#L95):
  > Four pages displayed fabricated hardcoded Acme Enterprise rows and static `₹ 8,450,000.00` statement footers rather than rendering real backend data.
- [`docs/archive/real_data_migration.md#L37`](file:///D:/TALLY_PROJECTS/business_data_view/docs/archive/real_data_migration.md#L37):
  > `web/server/src/routes/reports/trial-balance/+page.svelte` | Hardcoded summary row totals (₹8,450,000.00)

### Audit Explanation:
Prior to real data binding (remediated in commit [`34397d2`](file:///D:/TALLY_PROJECTS/business_data_view/docs/archive/real_data_migration.md)), early UI template prototypes contained static HTML numbers (specifically `₹ 8,450,000.00`) in table footers. Rule 13 was added to `.agents/AGENTS.md` as an anti-regression constraint ensuring all rendered total figures originate from real data structures.

---

## 5. Audit Verdict Summary Table

| Report Component | Audit Verdict | Detailed Description |
| :--- | :--- | :--- |
| **Trial Balance** | **Partial duplication** | The Go backend computes `total_debit` and `total_credit`, but the frontend ignores these fields and re-computes closing debit and credit totals in JavaScript via `$derived` (`totalClosingDebit`, `totalClosingCredit`) using standard floating-point `.reduce()`. |
| **Profit & Loss** | **Partial duplication** | The backend computes high-level section totals (`sales_revenue.total`, `gross_profit`, `net_profit`) which the frontend renders directly. However, in **Group View**, the frontend `$derived` hook `processSectionItems` re-groups individual items by `parent_group` and sums them on the client. |
| **Balance Sheet** | **Pure display** | The frontend renders `total_assets` and `total_liabilities` directly from the backend API response without re-calculating totals on the client. |
| **Daybook & Registers** | **Pure display** | The frontend only formats and displays tabular rows returned directly by the API with no independent calculation logic. |
| **Go Backend Handlers** | **Multi-layer aggregation** | Go handlers perform in-memory tree building, P&L section bucket assignment, and Asset/Liability classification on top of SQL `reports.*` views. |

---

## 6. Recommendations (For Future Implementation)

1. **Trial Balance Summary Total Alignment:**
   - Modify [`trial_balance/+page.svelte`](file:///D:/TALLY_PROJECTS/business_data_view/web/server/src/routes/reports/trial_balance/+page.svelte) to render `res.total_debit` and `res.total_credit` directly from the backend response when in Group View, reserving client-side `.reduce()` only for filtered subsets.
2. **P&L Group View Aggregation Alignment:**
   - Consider enhancing `reports.pnl` SQL view or Go DTO to supply pre-grouped hierarchy structures directly, eliminating the need for client-side `Map` aggregation in `processSectionItems()`.
3. **Floating Point Safety:**
   - Replace JavaScript standard floating-point addition in `$derived` blocks with rounded arithmetic or string-based decimal formatting to avoid standard JS float representation precision issues (e.g. `0.1 + 0.2 = 0.30000000000000004`).
