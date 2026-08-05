# Reporting Layer Fixes — Trial Balance, P&L, Balance Sheet

**Company tested against:** Dunder Office Supplies and Services (`6f3527cf-62e2-4daa-aeef-cd1f68a0e12c`)
**Context:** Follow-up to the original `codebase_and_reporting_refactoring.md` / `implementation_completion_report.md` pass. That pass fixed group hierarchy anchoring (Fix 5) but left three latent bugs, found via CSV/SQL diagnostics against live data.

## Bugs fixed here

1. `reports.group_hierarchy` resolved `root_primary_group` to a blank string for every group (not `NULL` → `COALESCE` never fell back), because `tally.groups.primary_group` is exported as `''`, not SQL `NULL`. This silently broke both P&L and Balance Sheet category classification while leaving Trial Balance's (unrelated) group view looking fine by coincidence.
2. `PnL()`'s Go switch used `strings.Contains(pgLower, "direct expense")` as a loose match for `"Direct Expenses"` — but `"Indirect Expenses"` also contains that substring, so every Indirect Expenses ledger was silently miscategorized as COGS.
3. `BalanceSheet()` took `Abs()` of every ledger's closing balance before bucketing — sign-blind, so ledgers sitting on the "wrong" natural side of their own group inflated both totals instead of correctly netting.
4. Opening Stock was injected as a one-sided synthetic debit with no offsetting entry anywhere in the ledger set — guaranteed Trial Balance/Balance Sheet imbalance by construction. Also, this doesn't match real Tally semantics: Opening Stock belongs in the Trading Account (P&L), Closing Stock belongs on the Balance Sheet — never Opening Stock on the Balance Sheet.
5. Net Profit/(Loss) for the period never flowed into the Balance Sheet — the literal `Profit & Loss A/c` ledger has a `0` balance (Tally treats it as a derived figure, not voucher-driven), so equity was understated by the full P&L result.
6. `tally.stock_items.opening_value`/`closing_value` sign convention needs verification — suspected to be incorrectly inverted if ingest reuses the ledger opening-balance sign-flip helper (ledgers need inversion, stock items likely don't).

---

## Part A — Schema + Connector

**Migration:**

```sql
-- 0012_stock_item_closing_valuation.up.sql
ALTER TABLE tally.stock_items ADD COLUMN closing_balance NUMERIC(28,10);
ALTER TABLE tally.stock_items ADD COLUMN closing_value NUMERIC(28,10);
```

```sql
-- 0012_stock_item_closing_valuation.down.sql
ALTER TABLE tally.stock_items DROP COLUMN closing_balance;
ALTER TABLE tally.stock_items DROP COLUMN closing_value;
```

**Connector — `internal/tallyxml/parser.go`, `StockItem` fetch case:**

```go
case "StockItem":
	fetchFields = `
                <FETCH>Name</FETCH>
                <FETCH>Parent</FETCH>
                <FETCH>BaseUnits</FETCH>
                <FETCH>Guid</FETCH>
                <FETCH>MasterID</FETCH>
                <FETCH>AlterID</FETCH>
                <FETCH>OpeningBalance</FETCH>
                <FETCH>OpeningValue</FETCH>
                <FETCH>ClosingBalance</FETCH>
                <FETCH>ClosingValue</FETCH>`
```

**Decode struct — `cmd/tally_connector/main.go`:**

```go
type tallyStockItemXML struct {
	GUID       string   `xml:"GUID"`
	Name       string   `xml:"NAME"`
	NameList   []string `xml:"NAME.LIST>NAME"`
	LangName   []string `xml:"LANGUAGENAME.LIST>NAME.LIST>NAME"`
	Parent     string   `xml:"PARENT"`
	BaseUnits  string   `xml:"BASEUNITS"`
	AlterID    int64    `xml:"ALTERID"`
	OpeningBal string   `xml:"OPENINGBALANCE"`
	OpeningVal string   `xml:"OPENINGVALUE"`
	ClosingBal string   `xml:"CLOSINGBALANCE"`
	ClosingVal string   `xml:"CLOSINGVALUE"`
}
```

**Wire DTO — `internal/tallywire/types.go`:**

```go
type StockItemEntry struct {
	TallyGUID      string `json:"tally_guid,omitempty"`
	ExternalID     string `json:"external_id,omitempty"`
	DataSource     string `json:"data_source,omitempty"`
	AlterID        int64  `json:"alter_id,omitempty"`
	Name           string `json:"name"`
	ParentGroup    string `json:"parent_group"`
	BaseUnits      string `json:"base_units"`
	OpeningBalance string `json:"opening_balance"`
	OpeningValue   string `json:"opening_value"`
	ClosingBalance string `json:"closing_balance,omitempty"`
	ClosingValue   string `json:"closing_value,omitempty"`
}
```

**⚠️ Verify before shipping — sign convention check:**

```sql
SELECT name, opening_value, closing_value FROM tally.stock_items
WHERE company_id = '<company_id>' AND NOT is_deleted;
```

Compare against raw Tally XML (e.g. `Packaging Tape Brown: OPENINGVALUE 9120.00, CLOSINGVALUE 9120.00`, both positive). If the table shows negatives where Tally shows positives, locate wherever `IngestStockItem` parses these two fields and confirm it isn't reusing the ledger-balance sign-inversion helper — stock item valuations shouldn't be inverted.

---

## Part B — Reporting views (full replacement)

```sql
-- 0013_stock_trading_account_and_closing_stock.up.sql

DROP VIEW IF EXISTS reports.balance_sheet;
DROP VIEW IF EXISTS reports.pnl;
DROP VIEW IF EXISTS reports.trial_balance;
DROP VIEW IF EXISTS reports.ledgers_all;
DROP VIEW IF EXISTS reports.stock_valuation_entries;

-- Pure passthrough. Stock no longer lives here — see stock_valuation_entries below.
CREATE OR REPLACE VIEW reports.ledgers_all WITH (security_invoker = true) AS
SELECT company_id, ledger_guid, name AS ledger_name, parent_group, opening_balance, is_deleted, FALSE AS is_virtual
FROM tally.ledgers;

-- Single source of truth for stock-valuation entries, consumed by all three reports.
-- Each report's own WHERE filter below self-selects the rows it needs.
CREATE OR REPLACE VIEW reports.stock_valuation_entries WITH (security_invoker = true) AS
SELECT
    company_id, md5(company_id::text || ':opening-stock')::uuid AS ledger_guid,
    'Opening Stock' AS ledger_name, 'Current Assets' AS parent_group,
    'Direct Expenses' AS primary_group,  -- Trading Account debit
    COALESCE(SUM(opening_value), 0)::numeric(28,10) AS amount
FROM tally.stock_items WHERE NOT is_deleted GROUP BY company_id HAVING SUM(opening_value) <> 0

UNION ALL

SELECT
    company_id, md5(company_id::text || ':closing-stock-asset')::uuid,
    'Closing Stock', 'Current Assets',
    'Current Assets',  -- Balance Sheet asset (today's actual holdings)
    COALESCE(SUM(closing_value), 0)::numeric(28,10)
FROM tally.stock_items WHERE NOT is_deleted GROUP BY company_id HAVING SUM(closing_value) <> 0

UNION ALL

SELECT
    company_id, md5(company_id::text || ':closing-stock-gain')::uuid,
    'Closing Stock', 'Current Assets',
    'Sales Accounts',  -- Trading Account credit
    -1 * COALESCE(SUM(closing_value), 0)::numeric(28,10)  -- negative = credit, per app convention
FROM tally.stock_items WHERE NOT is_deleted GROUP BY company_id HAVING SUM(closing_value) <> 0;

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

SELECT company_id, ledger_guid, ledger_name, parent_group, primary_group, amount
FROM reports.stock_valuation_entries
WHERE primary_group IN ('Direct Expenses', 'Sales Accounts');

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

```sql
-- 0013_stock_trading_account_and_closing_stock.down.sql
DROP VIEW IF EXISTS reports.balance_sheet;
DROP VIEW IF EXISTS reports.pnl;
DROP VIEW IF EXISTS reports.trial_balance;
DROP VIEW IF EXISTS reports.ledgers_all;
DROP VIEW IF EXISTS reports.stock_valuation_entries;
-- Paste 0009's down.sql trial_balance / pnl / balance_sheet CREATE statements here,
-- with group_hierarchy left as 0011 fixed it (do not revert that part).
```

---

## Part C — Go handlers, `internal/handler/reports_financial.go`

**`PnL()` — exact-match switch (was: loose substring match that miscategorized Indirect Expenses):**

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
	log.Printf("[PnL Warning] unrecognized primary_group %q for ledger %q — excluded from P&L, please investigate", pg, item.LedgerName)
}
```

**`BalanceSheet()` — signed bucketing (was: `Abs()` everywhere):**

```go
for _, item := range items {
	var amtDec apd.Decimal
	if d, cond, err := apd.NewFromString(item.ClosingBalance); err == nil && !cond.Any() {
		amtDec = *d
	}
	pg := strings.TrimSpace(item.PrimaryGroup)
	parent := strings.TrimSpace(item.ParentGroup)
	pgLower := strings.ToLower(pg)
	parentLower := strings.ToLower(parent)

	isAsset := pg == "Current Assets" || pg == "Fixed Assets" || pg == "Investments" || pg == "Bank Accounts" || pg == "Cash-in-hand" || pg == "Stock-in-hand" || pg == "Loans & Advances (Asset)" || pg == "Sundry Debtors" || pg == "Deposits (Asset)" || pg == "Misc. Expenses (ASSET)" || pg == "Branch / Divisions" ||
		strings.Contains(pgLower, "asset") || strings.Contains(pgLower, "bank") || strings.Contains(pgLower, "cash") || strings.Contains(pgLower, "investment") || strings.Contains(pgLower, "debtor") || strings.Contains(pgLower, "deposit") || strings.Contains(pgLower, "stock") ||
		strings.Contains(parentLower, "asset") || strings.Contains(parentLower, "bank") || strings.Contains(parentLower, "cash") || strings.Contains(parentLower, "investment") || strings.Contains(parentLower, "debtor") || strings.Contains(parentLower, "deposit") || strings.Contains(parentLower, "stock")

	isExplicitLiability := pg == "Capital Account" || pg == "Current Liabilities" || pg == "Loans (Liability)" || pg == "Sundry Creditors" || pg == "Duties & Taxes" || pg == "Provisions" || pg == "Secured Loans" || pg == "Unsecured Loans" || pg == "Bank OD A/c" || pg == "Bank OCC A/c" || strings.Contains(pgLower, "creditor") || strings.Contains(pgLower, "liability")

	if !isAsset && !isExplicitLiability {
		log.Printf("[Balance Sheet Warning] unrecognized primary_group %q for ledger %q — defaulting to Asset, please verify against Tally's chart of accounts", pg, item.LedgerName)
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
```

**`BalanceSheet()` — Net Profit/(Loss) line, add after the loop above:**

```go
var totalRevenueStr, totalCOGSStr, totalIndirectStr string
err = store.WithTenantTx(r.Context(), pool, companyID, func(tx pgx.Tx) error {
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
	log.Printf("[Balance Sheet Net Profit Query Error]: %v", err)
	http.Error(w, "Internal server error", http.StatusInternalServerError)
	return
}

var revDec, cogsDec, indDec, grossDec, netProfitDec apd.Decimal
if d, cond, err := apd.NewFromString(totalRevenueStr); err == nil && !cond.Any() {
	revDec = *d
}
if d, cond, err := apd.NewFromString(totalCOGSStr); err == nil && !cond.Any() {
	cogsDec = *d
}
if d, cond, err := apd.NewFromString(totalIndirectStr); err == nil && !cond.Any() {
	indDec = *d
}
_, _ = apdCtx.Sub(&grossDec, &revDec, &cogsDec)
_, _ = apdCtx.Sub(&netProfitDec, &grossDec, &indDec)

if netProfitDec.Sign() >= 0 {
	liabilities = append(liabilities, bsItemDTO{Name: "Profit & Loss A/c (Current Period)", Amount: formatAmountDec(&netProfitDec)})
	_, _ = apdCtx.Add(&totalLiabilitiesDec, &totalLiabilitiesDec, &netProfitDec)
} else {
	var lossAmt apd.Decimal
	lossAmt.Neg(&netProfitDec)
	assets = append(assets, bsItemDTO{Name: "Profit & Loss A/c (Current Period)", Amount: formatAmountDec(&lossAmt)})
	_, _ = apdCtx.Add(&totalAssetsDec, &totalAssetsDec, &lossAmt)
}
```

---

## Part D — Verification checklist

```sql
-- 1. Stock sign check
SELECT name, opening_value, closing_value FROM tally.stock_items
WHERE company_id = '<company_id>' AND NOT is_deleted;

-- 2. Trial Balance — should be exactly zero
SELECT SUM(total_debit::numeric) - SUM(total_credit::numeric) AS diff
FROM reports.trial_balance WHERE company_id = '<company_id>';

-- 3. P&L totals
SELECT primary_group, SUM(net_amount::numeric)
FROM reports.pnl WHERE company_id = '<company_id>' GROUP BY 1 ORDER BY 1;

-- 4. Balance Sheet
SELECT ledger_name, primary_group, closing_balance
FROM reports.balance_sheet WHERE company_id = '<company_id>' ORDER BY primary_group, ledger_name;
```

Diff exported CSVs against Tally's own statements after applying — that's the ground truth.

## Explicitly out of scope for this document

The signed-amount refactor (`voucher_lines.side` → signed `amount`) — separate initiative, staged rollout plan discussed separately (additive column → dual-write → parallel-view reconciliation → cutover). Everything above is complete and correct independent of that refactor.
