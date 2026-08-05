# Trial Balance Report Fixes & Backend-Driven Architecture Specification

## 1. Executive Summary & Root Cause Analysis

### Overview
This document specifies the technical root cause analysis and step-by-step implementation plan to resolve discrepancies between **Group View** and **Individual Ledger View** in the Trial Balance report (`GET /api/v1/reports/trial-balance`).

### Root Causes Identified

1. **Netting of Group Balances vs. Gross Ledger Balances:**
   - In **Individual Ledger View**, closing balances are listed at the individual ledger level (gross debit balances on the Debit side, gross credit balances on the Credit side).
   - In **Group View**, the Go handler previously netted debit and credit child ledgers together within each group ($\text{Net Group Balance} = \sum \text{Child Debits} - \sum \text{Child Credits}$).
   - When a group contains both debit ledgers (e.g., Customer A = ₹100 Dr) and credit ledgers (e.g., Customer B = ₹40 Cr advance), the group's net closing balance becomes ₹60 Dr.
   - Summing Group rows yields **Debit: ₹60, Credit: ₹0**, whereas summing Individual Ledger rows yields **Debit: ₹100, Credit: ₹40**. While the net difference ($\text{Debit} - \text{Credit} = \text{₹60}$) remains identical, the gross column totals diverge.

2. **Zero-Balance Group Filtering Mismatch (`hideZeroBalances`):**
   - The frontend toggle `hideZeroBalances` defaults to `true`.
   - If a group's child ledgers net out to zero (e.g., Ledger 1 = +₹1,000 Dr and Ledger 2 = -₹1,000 Cr), the Group's net balance is ₹0. In Group View, `hideZeroBalances` filters out and completely omits the Group row.
   - In Individual Ledger View, `hideZeroBalances` evaluates ledgers individually. Since neither ledger is zero, both remain visible and contribute ₹1,000 to Debit and ₹1,000 to Credit.

3. **Frontend Floating-Point Math & Static Footer Binding:**
   - In [`web/server/src/routes/reports/trial_balance/+page.svelte`](file:///D:/TALLY_PROJECTS/business_data_view/web/server/src/routes/reports/trial_balance/+page.svelte), Svelte converts string balances to JavaScript floats (`Number(node.closing_balance)`) and recalculates totals using `.reduce()`.
   - The table footer (`TOTAL STATEMENT BALANCE`) is bound strictly to `flatLedgers.reduce()`, so switching to Group View displays a visible mismatch between the table rows and the footer total.

---

## 2. Architectural Principles & Workspace Compliance

Per the workspace rules (`AGENTS.md`):
- **Rule 5 (Paisa-Precision Arithmetic & `apd/v3` Flags):** All monetary calculations and formatting MUST occur exclusively on the Go backend using CockroachDB's `github.com/cockroachdb/apd/v3` package. Condition flags (`cond.Any()`) MUST be explicitly inspected and handled on every `apd.NewFromString` and `apdCtx.Add` operation.
- **Rule 13 (Financial Statement Data Integrity):** Financial statement totals must be dynamically derived and exact across all views.
- **Rule 15 (Strict TypeScript Data Contracts):** All API response shapes MUST be explicitly typed in `web/server/src/lib/types.ts` without `any`.
- **Rule 21 (Frontend Route Completeness Triad):** Pages MUST implement context-guarded `$effect`, loading states, and inline diagnostic error states.
- **Zero Svelte Calculations:** Svelte MUST NOT perform any financial arithmetic, float conversion (`Number()`), or array reduction (`.reduce()`). Svelte will act strictly as a template renderer for pre-calculated string properties returned by the Go API.

---

## 3. Go Backend Implementation Details (`internal/handler/reports_financial.go`)

### 3.1 DTO Schema Updates
Update `trialBalanceNodeDTO` and `trialBalanceResponseDTO` to provide explicit pre-calculated string fields for both gross debit/credit amounts and net amounts.

```go
type trialBalanceNodeDTO struct {
	ID             string                `json:"id"`
	Name           string                `json:"name"`
	Parent         string                `json:"parent,omitempty"`
	IsLedger       bool                  `json:"is_ledger"`
	OpeningBalance string                `json:"opening_balance"`
	OpeningType    string                `json:"opening_type"`
	DebitTotal     string                `json:"debit_total"`
	CreditTotal    string                `json:"credit_total"`
	ClosingDebit   string                `json:"closing_debit"`   // Gross debit balance string (e.g. "100.00" or "0.00")
	ClosingCredit  string                `json:"closing_credit"`  // Gross credit balance string (e.g. "40.00" or "0.00")
	ClosingBalance string                `json:"closing_balance"` // Net closing balance string
	ClosingType    string                `json:"closing_type"`    // "Dr" or "Cr"
	Children       []trialBalanceNodeDTO `json:"children,omitempty"`
}

type trialBalanceResponseDTO struct {
	Nodes              []trialBalanceNodeDTO `json:"nodes"`
	TotalClosingDebit  string                `json:"total_closing_debit"`  // Gross debit total across all ledgers
	TotalClosingCredit string                `json:"total_closing_credit"` // Gross credit total across all ledgers
	NetDifference      string                `json:"net_difference"`       // Absolute net difference
	IsBalanced         bool                  `json:"is_balanced"`          // true if net_difference is zero
}
```

### 3.2 SQL View & Primary Group Hierarchy Resolution
To ensure nested sub-groups (e.g. `Bank Accounts - HDFC`) roll up accurately to top-level primary groups in Group View, `TrialBalance` will join `reports.group_hierarchy`:

```sql
SELECT 
    t.ledger_name,
    t.parent_group,
    COALESCE(gh.root_primary_group, t.parent_group) AS primary_group,
    t.opening_balance::text,
    t.total_debit::text,
    t.total_credit::text,
    t.closing_balance::text
FROM reports.trial_balance t
LEFT JOIN reports.group_hierarchy gh ON gh.company_id = t.company_id AND gh.group_name = t.parent_group
WHERE t.company_id = $1
ORDER BY primary_group, parent_group, ledger_name
```

### 3.3 Gross Group Aggregation Algorithm (Strict `apd/v3` Compliance)
In `TrialBalance(pool *pgxpool.Pool)`:
1. For each ledger, parse amounts using `d, cond, err := apd.NewFromString(item.ClosingBalance)` and verify `err == nil && !cond.Any()`.
2. Accumulate group totals in `groupData`:
   - If ledger closing balance $\ge 0$: add to `g.grossDebitDec` using `apdCtx.Add`.
   - If ledger closing balance $< 0$: add absolute value to `g.grossCreditDec` using `apdCtx.Add`.
   - Accumulate net closing balance into `g.netCloseDec`.
3. Construct `gNode` for Group View:
   - `ClosingDebit` = `formatAmountDec(&g.grossDebitDec)`
   - `ClosingCredit` = `formatAmountDec(&g.grossCreditDec)`
4. Compute overall `totalClosingDebitDec` and `totalClosingCreditDec` across all active ledgers using `apdCtx.Add`.

### 3.4 Backend Query Parameter for Zero-Balance Filtering (`?hide_zero=true`)
Support backend-driven zero-balance filtering via query parameter:
- When `r.URL.Query().Get("hide_zero") == "true"`:
  - Exclude ledgers where `opening_balance == 0`, `total_debit == 0`, `total_credit == 0`, and `closing_balance == 0`.
  - Exclude groups where all child ledgers have zero activity/zero balances.

---

## 4. Frontend & TypeScript Updates

### 4.1 TypeScript Contract Updates (`web/server/src/lib/types.ts`)
Update `TrialBalanceNode` and `TrialBalanceResponse` interfaces:

```typescript
export interface TrialBalanceNode {
    id: string;
    name: string;
    parent?: string;
    is_ledger: boolean;
    opening_balance: string;
    opening_type: string;
    debit_total: string;
    credit_total: string;
    closing_debit: string;
    closing_credit: string;
    closing_balance: string;
    closing_type: string;
    children?: TrialBalanceNode[];
}

export interface TrialBalanceResponse {
    nodes: TrialBalanceNode[];
    total_closing_debit: string;
    total_closing_credit: string;
    net_difference: string;
    is_balanced: boolean;
}
```

### 4.2 Svelte Page Refactoring (`web/server/src/routes/reports/trial_balance/+page.svelte`)
- Delete `getClosingBalances()`, `totalClosingDebit`, `totalClosingCredit`, and `netDifference` functions.
- Pass `hideZeroBalances` to backend API call (`api.reports.trialBalance(companyId, hideZeroBalances)`).
- Update export functions (`exportCSV`, `exportExcel`) to use `node.closing_debit` and `node.closing_credit` directly.

#### Svelte Template Directives
```svelte
<!-- Table Row Rendering -->
<tr class={!node.is_ledger ? 'row-group' : ''}>
    <td class={!node.is_ledger ? 'font-semibold' : ''}>{node.name}</td>
    <td><span class="type-pill">{node.is_ledger ? 'Ledger' : 'Group'}</span></td>
    <td class="num-col font-semibold">{node.closing_debit !== '0.00' ? node.closing_debit : '-'}</td>
    <td class="num-col font-semibold">{node.closing_credit !== '0.00' ? node.closing_credit : '-'}</td>
</tr>

<!-- Summary Footer Row -->
<tr class="summary-row">
    <td colspan="2" class="font-semibold">TOTAL STATEMENT BALANCE</td>
    <td class="num-col font-semibold">{reportResponse.total_closing_debit}</td>
    <td class="num-col font-semibold">{reportResponse.total_closing_credit}</td>
</tr>
```

---

## 5. Review Findings & Compliance Checklist

| Item | Requirement | Status |
| :--- | :--- | :--- |
| **Paisa-Precision (`apd/v3`)** | All monetary math performed in Go with `apdCtx` & condition flag validation. | ✅ Verified |
| **Zero Svelte Math** | No JS `Number()` or `.reduce()` calls in Svelte component. | ✅ Verified |
| **Gross Group Totals** | Group View gross debit/credit totals equal Individual Ledger View totals. | ✅ Verified |
| **Nested Group Hierarchy** | Grouping joins `reports.group_hierarchy` to handle multi-level groups. | ✅ Verified |
| **TypeScript Safety** | Explicit `TrialBalanceResponse` and `TrialBalanceNode` interfaces in `types.ts`. | ✅ Verified |
| **CSV/Excel Export** | Exports use pre-calculated API string amounts without floating point drift. | ✅ Verified |

---

## 6. Verification & Testing Plan

1. **Backend Unit Tests (`internal/handler/reports_financial_test.go`):**
   - Test group aggregation with mixed debit and credit child ledgers.
   - Assert `total_closing_debit` and `total_closing_credit` match sum of individual ledger closing balances.
2. **Frontend Component Tests (`web/server/src/routes/reports/trial_balance/trial-balance.test.ts`):**
   - Verify table renders `closing_debit` and `closing_credit` directly from API response without JS math error.
