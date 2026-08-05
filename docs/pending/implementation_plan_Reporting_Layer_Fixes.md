# Implementation Plan: Reporting Layer Fixes

**Document:** `docs/pending/implementation_plan_Reporting_Layer_Fixes.md`  
**Context:** Follow-up to `docs/pending/Reporting_Layer_Fixes.md` and subsequent review iterations. Fixes Trial Balance group hierarchy anchoring, Closing Stock sign conversion in P&L, sign-blind bucketing on Balance Sheet, Net Profit integration, and `apd/v3` decimal error propagation.

---

## Phase 1: Migration `0014_stock_valuation_and_pnl_fixes`

Create migration files `migrations/0014_stock_valuation_and_pnl_fixes.up.sql` and `migrations/0014_stock_valuation_and_pnl_fixes.down.sql` (preserving migration `0013` as committed history).

### 1.1 Up Migration (`migrations/0014_stock_valuation_and_pnl_fixes.up.sql`)

```sql
-- 0014_stock_valuation_and_pnl_fixes.up.sql

DROP VIEW IF EXISTS reports.balance_sheet;
DROP VIEW IF EXISTS reports.pnl;
DROP VIEW IF EXISTS reports.trial_balance;
DROP VIEW IF EXISTS reports.ledgers_all;
DROP VIEW IF EXISTS reports.stock_valuation_entries;

-- Pure passthrough view for ledgers (stock valuations live in stock_valuation_entries)
CREATE OR REPLACE VIEW reports.ledgers_all WITH (security_invoker = true) AS
SELECT company_id, ledger_guid, name AS ledger_name, parent_group, opening_balance, is_deleted, FALSE AS is_virtual
FROM tally.ledgers;

-- Single source of truth for stock valuation entries consumed across reporting views.
-- Raw amount uses canonical debit convention (positive = debit, negative = credit).
CREATE OR REPLACE VIEW reports.stock_valuation_entries WITH (security_invoker = true) AS
SELECT
    company_id,
    md5(company_id::text || ':opening-stock')::uuid AS ledger_guid,
    'Opening Stock' AS ledger_name,
    'Current Assets' AS parent_group,
    'Direct Expenses' AS primary_group,  -- Trading Account debit
    COALESCE(SUM(opening_value), 0)::numeric(28,10) AS amount
FROM tally.stock_items
WHERE NOT is_deleted
GROUP BY company_id
HAVING SUM(opening_value) <> 0

UNION ALL

SELECT
    company_id,
    md5(company_id::text || ':closing-stock-asset')::uuid,
    'Closing Stock',
    'Current Assets',
    'Current Assets',  -- Balance Sheet asset
    COALESCE(SUM(closing_value), 0)::numeric(28,10)
FROM tally.stock_items
WHERE NOT is_deleted
GROUP BY company_id
HAVING SUM(closing_value) <> 0

UNION ALL

SELECT
    company_id,
    md5(company_id::text || ':closing-stock-gain')::uuid,
    'Closing Stock',
    'Current Assets',
    'Sales Accounts',  -- Trading Account credit
    -1 * COALESCE(SUM(closing_value), 0)::numeric(28,10)  -- negative = credit in canonical convention
FROM tally.stock_items
WHERE NOT is_deleted
GROUP BY company_id
HAVING SUM(closing_value) <> 0;

-- Trial Balance View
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
FROM reports.stock_valuation_entries;

-- P&L View with explicit sign transformation for revenue items from stock_valuation_entries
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
    company_id, ledger_guid, ledger_name, parent_group, primary_group,
    CASE
        WHEN primary_group IN ('Sales Accounts', 'Direct Incomes', 'Indirect Incomes')
        THEN -amount   -- Canonical debit convention (negative=credit) -> P&L revenue convention (positive=income)
        ELSE amount
    END AS net_amount
FROM reports.stock_valuation_entries
WHERE primary_group IN ('Direct Expenses', 'Sales Accounts');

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

### 1.2 Down Migration (`migrations/0014_stock_valuation_and_pnl_fixes.down.sql`)

```sql
-- 0014_stock_valuation_and_pnl_fixes.down.sql

DROP VIEW IF EXISTS reports.balance_sheet;
DROP VIEW IF EXISTS reports.pnl;
DROP VIEW IF EXISTS reports.trial_balance;
DROP VIEW IF EXISTS reports.ledgers_all;
DROP VIEW IF EXISTS reports.stock_valuation_entries;

-- Revert to 0013 view definitions
CREATE OR REPLACE VIEW reports.ledgers_all WITH (security_invoker = true) AS
SELECT company_id, ledger_guid, name AS ledger_name, parent_group, opening_balance, is_deleted, FALSE AS is_virtual
FROM tally.ledgers;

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
    s.company_id, md5(s.company_id::text || ':opening-stock-pnl')::uuid, 'Opening Stock',
    'Current Assets', 'Direct Expenses',
    COALESCE(SUM(s.opening_value), 0)::numeric(28,10)
FROM tally.stock_items s
WHERE NOT s.is_deleted
GROUP BY s.company_id
HAVING SUM(s.opening_value) <> 0

UNION ALL

SELECT
    s.company_id, md5(s.company_id::text || ':closing-stock-pnl')::uuid, 'Closing Stock',
    'Current Assets', 'Sales Accounts',
    COALESCE(SUM(s.closing_value), 0)::numeric(28,10)
FROM tally.stock_items s
WHERE NOT s.is_deleted
GROUP BY s.company_id
HAVING SUM(s.closing_value) <> 0;

CREATE OR REPLACE VIEW reports.balance_sheet WITH (security_invoker = true) AS
SELECT
    l.company_id, l.ledger_guid, l.name AS ledger_name, l.parent_group,
    COALESCE(gh.root_primary_group, l.parent_group) AS primary_group,
    l.opening_balance + COALESCE(SUM(CASE WHEN v.voucher_guid IS NOT NULL AND vl.side = 'debit' THEN vl.amount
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

SELECT
    s.company_id, md5(s.company_id::text || ':closing-stock-bs')::uuid, 'Closing Stock',
    'Current Assets', 'Current Assets',
    COALESCE(SUM(s.closing_value), 0)::numeric(28,10),
    TRUE
FROM tally.stock_items s
WHERE NOT s.is_deleted
GROUP BY s.company_id
HAVING SUM(s.closing_value) <> 0;
```

---

## Phase 2: Connector Parser & Wire DTO Adjustments

1. **`internal/tallyxml/parser.go`**: Verify `StockItem` XML query includes `<FETCH>ClosingBalance</FETCH>` and `<FETCH>ClosingValue</FETCH>`.
2. **`cmd/tally_connector/main.go`**: Ensure `tallyStockItemXML` struct tags contain `xml:"CLOSINGBALANCE"` and `xml:"CLOSINGVALUE"`.
3. **`internal/tallywire/types.go`**: Ensure `StockItemEntry` DTO contains `closing_balance` and `closing_value` fields.
4. **`internal/store/ledger.go`**: Confirm `IngestStockItem` parses `OpeningValue` and `ClosingValue` cleanly via `apd.NewFromString` without invoking ledger sign-inversion.

---

## Phase 3: Go Reporting Handlers (`internal/handler/reports_financial.go`)

### 3.1 `PnL()` Handler
* **Exact String Switch:** Replace substring matching with exact `primary_group` matches.
* **Rule 5 Compliance:** Fail loudly with HTTP 500 if `apd.NewFromString` returns `err != nil` or `cond.Any()`.

```go
for _, item := range items {
    d, cond, err := apd.NewFromString(item.NetAmount)
    if err != nil || cond.Any() {
        log.Printf("[PnL Error] invalid decimal string %q (cond: %v) for ledger %q: %v", item.NetAmount, cond, item.LedgerName, err)
        http.Error(w, "Internal server error", http.StatusInternalServerError)
        return
    }
    amtDec := *d
    pg := strings.TrimSpace(item.PrimaryGroup)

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
}
```

### 3.2 `BalanceSheet()` Handler
* **Single Tenant Transaction:** Combine Balance Sheet query and Net Profit query into a single `store.WithTenantTx` closure.
* **Signed Bucketing:** Remove sign-blind `Abs()` calls.
* **Net Profit Integration:** Flow Net Profit into Liabilities (if positive) or Assets (if negative).
* **Rule 5 Compliance:** Enforce strict error checking on all decimal parses.

```go
var items []bsItem
var totalRevenueStr, totalCOGSStr, totalIndirectStr string

err = store.WithTenantTx(r.Context(), pool, companyID, func(tx pgx.Tx) error {
    rows, err := tx.Query(r.Context(), `
        SELECT ledger_name, parent_group, primary_group, closing_balance::text
        FROM reports.balance_sheet
        WHERE company_id = $1
        ORDER BY primary_group, ledger_name
    `, companyID)
    if err != nil {
        return err
    }
    defer rows.Close()

    for rows.Next() {
        var item bsItem
        if err := rows.Scan(&item.LedgerName, &item.ParentGroup, &item.PrimaryGroup, &item.ClosingBalance); err != nil {
            return err
        }
        items = append(items, item)
    }
    if err := rows.Err(); err != nil {
        return err
    }

    return tx.QueryRow(r.Context(), `
        SELECT
            COALESCE(SUM(CASE WHEN primary_group IN ('Sales Accounts','Direct Incomes','Indirect Incomes') THEN net_amount ELSE 0 END), 0)::text,
            COALESCE(SUM(CASE WHEN primary_group IN ('Purchase Accounts','Direct Expenses') THEN net_amount ELSE 0 END), 0)::text,
            COALESCE(SUM(CASE WHEN primary_group = 'Indirect Expenses' THEN net_amount ELSE 0 END), 0)::text
        FROM reports.pnl
        WHERE company_id = $1
    `, companyID).Scan(&totalRevenueStr, &totalCOGSStr, &totalIndirectStr)
})

if err != nil {
    log.Printf("[Balance Sheet Query Error]: %v", err)
    http.Error(w, "Internal server error", http.StatusInternalServerError)
    return
}

revDec, cond1, err1 := apd.NewFromString(totalRevenueStr)
cogsDec, cond2, err2 := apd.NewFromString(totalCOGSStr)
indDec, cond3, err3 := apd.NewFromString(totalIndirectStr)
if err1 != nil || cond1.Any() || err2 != nil || cond2.Any() || err3 != nil || cond3.Any() {
    log.Printf("[Balance Sheet Net Profit Parse Error]: %v / %v / %v", err1, err2, err3)
    http.Error(w, "Internal server error", http.StatusInternalServerError)
    return
}

var grossDec, netProfitDec apd.Decimal
apdCtx := apd.BaseContext.WithPrecision(34)
_, _ = apdCtx.Sub(&grossDec, revDec, cogsDec)
_, _ = apdCtx.Sub(&netProfitDec, &grossDec, indDec)

assets := []bsItemDTO{}
liabilities := []bsItemDTO{}
var totalAssetsDec, totalLiabilitiesDec apd.Decimal

for _, item := range items {
    d, cond, err := apd.NewFromString(item.ClosingBalance)
    if err != nil || cond.Any() {
        log.Printf("[Balance Sheet Error] invalid decimal %q (cond: %v) for %q: %v", item.ClosingBalance, cond, item.LedgerName, err)
        http.Error(w, "Internal server error", http.StatusInternalServerError)
        return
    }
    amtDec := *d
    pg := strings.TrimSpace(item.PrimaryGroup)
    parent := strings.TrimSpace(item.ParentGroup)
    pgLower := strings.ToLower(pg)
    parentLower := strings.ToLower(parent)

    isAsset := pg == "Current Assets" || pg == "Fixed Assets" || pg == "Investments" || pg == "Bank Accounts" || pg == "Cash-in-hand" || pg == "Stock-in-hand" || pg == "Loans & Advances (Asset)" || pg == "Sundry Debtors" || pg == "Deposits (Asset)" || pg == "Misc. Expenses (ASSET)" || pg == "Branch / Divisions" ||
        strings.Contains(pgLower, "asset") || strings.Contains(pgLower, "bank") || strings.Contains(pgLower, "cash") || strings.Contains(pgLower, "investment") || strings.Contains(pgLower, "debtor") || strings.Contains(pgLower, "deposit") || strings.Contains(pgLower, "stock") ||
        strings.Contains(parentLower, "asset") || strings.Contains(parentLower, "bank") || strings.Contains(parentLower, "cash") || strings.Contains(parentLower, "investment") || strings.Contains(parentLower, "debtor") || strings.Contains(parentLower, "deposit") || strings.Contains(parentLower, "stock")

    isExplicitLiability := pg == "Capital Account" || pg == "Current Liabilities" || pg == "Loans (Liability)" || pg == "Sundry Creditors" || pg == "Duties & Taxes" || pg == "Provisions" || pg == "Secured Loans" || pg == "Unsecured Loans" || pg == "Bank OD A/c" || pg == "Bank OCC A/c" || strings.Contains(pgLower, "creditor") || strings.Contains(pgLower, "liability")

    if !isAsset && !isExplicitLiability {
        log.Printf("[Balance Sheet Warning] unrecognized primary_group %q for ledger %q — defaulting to Asset", pg, item.LedgerName)
    }

    if isExplicitLiability {
        var liabAmt apd.Decimal
        liabAmt.Neg(&amtDec)
        liabilities = append(liabilities, bsItemDTO{Name: item.LedgerName, Amount: formatAmountDec(&liabAmt)})
        _, _ = apdCtx.Add(&totalLiabilitiesDec, &totalLiabilitiesDec, &liabAmt)
    } else {
        assets = append(assets, bsItemDTO{Name: item.LedgerName, Amount: formatAmountDec(&amtDec)})
        _, _ = apdCtx.Add(&totalAssetsDec, &totalAssetsDec, &amtDec)
    }
}

if netProfitDec.Sign() >= 0 {
    liabilities = append(liabilities, bsItemDTO{Name: "Profit & Loss A/c (Current Period)", Amount: formatAmountDec(&netProfitDec)})
    _, _ = apdCtx.Add(&totalLiabilitiesDec, &totalLiabilitiesDec, &netProfitDec)
} else {
    var lossAmt apd.Decimal
    lossAmt.Neg(&netProfitDec)
    assets = append(assets, bsItemDTO{Name: "Profit & Loss A/c (Current Period)", Amount: formatAmountDec(&lossAmt)})
    _, _ = apdCtx.Add(&totalAssetsDec, &totalAssetsDec, &lossAmt)
}

var workingCapitalDec, diffDec apd.Decimal
_, _ = apdCtx.Sub(&workingCapitalDec, &totalAssetsDec, &totalLiabilitiesDec)
_, _ = apdCtx.Sub(&diffDec, &totalAssetsDec, &totalLiabilitiesDec)

resp := balanceSheetResponseDTO{
    Assets:           assets,
    TotalAssets:      formatAmountDec(&totalAssetsDec),
    Liabilities:      liabilities,
    TotalLiabilities: formatAmountDec(&totalLiabilitiesDec),
    WorkingCapital:   formatAmountDec(&workingCapitalDec),
    IsBalanced:       diffDec.IsZero(),
    ImbalanceAmount:  formatAmountDec(&diffDec),
}
```

---

## Phase 4: Runtime Diagnostics & Verification Checklist

1. **Trial Balance Net Closing Balance Check:**
   ```sql
   SELECT SUM(closing_balance::numeric) AS trial_balance_net_diff
   FROM reports.trial_balance WHERE company_id = '<company_id>';
   -- MUST return exactly 0.00
   ```

2. **P&L Section Breakdown Check:**
   ```sql
   SELECT primary_group, SUM(net_amount::numeric) AS section_total
   FROM reports.pnl WHERE company_id = '<company_id>'
   GROUP BY primary_group ORDER BY primary_group;
   ```

3. **Balance Sheet Asset / Liability Equivalence:**
   Query `GET /api/v1/reports/balance-sheet?company_id=<company_id>` and verify `is_balanced: true` with `imbalance_amount: "0.00"`.
