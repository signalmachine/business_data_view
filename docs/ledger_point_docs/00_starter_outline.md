# ledger_point — Starter Outline

**Status:** Scoping notes only — not an implementation plan. Positioning,
core design changes, and all open decisions (§1–§3, §7) are resolved.
§4–§6 lay out the feature/report landscape and priorities within it; §10
gives the effort/investment framework to apply while building. §9 is the
handoff point for the next (implementation-planning) session. Each area in
§4 should become its own detailed design doc before build starts.

---

## Contents

1. Positioning
2. Relationship to `business_data_view`
3. Core design changes — 3.1 Signed amounts · 3.2 Standard statement
   presentation · 3.3 Inventory as first-class
4. Feature areas to plan
5. Suggested build order
6. Reports & analytics carryover assessment — 6.1 Carry over · 6.2
   Correctness risks to resolve · 6.3 Not yet built, prioritize · 6.4 Not
   worth the effort
7. Decisions — 7.1 Resolved (7 items) · 7.2 Remaining open questions
8. Freeze / repo notes
9. Next steps for the implementation-planning session
10. Effort & investment priority — 10.1 Focus hardest · 10.2 Get it right,
    then move on · 10.3 Invest in craft · 10.4 Commoditized

---

## 1. Positioning

`ledger_point` is not "Tally mirror v2." It's a central location for a small
company's business data — Tally is the primary source system today because
that's what most target customers already run, but the product is the unified,
queryable, AI-augmented data layer on top, not a Tally clone. Concretely:

- Target user: small companies without dedicated IT or a large ERP, who need
  more than what Tally's own reports/UI give them.
- Reports and data model follow standard business/accounting presentation
  (see §3.2), not Tally's internal grouping conventions.
- Designed to eventually absorb non-Tally sources (bank feeds, e-commerce,
  payment processors) as first-class citizens, not bolted-on extras.
- Primarily a reporting, analytics, and insights product for executives and
  management sitting on read-only mirrored data — not a transactional/filing
  system. See §7.1 items 6 and 7 for how this bounds v1 scope.

## 2. Relationship to `business_data_view`

- `business_data_view` is frozen as a reference/rollback point: active
  development on it stops, and it's kept around to consult or roll back to
  if `ledger_point` goes wrong. No specific technical action is required
  to make this "official" — see §8 for what "frozen" does and doesn't
  mean here. It was built as an experimental app — many things in it were
  first attempts, not settled decisions.
- `ledger_point` is a fresh repo, not a long-lived branch — the scope of
  changes (signed amounts, schema restructuring, report model) touches too
  much of the stack for branch-and-merge to be worth it.
- What carries over largely as-is: Tally XML parsing approach, tenant
  isolation model (RLS + header validation), `apd`/`NUMERIC(28,10)` money
  handling, connector/server split, migration tooling, and the multi-source
  ingestion scaffold (`vouchers.data_source` enum spanning
  `tally`/`stripe`/`shopify`/`bank_feed`/`manual`, plus the
  `internal/multisource` synthetic-voucher pattern) — this is the existing
  foundation for future user-supplied/non-Tally data (§7.1 item 6), not
  something to invent fresh.
- What gets redesigned: ledger amount representation, report/statement
  classification model, inventory data model, frontend visual design.
- What's a known gap to fix, not carry forward as-is: CI. `business_data_view`
  documents CI quality gates (build, unit, integration, race, lint) in its
  developer guides, but no `.github/workflows` or equivalent exists — the
  gates are self-reported/manual only. Wire up real CI from the start in
  `ledger_point` rather than repeating this doc/reality gap.

## 3. Core design changes carried in from discussion

### 3.1 Signed amounts as canonical representation

- Store raw ingested facts, not re-derived ones: `magnitude` (`>= 0`, as
  Tally sends it) and `is_deemed_positive` (raw boolean from Tally's
  `ISDEEMEDPOSITIVE`, captured once at ingestion, never recomputed).
- Add `signed_amount` as a **generated column** derived from those two
  (`GENERATED ALWAYS AS ... STORED`) — this is what all report/analytics
  code queries against. Being generated means it can't drift out of sync
  with its inputs by construction.
- Drop the redundant `side` text enum from the current schema — it's a
  third representation of the same fact `is_deemed_positive` already
  captures.
- Double-entry check simplifies to `SUM(signed_amount) = 0` per voucher.
- Zero-amount lines are legal and must be retained (§7.1 item 5)
  — `is_deemed_positive` survives independent of magnitude, so there's no
  ambiguity at zero. Zero-value rows are filtered at display time only
  (existing `hideZero`-style pattern), never at ingestion/storage.

### 3.2 Standard statement presentation, not Tally grouping

- Tally's Primary Groups are user-customizable per company — there is no
  universal mapping to a standard chart-of-accounts classification.
- Needs a configurable per-tenant normalization layer: Tally group →
  standard classification (current/non-current assets & liabilities,
  income/expense categories, Schedule III-style presentation where
  relevant), with sensible defaults plus tenant-level override.
- This is the highest-risk, highest-value item in the whole rebuild — every
  report and every drill-through inherits whatever model this produces.
  Design it before building reports on top of it.

### 3.3 Inventory as first-class

- In `business_data_view`, inventory support was added late and patched
  repeatedly (godown constraints, stock-item closing balances arrived after
  the base schema). For `ledger_point`, inventory tables/migrations should
  exist from the start alongside vouchers/ledgers, not after.
- Expect Tally's inventory XML (stock items, godowns, batches, additional
  cost allocations) to have its own set of quirks distinct from voucher
  parsing — don't assume it's "vouchers plus one field."

## 4. Feature areas to plan (from stated goals + additions)

| Area | One-line scope | Notes |
|---|---|---|
| Postgres FTS + pgvector | Search over voucher narrations/comments | Build FTS first (cheap, no embedding infra); add vector search only once a concrete semantic-search use case exists. Hybrid (FTS + vector rerank) is the likely end state, not vector-only. Embedding provider/refresh strategy resolved — see §7.1 item 2. AI features (embeddings included) are opt-in per tenant. |
| Drill-through | Click any report line → underlying transactions | Must share filter-building logic with the summary report queries (§3.2 output), not bespoke SQL per report — that duplication is a likely cause of past trial-balance bugs. |
| Inventory data | Full stock item / godown / batch capture | See §3.3. |
| Maximal Tally data capture | Including voucher narrations, for AI agent use | Check data-residency/privacy implications before sending narrations to an external AI provider — Indian SMB narrations may contain PAN/GST/customer detail. |
| Modern UI (ERPNext-inspired) | Executive + management facing | Keep existing SvelteKit plumbing (typed API client, auth interceptors) — invest in visual/component layer and information density, not a framework switch, unless something concrete blocks Svelte. |
| Standard statement presentation | See §3.2 | |
| Bank reconciliation | Match `bank_feed` source vouchers against statements | Schema already anticipates a `bank_feed` data source; matching logic itself doesn't exist yet. High practical value. |
| Multi-company consolidation | Roll-up view across a business owner's Tally companies | Natural extension of existing multi-tenant `company_id` model. |
| Receivables/payables aging + follow-up | Turn bill-wise data into an active workflow | Bill allocation data already ingested today. |
| GST reconciliation (2A/2B vs. purchase register) | High-pain manual process for Indian SMBs today | Fits "standard business practice, not Tally mimicry." |
| Scheduled/pushed reporting | Email digest, since owners won't log in daily | Complements existing AI digest agent rather than being a new subsystem. |
| Change history on edited/deleted vouchers | Tally's own audit trail is weak | Relevant if positioning this as the trusted central record. Resolved as a lightweight append-only before/after snapshot keyed off `alter_id` changes, not full event sourcing — see §7.1 item 4. |
| Validation & diff harness | Automated per-report diff against live Tally screens, line-by-line not just totals | Doc-mandated to exist alongside foundational schema work (§6.3); its apparent absence in `business_data_view` plausibly explains the repeated trial-balance correction cycles (migrations 0009–0016). Build early, not as an afterthought. |
| Structural integrity checks | Orphan ledger/stock references, unbalanced vouchers, post-close alteration detection | Cheap, foundational — protects every report/analytic built on top. Post-close alteration detection specifically reuses existing AlterID watermarking work. See §6.3. |

See §6 below for a detailed report-by-report and check-by-check carryover assessment from `business_data_view`'s `docs/reports/` planning documents.

## 5. Suggested build order

1. Signed-amount model + statement normalization layer + inventory-first
   schema, **plus** the validation/diff harness and structural integrity
   checks (orphan refs, unbalanced vouchers, post-close alteration) —
   foundational, everything else depends on these, and the harness needs to
   exist before any statutory-adjacent computation is trusted (§6.2).
2. Maximal data capture (narrations, inventory detail).
3. Bills/payables ageing, bank reconciliation, aging/follow-up — these make
   the app actively useful, not just a viewer (§6.3).
4. FTS, then vector search.
5. Drill-through (needs the normalization layer from step 1 to be stable).
6. UI polish / modern frontend.

Rationale: don't build AI search or a polished UI on top of a data model
that's still being revised, and don't ship statutory/compliance numbers
without a harness that's actually checked them against real Tally output.

## 6. Reports & analytics — carryover assessment from `business_data_view`

Audited `docs/reports/Standard reports layer(Tier 1) -  Tally Application.md`
and `docs/reports/Analytics and compliance layer(Tier 2) - Tally Application.md`
(both in `business_data_view`) against what's actually implemented there
today (`cmd/server/main.go` route table, `internal/handler/analytics_compliance.go`,
`internal/handler/analytics_anomalies.go`). Those two documents remain the
exhaustive module-by-module syllabus; this section is the priority call on
top of them, not a replacement — re-read them in full when scoping the
detailed implementation plan for reporting/analytics.

### 6.1 Already implemented — carry over (re-platformed onto §3's model)

**Tier 1 (Standard Reports):** Trial Balance, P&L, Balance Sheet, Day Book,
Cash/Bank Books, Sales Register, Purchase Register, Ledger Vouchers,
Ledgers, Vouchers, Dashboard overview.

**Tier 2 (Analytics):** GST place-of-supply vs. tax-type mismatch, cash
statutory threshold (§40A(3)), TDS No-PAN violation, structured/split
payment detection, related-party proxy detection, same-day reversals,
Benford's Law first-digit check, AI digest/insights (carry the capability
forward, but add the per-tenant opt-in gating from §7.1 item 3 — not
confirmed whether `business_data_view` already gates this or runs it
unconditionally; check during the codebase review).

### 6.2 Correctness risk already shipped — resolve before carrying forward

- **`handleStatutoryAudit`** (`internal/handler/analytics_compliance.go:233`
  in `business_data_view`) computes actual CGST/SGST/IGST output-vs-ITC
  totals and TDS deposits from ledger `tax_subtype` tags and returns them
  as summary figures. This violates the Tier 2 doc's own boundary rule
  (Module 4: "stop at flag the inconsistency — never compute actual
  liability or return figures") and Tier 1 Module 8's rule that comparing
  against real filing figures makes something an out-of-scope recon
  product. It also depends on complete, correctly-set `tax_subtype`
  tagging on every ledger — a fragile per-tenant configuration assumption,
  same risk class as the group-hierarchy mapping problem in §3.2.
  **Resolved:** stays indicative-only hygiene flag for v1 (drop/relabel
  the computed liability totals) — see §7.1 item 7. Revisit only if a
  future, explicitly-scoped filing-grade product is deliberately chosen.
- **Benford's Law segmentation unverified** — the Tier 2 doc requires
  excluding "fixed/recurring" ledgers (rent, salary, EMI — these fail
  Benford by design and aren't anomalies) before running the check.
  Whether `analytics.benfords_law_check` actually implements that
  segmentation wasn't confirmed. Verify before carrying the check forward
  as-is; an unsegmented version is a false-positive generator.

### 6.3 Not yet built — high value, prioritize early

- **Bills Receivable/Payable ageing** (Tier 1 Module 4) — the single
  highest-value *missing* report for this target audience; bill-wise data
  is already ingested today, so this is mostly reporting work, not new
  ingestion.
- **Post-close alteration detection** (Tier 2 Module 1, item 8) — the
  doc's own highest-value item in that module ("reuses your existing
  AlterID/mirror expertise directly"). Cheap relative to its value since
  the watermarking infra already exists.
- **Unbalanced vouchers / orphan references** (Tier 2 Module 1, items 1 &
  4) — cheap data-hygiene checks; should exist before more analytics stack
  on top of the mirror.
- **Validation & diff harness** (Tier 1 Module 12) — the doc says to stand
  this up *alongside* Module 1, not at the end: a job that computes each
  report from the mirror and line-by-line diffs it against the equivalent
  live Tally screen, across multiple test dates. No evidence this existed
  in `business_data_view`. Its absence is a plausible root cause behind
  the repeated trial-balance correction cycles (migrations 0009–0016) —
  each fix was found by inspection/production use rather than an
  automated diff catching it once. Required before trusting anything in
  §6.2.

### 6.4 Not worth the effort — deprioritize or skip

- **Fund Flow Statement** — the Tier 1 doc itself flags this as legacy and
  rarely used in modern TallyPrime workflows; agree, skip or defer
  indefinitely.
- **Multi-currency/forex reports** — relevant to only a small subset of
  the "small company, no big IT" target market, and forex revaluation
  (rate-as-of-date selection, realized vs. unrealized gain/loss treatment)
  is a genuine correctness minefield for a niche payoff. Gate behind
  actual customer demand rather than building upfront.
- **Cost Centre / Cost Category reports** — valuable only to companies
  actively using Tally's cost-centre feature, a minority in the SMB
  segment. Build on request, not proactively.
- **Native replication of Tally's own GSTR-1/3B/TDS/e-Way/e-Invoice
  screens** (Tier 1 Module 8) — high effort to track Tally's own internal
  computation exactly, and that computation shifts with tax rule changes,
  for output that just re-shows what's already visible inside Tally.
  Also cuts against this project's own "don't mimic Tally" principle
  (§1, §3.2). Better ROI: keep Tier 2's hygiene checks flag-only, and
  treat real GSTR-2A/2B portal reconciliation as its own deliberate,
  later product decision — not a native-screen replica.
- **Native Bank Reconciliation** (Tier 1 Module 10, mirroring Tally's own
  BRS screen) — redundant once the real bank-feed reconciliation product
  (§4 table) exists; replicating Tally's own manually-marked, unreliable
  reconciliation state alongside a real one isn't worth the effort.
- **Circular/round-tripping pattern detection** (Tier 2 Module 9) — the
  doc's own hardest item in the module, needing graph-style traversal
  across parties/ledgers. Mostly an enterprise/AML-investigation concern,
  unlikely to be something this target customer needs surfaced.
  Deprioritize indefinitely rather than "build last within the module."
- **Resident/non-resident TDS misclassification, TDS-vs-TCS confusion**
  (Tier 2 Module 5, items 6–7) — narrow edge cases hitting a small
  fraction of companies (foreign vendors, specific goods categories).
  Defer until a customer actually needs it.
- **Stock valuation "matching configured costing method"** (Tier 1
  Module 5) — Tally supports several costing methods per stock item;
  matching all of them exactly is the same risk class as the
  trial-balance rework that already cost several correction cycles. Ship
  Stock Summary/Movement (simpler, position-based) first; treat valuation
  as a later, carefully-validated addition once the harness (§6.3) exists.

---

## 7. Decisions

### 7.1 Resolved

1. **Tally-group → standard-classification mapping mechanism** (the
   normalization layer from §3.2) — start with heuristic auto-mapping
   (sensible defaults inferred from common Tally group naming/hierarchy
   patterns), with manual per-tenant override available later. Don't require manual mapping at onboarding for v1 —
   that's friction most target customers won't get through. The override
   path needs to exist in the data model from the start even if the UI for
   it comes later, since retrofitting a tenant-override layer onto a
   heuristic-only design is more work than building it in from day one.

2. **Embedding model / vector infra for pgvector** — recommendation,
   since no existing preference was stated:
   - **Reuse Vertex AI as the embedding provider**, the same vendor already
     integrated for the Gemini-based digest agent in `business_data_view`
     (`internal/agent`). This avoids standing up a second AI vendor
     relationship, auth path, and billing/data-processing agreement just
     for embeddings — lowest-risk option by reuse, not by being weaker.
     Self-hosting an open-source embedding model was considered and
     rejected for v1: it adds real operational surface (inference hosting,
     sizing, model upgrades) for a feature that's opt-in and not yet
     load-bearing.
   - Pick Vertex's current standard text-embedding model at
     implementation time rather than pinning a specific model name in
     this scoping doc — offerings change, and this is a detail for the
     implementation plan, not the outline.
   - **Embed narration/free-text fields only**, not structured voucher
     data — structured fields are already directly queryable; embeddings
     exist specifically for unstructured text search.
   - **Re-embed incrementally, keyed off `alter_id`**, reusing the
     watermark infrastructure that already exists for sync: embed/re-embed
     only vouchers whose `alter_id` advanced since their last embedding,
     as an async batch step after each sync run — not synchronous with
     ingestion, not a full re-embed sweep.
   - **Gate embedding generation per tenant** on the same opt-in flag as
     other AI features (item 3 below) — tenants who haven't opted into AI
     features shouldn't have embedding jobs running against their data at
     all.
   - Start with a single embedding column and a standard pgvector index;
     no multi-model or embedding-versioning complexity in v1.

3. **Data residency / AI provider choice** — acceptable to send narration
   content to an external AI provider; AI-powered features (digest,
   insights, semantic search) are opt-in per customer, not on by default.
   Ties directly into item 2's per-tenant gating.

4. **Scope of "change history"** — recommendation, since none was stated:
   `business_data_view` currently has no history at all. Vouchers are
   keyed on `(company_id, voucher_guid)` and overwritten in place on
   re-sync; `alter_id` tracks that something changed, but the prior state
   is gone once overwritten. Full event sourcing (modeling every entity as
   an event stream) would be a large architectural commitment for a
   feature that isn't core to the product. Recommend a middle ground:
   a lightweight, **append-only before/after snapshot table**, populated
   automatically whenever the sync process detects an `alter_id` increase
   on a voucher that already exists in the mirror — one extra insert
   alongside the existing upsert path, not a schema-wide redesign. This is
   exactly what post-close alteration detection (§6.3) needs, and it's
   proportionate: enough to answer "what changed and when" without
   committing to event-sourcing the whole system.

5. **Zero-amount line display treatment** (§3.1) — agreed, no additional
   handling needed beyond the existing `hideZero` pattern; drill-through
   inherits the same toggle rather than needing its own logic.

6. **Non-goals for v1** — `ledger_point` stays strictly read-only with
   respect to Tally-sourced data; Tally remains the single source of truth
   for that data, with no edit/override path, ever. Limited manual data
   entry for non-Tally, user-supplied data is a real future direction —
   users should eventually be able to bring their own data and build
   reports/analytics on it — but it is explicitly **not** a v1 feature.
   The foundation for it should exist from the start rather than be
   retrofitted: `business_data_view` already has this seeded via the
   `vouchers.data_source` enum (`tally`/`stripe`/`shopify`/`bank_feed`/
   `manual`) and the `internal/multisource` synthetic-voucher pattern —
   carry that scaffold forward (§2) rather than designing a new mechanism
   later.

7. **Scope of computed GST/TDS statutory summaries** — stay indicative-only
   hygiene flags for v1, consistent with the product being primarily a
   reporting/analytics/insights tool for executives and management (§1),
   not a filing or compliance-computation system. Keep the option open for
   a future, deliberately-scoped filing-grade product, but that is a
   distinct decision to make later, not a v1 default to drift into.

### 7.2 Remaining open questions

None outstanding as of this update. Revisit this section if new questions
surface once detailed implementation planning starts on any of the areas
in §4.

## 8. Freeze / repo notes

"Frozen" here means simply: active development on `business_data_view`
stops, and it's kept around as a reference codebase — something to consult
or roll back to a working state if `ledger_point` goes wrong. It's not a
formal git procedure, and no specific technical action (tagging, cleaning
the working tree, etc.) is required to make it "official." The codebase
can stay in whatever state it's currently in.

- New repo name: `ledger_point`.
- `ledger_point` is a fresh repo, not a branch of `business_data_view`
  (§2) — that's the main structural implication of the freeze.
- If it's ever convenient to have a clean, taggable snapshot of
  `business_data_view` to point back to, that's a nice-to-have, not a
  prerequisite for anything in this document.

## 9. Next steps for the implementation-planning session

1. Extensively review `business_data_view`'s codebase against this
   document's decisions — not from scratch: use §2 (what carries over),
   §3 (core design changes), and §6 (report/analytics carryover
   assessment) as the lens. Confirm carryover items still hold once
   inspected in detail, and surface anything this outline missed.
2. Produce the detailed implementation plan, organized per the feature
   areas in §4, informed by that review — this outline defines *what* and
   *why*; the implementation plan defines *how*, in what order within
   each area, and with what concrete schema/API/UI design.
3. If the review surfaces a genuinely new open question, add it to §7.2
   rather than deciding it silently — this document is the record of
   what's been deliberately decided and why.

## 10. Effort & investment priority — where focus actually pays off

Synthesizes two things into one framework: which areas need close human
review/verification (**rigor** — AI-generated code can look correct while
being subtly wrong, and mistakes here are costly or invisible until much
later), and which areas decide whether the product is actually good and
different from Tally (**differentiation** — where design/product judgment
and iteration time pay off). These are independent axes: an area can need
heavy rigor with zero differentiation value, or the reverse. Use this to
decide where to slow down and where to just ship a competent, standard
implementation.

### 10.1 Focus hardest here — high rigor AND high differentiation

Get these right *and* invest real design/product time in them — they're
both correctness-critical and the actual reason a customer would choose
this over Tally or a spreadsheet.

- **Tally-group → standard-classification normalization engine** (§3.2) —
  correctness-critical (every report inherits it) and its output
  (statements that read like real financial statements instead of Tally's
  internal jargon) is a direct, felt differentiator.
- **AI-powered insights, anomaly & pattern analytics** (Benford, structured
  payments, same-day reversals, GST/TDS hygiene, the AI digest) — the core
  of the "AI-augmented" promise and something Tally doesn't offer at all,
  but also the area most likely to actively damage trust if it's noisy
  (unsegmented Benford, ungated round-number flags — §6.2, §6.4).
  Excellence here is a moat; mediocrity here is worse than not shipping it.

### 10.2 Get it right, then leave it alone — high rigor, low differentiation

Necessary hygiene factors: a bug here can sink the product, but polishing
beyond "correct" doesn't win anyone over. Verify carefully, ship
competently, don't over-invest design time.

- Money arithmetic (`apd` precision, condition-flag checks on every
  operation).
- Multi-tenant isolation / RLS / auth boundaries.
- Migrations touching constraints, triggers, or backfills on populated
  tables.
- Tally XML parsing fidelity.
- The signed-amount schema (§3.1) and the underlying correctness of report
  totals (trial balance/P&L/balance sheet engine, validation/diff harness
  — §6.3).
- Statutory computation scope discipline — keeping GST/TDS summaries
  indicative-only (§7.1 item 7). This is a boundary to enforce, not a
  feature to polish.

### 10.3 Invest in craft here — lower rigor, high differentiation

Correctness risk is comparatively contained (mistakes tend to be visible
and reversible, not silent data corruption), but execution quality here is
what customers actually feel and talk about.

- Modern, executive-facing UI/UX — the most visible differentiator in an
  actual demo; Tally's own UI is dated and bookkeeper-oriented.
- Drill-through / interactive report exploration (assuming the underlying
  totals are already correct per §10.2) — the difference between a report
  and a tool people open daily.
- Active workflows built on top of passive data: receivables/payables
  ageing + follow-up, real bank reconciliation, GST 2A/2B portal
  reconciliation. This is what turns "a nicer viewer of my Tally data"
  into "a tool that does something for me."
- Multi-company / cross-source consolidation views — the structural moat
  behind "central location of business data" (§1); no single source
  system can offer this on its own.
- Presentation/writing quality of the AI digest and scheduled reports —
  distinct from the correctness of what feeds them (§10.1/§10.2); a
  technically-correct digest that reads badly still fails its purpose.

### 10.4 Commoditized — execute competently, move on

Solved problems. Necessary to not lose a deal, irrelevant to winning one.
Don't spend differentiation-level effort here.

- CRUD handlers, REST wiring, standard auth flows (login, session
  handling).
- Migration tooling mechanics (the up/down pattern itself, as opposed to
  the correctness of any individual migration's content — that's §10.2).
- The existence of standard reports/registers as a baseline (Trial
  Balance, Day Book, Sales/Purchase Register, etc.) — necessary, but "we
  have a trial balance" isn't a reason anyone switches to this product.
- Native replication of Tally's own statutory screens — already excluded
  from scope (§6.4) precisely because mimicking an existing screen is, by
  definition, zero differentiation.
