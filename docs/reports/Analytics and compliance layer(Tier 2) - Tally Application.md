Here's the consolidated syllabus, folding in everything from the reviews — gaps added, methodology fixes applied, GST and TDS pulled into their own modules, and build order corrected.

---

## Module 0 — Foundations & Data Contract

- Confirm the exact mirrored tables/views this layer reads from: ledgers with resolved group hierarchy, vouchers (all types, normalized), voucher-line/ledger-entries, bill allocations, stock items + movements, cost centres
- Every check runs against a stated "as of" snapshot / AlterID watermark, so any flag traces back to an exact data version
- Fixed baseline-window convention (e.g., trailing 12 months) used consistently across every statistical check

---

## Module 1 — Structural & Referential Integrity

1. Orphan/dangling references — voucher lines pointing to a non-existent ledger or stock item
2. Negative or impossible stock quantities
3. Voucher number gaps within a series
4. Unbalanced vouchers (debit ≠ credit at raw entry level)
5. Duplicate/near-duplicate ledger names
6. Ledger group reclassification over time (flag the drift itself, regardless of intent)
7. **Accounting-inventory mismatch** — a sales/purchase voucher with no corresponding stock movement, or vice versa (Tally allows accounting-only entries; this is a Tally-specific integrity check, distinct from generic orphan detection)
8. **Post-close alteration detection** — any voucher inside a period the business treats as closed (month-end/quarter-end/filed) that gets altered afterward, detected via AlterID history. Highest-value item in this module; reuses your existing AlterID/mirror expertise directly

---

## Module 2 — Cash & Bank Integrity

1. Negative cash-in-hand balance (Tally permits this; almost always a real error or red flag)
2. Unusually large single cash withdrawals relative to that ledger's own history
3. Bank ledger going negative on a non-overdraft account
4. Large cash payments to a single party in a short window (precursor to the structuring check in Module 9)

---

## Module 3 — Inventory Analytics

1. Slow-moving/dead stock — items with no movement in N days
2. Gross-margin-per-item drift — an item's realized margin dropping sharply period over period
3. Cost-vs-market divergence where trackable
4. (Negative stock lives in Module 1 as an integrity check; this module is about business signal, not data hygiene)

---

## Module 4 — GST Hygiene _(internal consistency only — no portal recon)_

1. Tax-rate consistency — same item/HSN taxed at different rates across vouchers
2. **Place-of-supply vs tax-type mismatch** — CGST+SGST vs IGST inconsistent with party's registered state (highest-value item in this module; purely mechanical, zero portal dependency)
3. HSN/SAC presence and consistency over time
4. RCM applicability without RCM liability booked
5. Composition-scheme party with ITC being claimed against their invoices
6. Blocked-credit ITC flags (motor vehicles, personal-consumption categories, etc.)
7. GST round-off ledger sanity — balance should stay in a tight range; drift implies an upstream rate error
8. Tax-invoice sequential-numbering continuity (GST-specific requirement, separate from Module 1's generic gap check)
9. Threshold-proximity monitoring — turnover approaching registration/e-invoicing/composition limits
10. Debit/credit note missing linkage to original invoice, or inconsistent GST treatment vs the original

**Boundary:** stop at "flag the inconsistency" — never compute actual liability or return figures.

---

## Module 5 — TDS Hygiene _(internal consistency only — no filing/26Q-24Q)_

1. Rate-vs-section consistency — same party/category deducted at inconsistent rates across vouchers
2. Threshold-crossing without deduction starting (single-payment and aggregate-annual thresholds)
3. **No-PAN higher-rate check** — party missing PAN but deducted at normal rather than mandated higher rate (highest-value, most mechanical item — but see the metadata caveat below)
4. Deducted-but-not-remitted — TDS liability ledger growing without matching challan-clearing vouchers within the statutory window
5. Double-deduction on advance + final payment without netting
6. Resident vs non-resident misclassification (flag only — treaty-rate computation is out of scope)
7. TDS vs TCS confusion on categories that should attract TCS

**Metadata caveat:** before building items 3, 6, or any certificate-dependent check, audit how reliably PAN and lower-deduction-certificate data actually exist in the mirror. If sparse, scope those out for v1 and lead with 1, 2, 4, and 5, which need nothing beyond ledger/voucher data already present.

**Boundary:** same as GST — flag inconsistency, never compute liability or generate return data.

---

## Module 6 — General Statutory & Bookkeeping Hygiene _(non-GST/TDS specific)_

1. Cash payment threshold flags — single-day cash expense to one party crossing statutory disallowance limits
2. Missing narration on high-value vouchers
3. **Round-number transaction flag — gated, not global.** Only apply to ledgers whose historical pattern is _not_ naturally round (rent/salary/EMI ledgers are round by nature and must be excluded, or this becomes the first check users learn to ignore)
4. Related-party proxy detection — same address/phone/PAN pattern across nominally distinct party ledgers

---

## Module 7 — Distributional & Outlier Analytics

1. **Per-ledger outlier detection — median/MAD (or IQR) as the default, not z-score.** Accounting data is typically skewed and heavy-tailed; z-scores get distorted by the very outliers being detected. Z-score is a fallback only where volume is high enough to behave reasonably
2. **Benford's Law first-digit test — segmented, not blanket.** Split ledgers into "natural/variable" (many vendors, variable amounts — apply Benford here) vs "fixed/recurring" (rent, salary, EMI — exclude; these fail Benford by design and aren't anomalies)
3. Party concentration shift — a vendor/customer's share of a ledger's activity jumping sharply period over period
4. Frequency anomalies — transaction-count z-score/MAD per ledger or party, distinct from amount-based outliers

---

## Module 8 — Trend & Ratio Analytics

1. Expense-to-revenue ratio drift per category
2. Working capital trend (current/quick ratio tracked over time, not just point-in-time)
3. DSO/DPO trend, built on the bill-wise ageing logic from the TB/ageing PoC work
4. Seasonal deviation — compare to same period last year rather than only a trailing average

---

## Module 9 — Pattern & Behavioral Analytics

1. Same-day reversal pairs
2. Structuring / threshold-splitting — multiple payments just under a statutory or internal-control limit within a short window
3. Duplicate payment detection — same party, same amount, same/adjacent date, different voucher
4. **Circular/round-tripping patterns — moved here deliberately as the hardest item in this module.** Needs graph-style traversal across parties/ledgers, meaningfully harder than the rest of Module 9; don't treat it as equal-effort to duplicate detection

---

## Module 10 — Reporting & Delivery Layer

1. Raw exception store — every flag, its source check, severity, and exact mirror snapshot (fully deterministic, no LLM involved)
2. Prioritization/scoring — combine weak signals per voucher/party into one severity score rather than showing every raw flag
3. Digest generation via the Responses API agent — plain-language summary with drill-down links, built only once the checks feeding it are stable
4. Accept/dismiss feedback loop per flagged item, to tune sensitivity per company over time

---

## Module 11 — Validation & Calibration Methodology

- Run every check against real historical data from a company you know well; manually review every flag
- **Precision over recall** as the primary metric early — over-flagging kills trust in the whole tool
- **Synthetic injection**, since real fraud/error cases are rare in any single dataset: take a copy of real data and deliberately inject known anomalies (a duplicate payment, a post-close alteration, a structured split-payment sequence, a place-of-supply mismatch) to verify each check actually catches what it's designed for
- Maintain a running "known good / known bad" pattern library per module so threshold changes are regression-tested, not re-eyeballed each time

---

## Revised build order

1. **Module 1** (integrity, including post-close alteration) — no baseline needed, reuses AlterID work directly
2. **Module 2** (cash/bank) and **Module 6** (general hygiene) — no baseline needed
3. **Module 4** (GST) and **Module 5** (TDS, scoped to the no-metadata-dependency items first) — no baseline needed, high precision, strong "we understand this domain" story
4. **Module 3** (inventory analytics) — light baseline needed
5. **Module 7** (distributional/Benford/outliers, correctly segmented) — needs trailing history to be meaningful
6. **Module 8** (trend/ratio) — needs the most history
7. **Module 9**, with round-tripping deliberately last within it
8. **Module 10** (digest/agent layer) — only once upstream checks are stable
9. **Module 11** runs continuously throughout, not as a final step
