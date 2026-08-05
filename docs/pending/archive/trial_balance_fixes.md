# Archived: Trial Balance Report Fixes & Backend-Driven Architecture Specification

> **Status:** Implemented & Verified in `internal/handler/reports_financial.go`, `web/server/src/lib/types.ts`, `web/server/src/lib/api.ts`, and `web/server/src/routes/reports/trial_balance/+page.svelte`.

## Summary of Implemented Solutions

1. **Gross Group Accumulation:**
   - Go handler in `reports_financial.go` accumulates separate `grossDebitDec` and `grossCreditDec` per group.
   - Group View totals match Individual Ledger View gross totals without netting child debit/credit ledgers together.

2. **Nested Group Hierarchy:**
   - SQL query joins `reports.group_hierarchy` (`COALESCE(gh.root_primary_group, t.parent_group) AS primary_group`).

3. **Backend-Driven `hide_zero` Filtering:**
   - Parameter `?hide_zero=true` handles zero-activity filtering on the server.

4. **Zero Svelte Calculations:**
   - Svelte component binds directly to API string amounts (`closing_debit`, `closing_credit`, `total_closing_debit`, `total_closing_credit`) without `Number()` or `.reduce()`.
