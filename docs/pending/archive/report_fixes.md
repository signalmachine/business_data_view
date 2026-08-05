# Archived: Report Fixes Implementation Specification

> **Status:** Implemented & Verified in Migrations 0012/0013 and `internal/handler/reports_financial.go`.

### Fix 1 — P&L category bug (Applied)
In `PnL()`, `internal/handler/reports_financial.go`: Exact `switch pg` matching for `"Sales Accounts", "Direct Incomes", "Indirect Incomes"`, `"Purchase Accounts", "Direct Expenses"`, `"Indirect Expenses"`.

### Fix 2 — Balance Sheet sign-blind bucketing (Applied)
In `BalanceSheet()`, `internal/handler/reports_financial.go`: Preserved directional signs (`Neg()` for liabilities, direct for assets) instead of `Abs()`.

### Fix 3 — Surface Net Profit/(Loss) on Balance Sheet (Applied)
In `BalanceSheet()`: Dynamically queries `reports.pnl` and appends `"Profit & Loss A/c (Current Period)"` to Capital/Liabilities.

### Fix 4 — Proper double-entry stock treatment (Applied)
- Tally XML fetch request in `internal/tallyxml/parser.go` fetches `<FETCH>ClosingBalance</FETCH>` and `<FETCH>ClosingValue</FETCH>`.
- `cmd/tally_connector/main.go`, `internal/tallywire/types.go`, and `internal/store/ledger.go` ingest `closing_balance` and `closing_value` into `tally.stock_items`.
- Migrations `0012` and `0013` update schema and reporting views (`reports.pnl` Trading Account & `reports.balance_sheet` Closing Stock asset).
