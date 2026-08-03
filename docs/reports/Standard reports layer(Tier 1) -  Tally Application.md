## Module 0 — Foundations & Data Contract

- Confirm the exact mirrored tables/views this layer reads from: ledgers with resolved group hierarchy, vouchers (all types, normalized), voucher-line/ledger-entries, bill allocations, stock items + movements, cost centres
- **Voucher-class exclusion logic (critical, upstream of every other module):**
  - **Optional vouchers** — memorandum-only, must be excluded from all standard/actual reports by default
  - **Post-dated vouchers** — excluded from current reports until their date arrives; feeds directly into the PDC register in Module 1
  - **Scenario vouchers** — only appear when a report explicitly requests that scenario, never in the regular/actual view
  - Audit this against your existing Trial Balance work specifically — getting this wrong silently corrupts Module 2's numbers even though sync looks complete
- Every check/report runs against a stated "as of" snapshot / AlterID watermark, traceable to an exact data version
- Fixed baseline-window convention used consistently wherever a trailing period is needed

---

## Module 1 — Core Books & Registers

1. Day Book
2. Cash Book
3. Bank Book (per bank ledger)
4. Sales Register
5. Purchase Register
6. Journal Register
7. Debit Note Register / Credit Note Register
8. Ledger Voucher report (per-ledger transaction history)
9. Group Vouchers (drill-down from group to constituent ledgers — moved here from Module 2)
10. Purchase Order / Sales Order registers
11. Receipt Note / Delivery Note registers
12. Post-Dated Cheque (PDC) register

**Success criterion:** every voucher, same order, same running balance, matches Tally's screen exactly, for every voucher type and every ledger tested.

---

## Module 2 — Financial Statements

_Your existing anchor module — audit against Module 0's exclusion rules before treating as fully proven_

1. Trial Balance
2. Profit & Loss Account (simple and Schedule VI grouped)
3. Balance Sheet (simple and Schedule VI grouped)

**Success criterion:** nets to zero, every ledger/group figure matches Tally to the paisa, at any date.

---

## Module 3 — Ratio & Flow Analysis

1. Ratio Analysis (current ratio, quick ratio, turnover ratios, etc.)
2. Cash Flow Statement (indirect method)
3. Fund Flow Statement (low priority — legacy, rarely used in modern TallyPrime workflows; build last if at all)

**Success criterion:** matches Tally's native computation for the same period; also cross-validates Module 2's categorization granularity.

---

## Module 4 — Outstanding Management

1. Bills Receivable (debtor ageing, bucketed)
2. Bills Payable (creditor ageing, bucketed)
3. Ledger-wise and Group-wise outstanding summary
4. Overdue Receivables / Overdue Payables _(build once, shared with Module 9)_

**Success criterion:** every open bill's outstanding amount and ageing bucket matches Tally exactly, on every date tested.

---

## Module 5 — Inventory Reports

_Only for companies carrying inventory_

1. Stock Summary (item-wise, any date)
2. Stock Item Movement Analysis
3. Godown/Location-wise Stock Summary
4. Batch-wise stock report (incl. expiry, if used)
5. Stock Ageing Analysis
6. Reorder Level report
7. Stock valuation report (matching configured costing method)
8. Price List
9. **Stock Item Profitability** — cross-validates this module against Module 2 simultaneously

**Success criterion:** quantity and value per item/batch/godown matches Tally exactly, at any date.

---

## Module 6 — Multi-Currency & Forex Reports

_Only for companies with foreign-currency ledgers_

1. Forex ledger balances (original currency + converted)
2. Unadjusted forex gain/loss report
3. Forex revaluation computation

**Success criterion:** converted balances and gain/loss match Tally's forex reports at configured rates/dates.

---

## Module 7 — Cost Centre / Cost Category Reports

_Only for companies using cost centres_

1. Cost Centre Summary
2. Cost Category-wise breakdown
3. Cost Centre-wise P&L, where configured

**Success criterion:** allocations sum back exactly to corresponding ledger-level figures in Module 2.

---

## Module 8 — Statutory Report Views _(Tally's own computation screens — never portal data)_

1. GSTR-1 computation view
2. GSTR-3B computation view
3. GST Annual Computation summary
4. TDS reports — Tally's native Outstanding and computation views
5. TCS reports, if applicable
6. e-Way Bill native report
7. e-Invoice native report

**Success criterion:** matches Tally's own statutory screens exactly. **Boundary discipline:** diff target is strictly what Tally itself displays — never GSTN/TRACES portal data. The moment this compares against portal data it becomes a recon product, which is explicitly out of scope.

---

## Module 9 — Native Exception Reports

1. Negative Ledgers (Tally's own screen)
2. Negative Stock
3. Overdue Receivables/Payables _(shared with Module 4.4)_
4. Post-Dated Vouchers exception report

**Success criterion:** exact match to Tally's own exception screens — and any disagreement with Tier 2's statistical layer is by definition a Tier 2 bug, since these are ground truth.

---

## Module 10 — Native Bank Reconciliation

1. Tally's own BRS screen — reconciled vs unreconciled marking, computed reconciled balance

**Success criterion:** matches Tally's BRS exactly. Distinct from the cross-system bank-rec _product_ discussed earlier (which matches against actual bank data) — this module only replicates Tally's internal reconciliation state.

---

## Module 11 — MIS & Projection Reports

_Lowest priority — build last, only for companies actually using these screens_

1. Cash Flow Projection
2. Interest calculation reports (only if interest-bearing ledgers are configured)
3. Payment Performance of Debtors

---

## Module 12 — Validation & Diff Harness

_Stand up alongside Module 1, not at the end_

- Go job that computes each report from the mirror and exports the equivalent Tally report for the same company + date
- Line-by-line diff (ledger/item/voucher level), never just totals — totals can match by coincidence
- Multiple test dates per report, not just "today," to exercise AlterID/incremental-sync correctness
- Running pass/fail matrix per report × per test company

---

## Build order

Module 0 (exclusion logic first, audited against existing TB work) → Module 1 (incl. new registers) → Module 12 harness in parallel from the start → Module 2 (re-verify against Module 0) → Module 4 → Module 3 (Fund Flow last within it) → Module 9 → Module 10 → Module 5 (if inventory applies) → Module 8 → Modules 6/7 (only if multi-currency/cost-centres apply) → Module 11 last.

Everything here stays internal-only, same discipline as before — its job is proving the mirror before Tier 2's analytics or any genuinely new (non-Tally-replica) product gets built on top of it.
