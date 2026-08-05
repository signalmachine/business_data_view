Based on everything we uncovered, here are concrete rule additions I'd recommend for `AGENTS.md`, written in the same style as the existing 42 rules. Each one is traceable to a specific bug we found — not speculative.

---

## 43. TDL Fetch/Struct Parity (Connector XML Mapping)

- **Every `<FETCH>` Field Requested MUST Have a Corresponding Struct Field, and Vice Versa:**
  Whenever `BuildTDLEnvelope` (or any TDL request builder) adds a `<FETCH>FieldName</FETCH>` entry for a collection type, the corresponding XML-decoding struct in `cmd/tally_connector` (e.g. `tallyLedgerXML`, `tallyGroupXML`, `tallyStockItemXML`) MUST declare a matching field with the correct `xml:"TAG"` tag, and that field MUST be copied into the outgoing `tallywire.*Entry` DTO. A field requested via `FETCH` but never captured in the decode struct is a silent data-loss bug — Tally returns the value, Go discards it, and no error surfaces anywhere in the pipeline.
  - **Mandatory Review Checklist:** Any PR that adds or modifies a `<FETCH>` list in `BuildTDLEnvelope` MUST be reviewed against the matching decode struct in the same diff. A `FETCH` addition without a corresponding struct field addition is a blocking defect.
  - **Root Cause Reference:** This exact gap caused `IsRevenue` to be requested from Tally's `Group` collection but never captured in `tallyGroupXML`, leaving `tally.groups.is_revenue` permanently `FALSE` and breaking P&L classification for every company.

## 44. Master Data Ingestion MUST Use Per-Record Savepoint Isolation

- **No Whole-Batch Rollback on a Single Bad Master Record:**
  Ingestion handlers for `ledgers`, `groups`, `stock_items`, and `godowns` MUST isolate each record in its own savepoint (`spTx := tx.Begin(ctx)`), exactly as `handlePostVouchers` already does, rather than wrapping the entire incoming batch in one `WithTenantTx` closure. A single malformed record (e.g. an unparseable opening balance string) currently aborts and rolls back every other valid record in that sync batch — silently discarding an entire cycle's worth of otherwise-correct master data with only a generic error log line.
  - Rejected records MUST be collected and returned to the caller (mirroring the `rejected []rejectedItem` pattern in `PostVouchers`) so partial-batch failures are visible in the sync response, not just in server logs.

## 45. Decimal Parse Success MUST Gate Value Substitution, Not Silently Fall Back to Raw Input

- **Extending Rule 5 — the "optimistic reassignment" anti-pattern:**
  Code of the form `if parsed, err := ParseX(raw); err == nil { value = parsed }` (no `else` branch) is a Rule 5 violation even though it superficially checks `err`. On failure, `value` silently retains the **unconverted raw string** and is passed downstream (e.g. directly into a `NUMERIC` bind parameter), rather than the error being propagated. This differs from outright discarding `err` (`_, _ = ParseX(raw)`) only in that the bug is harder to spot in review — the `err` variable is checked, just not acted on. Any conditional reassignment on parse success MUST have a corresponding failure branch that returns the error to the caller; there is no valid case where continuing with an unparsed, unvalidated raw string is preferable to failing the record explicitly.

## 46. Reporting Views MUST Enumerate All GAAP-Relevant Source Tables, Not Just `tally.ledgers`

- **No Financial Statement View May Assume All Balance-Sheet-Relevant Data Lives on a Ledger Row:**
  Not all financial figures Tally reports originate from `tally.ledgers.opening_balance` — inventory valuation (`tally.stock_items.opening_value`/`opening_balance`) is a documented exception: Tally computes Opening/Closing Stock from stock item valuation, not from a ledger balance, so the "Stock-in-Hand" ledger frequently carries `0` in its own `OPENINGBALANCE` export. Any new or modified `reports.*` view claiming to represent a complete Trial Balance, Balance Sheet, or P&L (Trading Account section) MUST be checked against the full list of tables in `## 3.1 PostgreSQL Schemas & Tables` that hold GAAP-relevant balances, not just `tally.ledgers`, before being considered complete. When adding a new source table to a report view via `UNION ALL` or a join, document in a comment which Tally concept it represents and why it doesn't originate from a ledger row.

## 47. Tally Master-Data Export Quirks MUST Be Documented Inline, Not Rediscovered

- **Known Tally XML Export Conventions Require a Reference Comment at the Point of Use:**
  Tally's XML export has non-obvious, undocumented-by-Tally conventions that materially affect correctness and are easy to get wrong silently (no error, just wrong classification/values). At minimum, the following MUST be documented with an inline comment at the parsing/query site, not left implicit:
  - Reserved root account groups export `<PARENT>Primary</PARENT>` — never blank/NULL. Any hierarchy-resolution logic (e.g. `reports.group_hierarchy`) anchoring on `parent IS NULL OR parent = ''` alone will silently fail to classify any group, because that condition never matches real data. The correct anchor condition MUST also check `LOWER(parent) = 'primary'`.
  - Debit/Credit sign convention on `OPENINGBALANCE`/`CLOSINGBALANCE`: a negative value or `Dr` suffix means a debit balance (store as positive per this app's convention); a positive value or `Cr` suffix means a credit balance (store as negative). This is already correctly implemented in `ParseTallyOpeningOrClosingBalance` — the requirement here is that any _new_ code parsing a similar Tally balance field must reuse this function rather than reimplementing the sign logic independently.
  - Any additional quirks discovered during future debugging (e.g. behavior of `ISOPTIONAL` vs `ISPOSTDATED`, which were conflated in a prior bug) MUST be added to this rule as they're found, so they aren't rediscovered by the next engineer via a production data mismatch.

## 48. Schema Scaffolding Without Application Logic MUST Be Flagged, Not Left Silent

- **No Undocumented Dormant Schema:**
  Tables, columns, or enum values added to a migration in anticipation of a feature (e.g. `tally.fiscal_year_sync_state`, `tally.sync_run_fiscal_years`, `run_type = 'backfill'`) that have **no corresponding read or write path anywhere in the Go codebase** MUST be flagged with a `-- SCAFFOLDING: not yet implemented, see <ticket/issue>` comment in the migration file at the time they're added, or removed if the feature was abandoned. Silent schema-application drift (schema implies a capability that doesn't exist) misleads future engineers investigating data-completeness bugs into assuming a safety mechanism is active when it isn't — as happened when `is_fully_backfilled` was initially suspected as the root cause of a trial balance mismatch before being ruled out by inspection.
