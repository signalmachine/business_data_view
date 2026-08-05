### Fix 1 — P&L category bug (from last message, unchanged, apply this)

In `PnL()`, `internal/handler/reports_financial.go`:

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

(Replaces the `strings.Contains(...,"direct expense")` substring version — that's what was catching `"Indirect Expenses"`.)

---

### Fix 2 — Balance Sheet sign-blind bucketing (the ₹3,32,070 part)

In `BalanceSheet()`, same file — replace the `Abs()`-everywhere block:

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
		// App convention: positive = debit, negative = credit. Liabilities carry a
		// natural credit balance, so flip sign to show the normal-side value as
		// positive. A ledger with an atypical debit balance here (e.g. an advance
		// paid to a supplier who's normally a creditor) correctly REDUCES the
		// Liabilities total instead of inflating it — same as how Tally itself
		// nets bill-wise party balances rather than blindly summing magnitudes.
		var liabAmt apd.Decimal
		liabAmt.Neg(&amtDec)
		liabilities = append(liabilities, bsItemDTO{Name: item.LedgerName, Amount: formatAmountDec(&liabAmt)})
		_, _ = apdCtx.Add(&totalLiabilitiesDec, &totalLiabilitiesDec, &liabAmt)
	} else {
		// Assets already carry a natural debit balance under the app's convention
		// (positive = debit), so no sign flip needed here.
		assets = append(assets, bsItemDTO{Name: item.LedgerName, Amount: formatAmountDec(&amtDec)})
		_, _ = apdCtx.Add(&totalAssetsDec, &totalAssetsDec, &amtDec)
	}
}
```

Only real change: `Neg()` instead of `Abs()` for liabilities, and `amtDec` used directly (no `Abs()`) for assets. Line items can now legitimately show as negative — that's correct and informative (it tells you at a glance "this creditor is actually in a receivable position").

---

### Fix 3 — Surface Net Profit/(Loss) on the Balance Sheet

Still inside `BalanceSheet()`, add a second query and inject a synthetic Capital-side line, right after your existing `items` query and before the aggregation loop:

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

var revDec, cogsDec, indDec, netProfitDec apd.Decimal
if d, cond, err := apd.NewFromString(totalRevenueStr); err == nil && !cond.Any() {
	revDec = *d
}
if d, cond, err := apd.NewFromString(totalCOGSStr); err == nil && !cond.Any() {
	cogsDec = *d
}
if d, cond, err := apd.NewFromString(totalIndirectStr); err == nil && !cond.Any() {
	indDec = *d
}
apdCtx := apd.BaseContext.WithPrecision(34)
var grossDec apd.Decimal
_, _ = apdCtx.Sub(&grossDec, &revDec, &cogsDec)
_, _ = apdCtx.Sub(&netProfitDec, &grossDec, &indDec)
```

Then, **after** your main `for _, item := range items` loop finishes (so it doesn't get double-processed as a ledger row), add:

```go
// Net Profit/(Loss) for the period isn't a voucher-driven ledger balance — Tally
// treats it as derived (Income − Expenses for the period), same category as Closing
// Stock. Surface it explicitly rather than relying on the literal "Profit & Loss A/c"
// ledger row, whose own closing_balance is 0 (no vouchers post directly to it).
liabilities = append(liabilities, bsItemDTO{Name: "Profit & Loss A/c (Current Period)", Amount: formatAmountDec(&netProfitDec)})
_, _ = apdCtx.Add(&totalLiabilitiesDec, &totalLiabilitiesDec, &netProfitDec)
```

---

### Fix 4 — Proper double-entry stock treatment (Option 2, now that ClosingValue is confirmed live)

**Connector** — `internal/tallyxml/parser.go`, `StockItem` fetch case:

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

**Decode struct** — `cmd/tally_connector/main.go`, `tallyStockItemXML`:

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
	ClosingBal string   `xml:"CLOSINGBALANCE"`  // ADDED
	ClosingVal string   `xml:"CLOSINGVALUE"`    // ADDED
}
```

And wherever this struct is mapped into `tallywire.StockItemEntry` in `main.go` (alongside the existing `OpeningBal`/`OpeningVal` assignment), add:

```go
ClosingBalance: parseBoolDeemed... // no — this is numeric, reuse whatever numeric-parse helper OpeningBal already uses
ClosingBalance: s.ClosingBal,
ClosingValue:   s.ClosingVal,
```

**Wire DTO** — `internal/tallywire/types.go`:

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
	ClosingBalance string `json:"closing_balance,omitempty"` // ADDED
	ClosingValue   string `json:"closing_value,omitempty"`   // ADDED
}
```

**Store** — find `IngestStockItem` (likely `internal/store/stock.go` or similar) and apply the same pattern as `IngestLedger`: parse `ClosingValue` via `tallyxml.ParseTallyOpeningOrClosingBalance` (propagate errors, don't swallow them — Rule 45), and add `closing_balance`/`closing_value` to the `INSERT`/`ON CONFLICT DO UPDATE` column list. I don't have that file's exact current contents — if you paste it, I'll give you the precise diff; otherwise this is a direct copy of `IngestLedger`'s shape.

**Migration — schema:**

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

**Migration — reporting views:**

```sql
-- 0013_stock_trading_account_and_closing_stock_asset.up.sql

-- ledgers_all reverts to a pure passthrough — stock no longer belongs here.
-- Opening Stock now lives only in the Trading Account (reports.pnl);
-- Closing Stock now lives only on the Balance Sheet, added directly below.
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

-- Trading Account debit: Opening Stock, sourced from Tally's own stock valuation
-- (tally.stock_items.opening_value) -- stock isn't a ledger-side concept in Tally.
SELECT
    s.company_id, md5(s.company_id::text || ':opening-stock-pnl')::uuid, 'Opening Stock',
    'Current Assets', 'Direct Expenses',
    COALESCE(SUM(s.opening_value), 0)::numeric(28,10)
FROM tally.stock_items s
WHERE NOT s.is_deleted
GROUP BY s.company_id
HAVING SUM(s.opening_value) <> 0

UNION ALL

-- Trading Account credit: Closing Stock, sourced from Tally's own costing engine
-- (tally.stock_items.closing_value) -- FIFO/weighted-average per item, not re-derived here.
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

-- Closing Stock as a Current Asset -- Balance Sheet shows CLOSING valuation, never
-- Opening (Opening Stock belongs only in the Trading Account, above).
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

(Down-migration: mirror your `0009` down file's `trial_balance`/`pnl`/`balance_sheet` definitions — happy to write it out if you want it explicitly, but it's a straight revert to what's already in your `0009` down migration.)

One side effect worth knowing: `reports.trial_balance` now shows **zero synthetic rows at all** — no stock line, period. That's correct Tally behavior (stock was never a Trial Balance concept), and it means your Trial Balance should now balance to `0.00` on its own, permanently.

---

## What will _not_ go away, and why that's correct, not a bug

After all four fixes, re-run the numbers and you'll likely still see a residual gap — my estimate is somewhere near ₹5,81,361.48, though the exact figure will shift slightly once real Closing Stock (vs. Opening) is in play. Here's why: this company's `Capital Account` ledger has `opening_balance = 0`. In real bookkeeping, Opening Stock's value had to come from _somewhere_ — normally an owner's capital investment recorded when the books were first opened. That capital entry was apparently never recorded in this company's Tally file. **No amount of report-layer SQL can invent a funding source that was never booked** — real Tally, asked to produce a from-scratch Balance Sheet for this same company from the same masters, would show the identical hole.

The professionally correct move here isn't to force a fake balance — it's to **surface it plainly** (`ImbalanceAmount` in your existing `BalanceSheet()` response already does this) and tell the client: _"Book an opening Capital/Reserves entry in Tally matching your true opening net worth as of the ledger's start date."_ That's a bookkeeping fix on their end, not a code fix on yours — and it's exactly the kind of finding a CA firm would want flagged explicitly rather than hidden.

## Action checklist

1. Apply Fix 1 and Fix 2 (Go) — quick, no new data needed.
2. Apply Fix 3 (Go, queries `reports.pnl`) — depends on nothing new.
3. Locate `IngestStockItem`, paste it here if you want the exact diff for Fix 4's store layer — otherwise adapt from `IngestLedger`'s shape yourself.
4. Apply Fix 4's connector + migration changes, resync, then re-pull all four CSVs.
5. Expect Trial Balance to hit `0.00` exactly. Expect Balance Sheet's gap to shrink to roughly the missing-Capital amount — treat that as a client-data flag, not a bug to keep chasing.
