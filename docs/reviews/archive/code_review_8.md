# Code based reviews - Issues that need to be fixed

## 🔴 Critical — likely needs code fixes, not just doc updates

### Issue 1: Silent auto-balancing of imbalanced vouchers (`voucher.go`, `IngestVoucher`)

**Problem:** After `ValidateDoubleEntry` runs (and is skipped entirely for cancelled vouchers), `IngestVoucher` independently recomputes debit/credit totals, silently drops lines that fail decimal parsing (no error returned), and — if the sums don't match — fabricates a synthetic "Party Account"/"Suspense Account" line to force balance to zero. This is logged with `log.Printf` only, not surfaced in the API response or `rejected[]`.
**Why it matters:** Contradicts Doc 04's own strict directives on error handling; means the mirror can contain ledger lines that never existed in Tally; actively undermines trial-balance reconciliation since real imbalances get papered over instead of surfaced.
**Recommended fix:**

- Remove the silent-skip on decimal parse failure — treat any unparseable line amount as a hard ingestion failure (add to `rejected[]`, same as the pre-check).
- Remove the auto-balancing fabrication, or if suspense-account balancing is an intentional accounting convention you want, make it explicit: return it as a flagged/audited event (e.g., write to `voucher_alteration_log` or a new `voucher_balance_warnings` table), surface it in the API response, and document it clearly in Doc 04.
- Apply `ValidateDoubleEntry` (or equivalent) to cancelled vouchers too, or explicitly document why cancelled vouchers are exempt.

### Issue 2: Dangerous fallback in `PostCompanies` owner resolution

**Problem:** If both the tenant-context lookup and the authenticated user ID fail to resolve an owner, the code falls back to `SELECT id FROM tally.users ORDER BY created_at ASC LIMIT 1` — binding a newly discovered company to the platform's very first user account.
**Why it matters:** Directly threatens the multi-tenant isolation guarantee in Doc 06 §1. In a broken/edge-case auth state, a company could get silently attached to an unrelated tenant.
**Recommended fix:** Fail closed — return `401`/`500` if no owner can be resolved through legitimate means (authenticated context or existing company mapping). Never fall back to "the oldest user in the system."

---

## 🟠 High — real functional gaps, not yet fully implemented

### Issue 3: Tombstone sweep only covers vouchers, never masters

**Problem:** `store.ReconcileTombstones` supports `voucher`, `ledger`, `stock_item`, `group`, `godown`, but the connector's `syncTombstones` in `main.go` only ever builds/posts a payload for `"voucher"`.
**Why it matters:** Deleted ledgers, stock items, groups, and godowns in Tally are never detected or soft-deleted in the mirror — a real, silent data-divergence gap.
**Recommended fix:** Extend `runSyncCycle` to call an equivalent tombstone check for each master type (likely needs a TDL "active GUIDs" query per type, similar to what's built for vouchers), or explicitly scope down Doc 05 §6 to say "voucher-only" if masters are intentionally out of scope for now.

### Issue 4: Tombstone sweep only checks the current fiscal year

**Problem:** `syncTombstones` computes only the current FY date range; `ReconcileTombstones` scopes its comparison to that one `fiscal_year`. Vouchers deleted from prior years in Tally are never re-checked after their initial sync.
**Why it matters:** Undermines your stated objective of periodic, ongoing deleted-voucher reconciliation — "periodic" currently only means "current year, every cycle," not "all historical data, on a schedule."
**Recommended fix:** Either (a) confirm this is an acceptable/intentional assumption ("older fiscal years are closed books in Tally and effectively immutable") and document it explicitly, or (b) add a slower-cadence job that cycles through all fiscal years since `books_begin_from` for tombstone verification.

### Issue 5: `ReconcileService` (trial balance / monthly reconciliation) is dead code

**Problem:** Confirmed via your note — `ReconcileMonth` is only exercised by tests, not wired into `cmd/server`, `cmd/tally_connector`, or `cmd/admin`. It also computes monthly movement totals, not cumulative trial-balance closing balances, and has no per-ledger drill-down. It also masks missing Tally data as "match" via a silent fallback (`if tallyDebitStr == "" { tallyDebitStr = localDebitStr }`).
**Why it matters:** This is the component your core objective most depends on (TB comparison → per-ledger drill-down → trigger deleted-voucher reconciliation), and currently none of that pipeline exists in a callable form.
**Recommended fix:** This needs actual design/build work, not just a doc fix:

1. Build a TDL query to extract Tally's real trial balance (ledger closing balances), similar to the Company Discovery example in Doc 05 §3.1.
2. Compare aggregate debit/credit totals first; only drill into per-ledger comparison on mismatch.
3. On confirmed mismatch, programmatically trigger the tombstone/deleted-voucher sweep (currently these are two disconnected mechanisms).
4. Add a scheduler (cron-like job or admin-triggered endpoint) to run this periodically, independent of sync cycles.
5. Fix the silent fallback — missing/unavailable Tally data should produce an "unverified" status, not a false "matched" result.
6. Add the missing `POST /api/v1/admin/reconcile` (or similar) endpoint once wired in.

### Issue 6: `sync_runs` audit trail is incomplete

**Problem:** Only `PostVouchers` and `PostTombstones` write to `tally.sync_runs`. Master entity syncs (`PostLedgers`, `PostGroups`, `PostStockItems`, `PostGodowns`) never log a run at all. `run_type = 'backfill'` and `'master'` are defined in the schema but never written anywhere — `PostVouchers` hardcodes `'incremental'` unconditionally.
**Why it matters:** Breaks the audit trail (`GET /api/v1/admin/sync-runs`) for master-entity syncs; makes it impossible to distinguish a company's first full backfill from routine syncs in the audit log, even though the schema supports it.
**Recommended fix:** Either extend the four master-entity handlers to log `sync_runs` rows (`run_type = 'master'`), or explicitly document that only voucher/tombstone operations are audited today. If distinguishing first-sync from incremental in the audit log has value to you operationally (e.g., for support/debugging), it's cheap to add: check if `GetCursor` returned `0`/no-row before the sync started, and log `'backfill'` vs `'incremental'` accordingly — no architectural change needed, just a conditional at the point `sync_runs` is inserted.

---

## 🟡 Medium — documentation/schema-code drift, no immediate functional risk

### Issue 7: `tally.company_access` table likely unused

Schema (Doc 03 §4.1) defines a multi-user-per-company grant table with roles, but every authorization code path shown so far (`PostCompanies`, `ConnectorAuthMiddleware` per Doc 06) checks `owner_user_id` only — single-owner model. Needs a grep to confirm it's genuinely dead schema; if so, either implement it or remove/mark it as reserved-for-future in Doc 03.

### Issue 8: API route drift between docs and your own file list

Doc 07 documents `POST /api/v1/vouchers` (no `/batch` suffix); your file summary called it "PostVouchers (POST /api/v1/vouchers/batch)." The connector code (`postVoucherBatch`) confirms the real route is `/api/v1/vouchers` — **Doc 07 is correct, your file-list description had the typo.** Worth a one-line correction in your internal notes, no code issue.

### Issue 9: `GetSyncRuns` undocumented as unfiltered/unpaginated

Doc 07 shows no query params for `GET /api/v1/admin/sync-runs`, but the underlying table is indexed for per-company, time-ordered access — implying it's expected to be queried that way. Haven't seen the handler yet to confirm whether filtering exists in code but is undocumented, or is genuinely missing.

### Issue 10: Full-text search + pg_vector — known gap, not yet built

Per your note — flagging as a roadmap item, not a bug. Will matter for schema design (e.g., `tsvector` generated columns on `narration` fields, `pgvector` extension, embedding storage/generation pipeline, search API endpoint) whenever you're ready to scope it.

---

## ✅ Non-issues (flagged only so you don't spend time on them)

- The `reports.trial_balance` view's `LEFT JOIN` + filter-in-`ON` pattern (Doc 08 §1.1) is correct SQL, not a bug — just worth a code comment so a future contributor doesn't "fix" it into a `WHERE` clause and break it.
- Your incremental-sync mental model (single watermark mechanism naturally handles first-sync-as-full-sync) is correct and matches the implementation in `cursor.go`.

Reviewing `multisource.go` against Doc 04's rules turned up something genuinely good, and then a significant structural gap that connects three different files. Let me walk through both.

## ✅ Positive finding: this file follows the Doc 04 decimal rules correctly

Every parse in this file consistently checks `err != nil || cond.Any()` and returns a hard error on failure — no silent skips, no swallowed conditions. This is a clean contrast to Issue 1 (`IngestVoucher`'s silent line-skipping and auto-balancing). Worth calling out explicitly in the docs as the _correct_ reference pattern — pointing future contributors at `multisource.go` rather than `voucher.go` for "how to handle `apd` parsing" would help prevent Issue 1 from being copied elsewhere.

## 🔴 New Critical Finding: multisource-sourced ledgers are invisible to financial reports

This is the most important thing I found in this file, and it only becomes visible by cross-referencing `multisource.go`, `voucher.go`, and Doc 08's SQL.

**The chain of reasoning:**

1. `multisource.go` builds voucher lines referencing synthetic ledgers like `"Stripe Clearing Account"`, `"Sales - Stripe Online Revenue"`, `"Shopify Payments Clearing"`, `"Shipping Income"`, `"Sales Tax Payable"` — each with a GUID generated via `store.ResolveUUID(dataSource, ledgerName)`.
2. Nowhere in `multisource.go`, and nowhere in `IngestVoucher` (`voucher.go`), is there a call to `store.IngestLedger` to actually create a **ledger master record** for these synthetic ledgers in `tally.ledgers`. `IngestVoucher` only ever inserts into `tally.voucher_lines` — it never creates the corresponding `tally.ledgers` row.
3. `reports.trial_balance` (Doc 08 §1.1) is built with `FROM tally.ledgers l LEFT JOIN tally.voucher_lines vl ON ...` — it starts from **ledgers**, not from voucher lines.

**The consequence:** any `voucher_lines` row whose `ledger_guid` doesn't correspond to a row in `tally.ledgers` is structurally invisible to the trial balance view (and by extension P&L and balance sheet, which both build on the same ledger-first pattern per Doc 08 §1.2–1.3). Since nothing ever registers "Stripe Clearing Account" or "Shopify Payments Clearing" as a ledger master, **every Stripe, Shopify, and bank-feed voucher's financial impact would be silently excluded from Trial Balance, P&L, and Balance Sheet reports**, even though the vouchers and their lines are correctly stored in the database and would pass the double-entry balance trigger.

This isn't just a multisource-specific bug either — it's a general risk: _any_ Tally-sourced voucher line whose `ledger_guid` doesn't match an existing `tally.ledgers` row (e.g., a ledger created in Tally after the last master sync, or the synthetic "Suspense Account"/"Party Account" lines fabricated by Issue 1's auto-balancing) would have the same problem — present in `voucher_lines`, invisible in every statutory report.

**Recommended fix — pick one:**

- **(a)** Before/during voucher ingestion, if a line's `ledger_guid` doesn't exist in `tally.ledgers`, auto-create a minimal ledger master row (name, parent group placeholder like "Suspense" or "Multisource Ledgers", `data_source` matching the voucher's). This keeps reports self-consistent automatically.
- **(b)** Have each `multisource.go` builder function (or a wrapper around it) explicitly call `store.IngestLedger` for its fixed set of synthetic ledgers before/alongside voucher ingestion — this is more predictable since the synthetic ledger set per integration is small and known (e.g., Stripe always needs exactly "Stripe Clearing Account" + "Sales - Stripe Online Revenue").
- **(c)** At minimum, change the reporting views to build from `voucher_lines` (or a `UNION` of ledgers and any orphan `ledger_guid`s found in `voucher_lines`) rather than assuming every referenced ledger has a master row — this is a safety net regardless of (a)/(b).

I'd lean toward (b) for multisource (explicit, small, controllable set) combined with (c) as a defensive backstop for the general case, since (c) also protects against Issue 1's fabricated suspense lines being silently dropped from reports.

## 🟠 New Finding: voucher `Metadata` is captured in the DTO but never persisted

`multisource.go` populates a rich `Metadata` map on every voucher (`external_id`, `source_event`, `gateway`, timestamps) — clearly intended to preserve provenance for non-Tally data. `tally.vouchers.metadata JSONB` exists in the schema (Doc 03 §4.4) specifically for this. But `IngestVoucher`'s `INSERT`/`ON CONFLICT DO UPDATE` column list in `voucher.go` never references `v.Metadata` or a `metadata` column at all. **This data is silently dropped on every ingest.** Easy fix: add `metadata` to the insert/update column list and pass `v.Metadata` (marshaled to JSON) as a parameter.

## 🟡 Minor: dataSource-scoped `ResolveUUID` can create duplicate concept-ledgers across sources

`BuildBankFeedVoucher` falls back to `partyLedgerName = "Suspense Account"` and calls `store.ResolveUUID("bank_feed", "Suspense Account")`. Separately, Issue 1's auto-balancing in `IngestVoucher` creates a `"Suspense Account"` line using whatever `dataSource` the voucher carries (typically `"tally"`). Since `ResolveUUID` hashes `dataSource + ":" + rawID`, these produce **two different GUIDs** for what a human reading the reports would think is the same "Suspense Account" concept — one under the `bank_feed` namespace, one under `tally`. Not urgent, but worth a one-line convention note (e.g., "cross-source shared placeholder ledgers should use a fixed namespace like `system`, not the originating `dataSource`") if you want suspense/clearing balances to consolidate cleanly in reports.

## 🟡 Minor: Doc 04's documented "Stripe Cents" conversion step isn't in this file

Doc 04 §4.2 documents converting Stripe's integer cents to a decimal string via `fmt.Sprintf("%d.%02d", cents/100, ...)` _before_ calling `apd.NewFromString`. `BuildStripeChargeVoucher` here takes `grossAmtStr string` directly — it assumes the caller already did that conversion. That's not wrong, just means the actual cents-to-decimal conversion logic lives in a webhook handler I haven't seen yet (probably `internal/handler` or wherever Stripe webhooks land). Worth confirming that file exists and does this correctly, since it's the one place in the whole pipeline where an integer→decimal-string conversion bug could introduce real rounding errors before `apd` ever sees the value.

---

**Updated consolidated list** — adding to the running tally from before:

| #   | Severity    | Finding                                                                                                               | File(s)                                      |
| --- | ----------- | --------------------------------------------------------------------------------------------------------------------- | -------------------------------------------- |
| 11  | 🔴 Critical | Multisource (and potentially any) ledgers never registered as masters → invisible in Trial Balance/P&L/Balance Sheet  | `multisource.go`, `voucher.go`, Doc 08 views |
| 12  | 🟠 High     | `voucher.Metadata` captured in DTO but never persisted to DB                                                          | `voucher.go` (`IngestVoucher`)               |
| 13  | 🟡 Minor    | Cross-source "Suspense Account" gets different GUIDs depending on originating `dataSource`                            | `voucher.go`, `multisource.go`               |
| 14  | 🟡 Minor    | Stripe cents→decimal conversion (Doc 04 §4.2) not visible in this file — need to confirm the caller does it correctly | webhook handler (not yet reviewed)           |

Reviewing `ledger.go` against the ingestion path confirms Issue #11 definitively, and surfaces a few more inconsistencies worth flagging.

## Confirms Issue 11: no code path anywhere creates ledger masters automatically

`IngestLedger` exists only as a standalone function, called only from `PostLedgers` (the `/api/v1/masters/ledgers` handler). Nothing in `voucher.go`'s `IngestVoucher`, nothing in `multisource.go`, and nothing here in `ledger.go` itself calls it as a side effect of voucher ingestion. This closes the loop: **there is genuinely no automatic ledger-master creation anywhere in the pipeline.** Any voucher line referencing a `ledger_guid` that hasn't been separately posted through `PostLedgers` will silently be excluded from Trial Balance/P&L/Balance Sheet, exactly as I described in Issue 11. Fix recommendation stands as written (options a/b/c from the previous message).

## 🟠 New: inconsistent "always overwrite" behavior for non-Tally data sources across master types

Look at `IngestLedger`'s `WHERE` clause:

```sql
WHERE (EXCLUDED.data_source = 'tally' AND EXCLUDED.alter_id > tally.ledgers.alter_id)
   OR (EXCLUDED.data_source != 'tally')
```

This deliberately bypasses the `alter_id` monotonicity check for non-Tally sources (Stripe/Shopify/bank-feed ledgers don't carry a meaningful `AlterID`, so "always allow update" makes sense) — matching the identical pattern already seen in `voucher.go`'s `IngestVoucher`.

But `IngestStockItem`, `IngestGroup`, and `IngestGodown` in this same file **don't have this bypass**:

```sql
WHERE EXCLUDED.alter_id > tally.stock_items.alter_id   -- no data_source exception
WHERE EXCLUDED.alter_id > tally.groups.alter_id         -- no data_source exception
WHERE EXCLUDED.alter_id > tally.godowns.alter_id         -- no data_source exception
```

If a non-Tally source ever needs to create/update a stock item, group, or godown (plausible for a richer Shopify integration tracking inventory, for instance), and it doesn't set a meaningfully incrementing `AlterID` (most likely `0` or unset, matching Tally's own default), the very first insert would succeed, but **any subsequent update to that same record would silently no-op** — `EXCLUDED.alter_id > existing.alter_id` would be `0 > 0`, false, forever. This is a latent inconsistency: three of four master-entity ingest functions in the same file handle the "non-Tally source" case differently from the fourth. Worth aligning all four to the same pattern (either all get the `data_source != 'tally'` bypass, or none do and multisource is expected to pass real incrementing alter_ids).

## 🟡 New: `IngestGroup`/`IngestGodown` GUID collision risk on empty `TallyGUID`

`IngestLedger` has a defensive fallback chain: `TallyGUID` → `ExternalID` → `Name` → (only then call `ResolveUUID`). This guards against calling `ResolveUUID(dataSource, "")` when the ID is missing.

`IngestGroup` and `IngestGodown` skip this entirely:

```go
groupGUID := ResolveUUID(dataSource, g.TallyGUID)   // no fallback if empty
godownGUID := ResolveUUID(dataSource, godown.TallyGUID)  // no fallback if empty
```

If `TallyGUID` is ever empty for either type (e.g., a malformed/legacy Tally record, or a future non-Tally group), `ResolveUUID(dataSource, "")` produces the _same_ deterministic UUID for every such record within that `dataSource` — meaning multiple distinct groups/godowns would collide onto a single database row, each overwriting the last. Low risk today since normal Tally exports should always populate `GUID`, but it's an inconsistency with the more defensive pattern already established in `IngestLedger` in the same file, and cheap to fix by matching that fallback chain.

## 🟡 New: silent fallback to unparsed value in `IngestStockItem`

```go
dec, cond, err := apd.NewFromString(parts[0])
if err == nil && !cond.Any() {
    opBal = dec.String()
} else {
    log.Printf("[Stock Item Warning] Failed to parse opening balance '%s' for item %s: %v", ...)
    opBal = parts[0]   // <- uses the raw, unparsed, possibly non-numeric fragment anyway
}
```

This is the same anti-pattern flagged in Issue 1 and explicitly prohibited by Doc 04 §3.1 ("Prohibition of Conditional Skips") — on parse failure, it logs a warning but proceeds to use the raw string as if it were valid, rather than returning an error. Since `opening_balance`/`opening_value` are `NUMERIC(28,10)` columns (Doc 03 §4.3), if `parts[0]` isn't actually numeric (e.g., a stray unit label that didn't get split out correctly), this will fail at the `db.Exec` call with a Postgres type error — but that's an accidental safety net, not an intentional one, and the failure mode is a confusing DB-level error instead of a clear, early, contextual Go error. Recommend: return an error immediately instead of falling through, matching the pattern used correctly throughout `multisource.go`.

## ✅ Confirmed correct: master "revival" on re-sync (`is_deleted = FALSE, deleted_at = NULL`)

All four `ON CONFLICT DO UPDATE` clauses reset `is_deleted`/`deleted_at` on every successful update. This is correct and important: if a ledger was soft-deleted by a tombstone sweep but later reappears in a subsequent Tally export (e.g., a previous false-positive tombstone, or the user un-deleted it in Tally), the record correctly comes back to life rather than staying permanently tombstoned. Worth a one-line comment in the code noting this is intentional, for the same "future contributor might 'fix' it" reason as the `LEFT JOIN` pattern in Doc 08.

---

**Updated running list:**

| #   | Severity       | Finding                                                                                                                                                                                                                                   | File(s)                   |
| --- | -------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------- |
| 15  | 🟠 High        | `IngestLedger` never called automatically during voucher ingestion — confirms Issue 11 has no existing workaround anywhere                                                                                                                | `ledger.go`, `voucher.go` |
| 16  | 🟠 Medium-High | Inconsistent non-Tally `data_source` override across `IngestLedger`/`IngestVoucher` (has bypass) vs `IngestStockItem`/`IngestGroup`/`IngestGodown` (no bypass) — future non-Tally masters could silently stop updating after first insert | `ledger.go`               |
| 17  | 🟡 Minor       | `IngestGroup`/`IngestGodown` lack `IngestLedger`'s defensive ID-fallback chain — empty `TallyGUID` risks GUID collision across records                                                                                                    | `ledger.go`               |
| 18  | 🟡 Minor       | `IngestStockItem` falls through to using an unparsed/invalid decimal string on parse failure instead of erroring — violates Doc 04 §3.1                                                                                                   | `ledger.go`               |

That's all four store/ingestion files I have. At this point I have a fairly complete picture of the sync/ingestion pipeline. Natural next steps, your call:

1. **`internal/handler` reports/analytics files** (Trial Balance, P&L, Balance Sheet, anomaly views) — to verify the SQL views actually behave as documented and check for the same kind of gaps.
2. **The Stripe/Shopify webhook handler** — to close out the open cents-conversion question from Issue 14.
3. **`internal/auth`** (`connector_auth.go`, `jwt_auth.go`) — to properly verify the `company_access` question (Issue 7) and the `PostCompanies` owner-fallback risk (Issue 2) against the real middleware logic.
4. Stop here and let you take this batch to your team/backlog before generating more findings.

This batch surfaced a lot — including a recurring anti-pattern showing up for a third time, and one very concrete bug. Let me go through it.

## 🔴 Critical

### Finding A: Monetary values converted to `float64` in Trial Balance / P&L / Balance Sheet API responses

`trialBalanceNodeDTO`, `pnlSectionItemDTO`, and `bsItemDTO` all use `float64` fields, and the handlers explicitly call `.Float64()` on parsed `apd.Decimal` values before serializing. This directly violates:

- Doc 04 §1: "Binary floating-point data types... are strictly prohibited anywhere in the codebase for monetary figures."
- Doc 07 §1: "All monetary values and quantities are transmitted as unquoted or quoted exact string decimals... to avoid float precision loss during JSON parsing."

And it's inconsistent _within this same file_ — `DashboardOverview`, `GetLedgers`, and `GetVouchers` all correctly keep amounts as `apd.Decimal`/strings via `.Text('f')`. Only `TrialBalance`, `PnL`, and `BalanceSheet` violate the rule. This is the exact kind of precision loss Doc 04 §1 was written to prevent — for large aggregations across many ledgers this can produce visibly wrong totals in the reports your users trust most.
**Fix:** Change all three DTOs' amount fields to `string`, populate via `apd.Decimal.Text('f')` like the other three handlers already do.

### Finding B: `GetLedgers` sets `closing_balance = opening_balance` — a literal bug

```go
item.OpeningBalance = opDec.Text('f')
item.ClosingBalance = opDec.Text('f')   // <- same value, no movement applied
```

The query only selects `opening_balance` from `tally.ledgers` — it never touches `reports.trial_balance`. So `GET /api/v1/reports/ledgers` (Doc 07 §4.3) returns a `closing_balance` that's always identical to `opening_balance`, for every ledger with any transaction history at all. This is wrong for any ledger that isn't brand new.
**Fix:** Join against `reports.trial_balance` (or replicate its closing-balance computation) to get the real closing balance.

### Finding C: GST Tax Mismatch anomaly view is very likely non-functional in production

Tracing this one across three files: `analytics.gst_tax_mismatch`'s `party_states` CTE compares `l.state` (party) against `c.state` (company). But in `main.go`, the connector's `tallyLedgerXML` struct that parses Tally's ledger XML has no `State` field at all, and the `tallywire.LedgerEntry{}` built from it never sets `State`. `IngestLedger` inserts `l.State` as-is with no fallback/derivation. **The result: `party_state` is always empty string for every ledger synced through the normal Tally pipeline.**

Consequence: `ps.party_state = ps.company_state` is essentially always false (empty ≠ actual state), so `ps.party_state != ps.company_state` is essentially always true — meaning the view will flag CGST/SGST-tagged vouchers as "applied on an interstate transaction" for nearly every party, regardless of whether that's actually true. This is a systemic false-positive generator on one of your 7 compliance checks, and it directly undermines the "compliance reports" objective.
**Fix:** Add `STATE` (or whatever the correct Tally TDL field name is, likely `LEDSTATENAME`) to the ledger TDL fetch list and to `tallyLedgerXML`/`tallywire.LedgerEntry`, and pass it through in `main.go`'s ledger mapping.

## 🟠 High

### Finding D: `AIDigest` silently fabricates a "no issues found" response on failure or missing config — third instance of a recurring anti-pattern

```go
if cfg.Project == "" {
    ...
    json.NewEncoder(w).Encode(map[string]string{
        "digest": "### Audit Summary\n\n- **Status:** All accounting invariants balanced.\n..."
    })
    return
}
```

This canned "all clear" text is returned — with a `200 OK` — whenever Vertex AI isn't configured, agent construction fails, or `ag.Run()` errors. It's not even conditioned on the real anomaly data; it's a static string. For a feature whose entire purpose is surfacing compliance risk, silently telling the user "no high-risk flags" when the system actually failed to check is a serious silent-failure design flaw.

This is the **third** occurrence of the same anti-pattern flagged earlier: `reconcile.go`'s fallback treats missing Tally data as "matched," `IngestVoucher` silently drops unparseable lines and fabricates a balancing entry, and now `AIDigest` fabricates a clean bill of health on failure. Worth raising as a systemic pattern to address across the codebase, not three unrelated bugs — likely worth a team convention: _failures in verification/compliance code paths must surface as errors or explicitly-flagged degraded states, never as fabricated "OK" results._
**Fix:** Return an explicit error status or a `"status": "unavailable"` field distinct from a real digest; never emit boilerplate that impersonates a genuine clean audit result.

### Finding E: `PnL` handler's Go-side fallback bucketing can mislabel revenue as an expense

The SQL view already computes correctly-signed `net_amount` for six known primary groups. But the Go handler re-buckets by string-matching `primary_group` again, and for anything that doesn't match (including a `is_revenue = TRUE` group with a nonstandard name — which the view's `OR gh.is_revenue = TRUE` clause explicitly allows through), it falls to:

```go
default:
    if amt >= 0 { salesRev... } else { indirectExp... }
```

But for a nonstandard-but-revenue group, the SQL view computes `net_amount` using the _debit-based_ formula (since only the three known income group names get the credit-based formula) — meaning a normal-balance revenue ledger would likely produce a _negative_ `net_amount` here, which this fallback would then classify as an expense. **A legitimately revenue-generating ledger could show up as an expense line in your P&L**, for any chart of accounts that doesn't use Tally's exact standard group names.
**Fix:** Either trust the SQL view's `primary_group` classification directly instead of re-matching strings in Go, or make the SQL view emit its own category label per row so the Go layer never has to guess.

## 🟠 Medium

### Finding F: Trial Balance response is flat, not a tree, despite the shape suggesting otherwise

`trialBalanceNodeDTO` has `Children []trialBalanceNodeDTO` and `IsLedger bool`, and Doc 07 §4.3 calls this a "tree report." But the handler only queries `reports.trial_balance` (one row per ledger) and never populates `Children` or groups by `parent_group` into a hierarchy — `IsLedger` is always `true`. Either the tree structure is planned-but-unbuilt (update the docs to say "flat, sorted by parent group" for now) or it's a real gap if a hierarchical drill-down was expected by the frontend (Doc 09 §3.2 implies `nodes` might have nested structure).

### Finding G: Balance Sheet doesn't verify its own core invariant, and merges liabilities with equity

Doc 08 §1.3 states the view ensures "total assets equals total liabilities and equity" — but nothing in `BalanceSheet()` checks that. It also has only two buckets (assets / liabilities), silently folding equity/capital accounts into "liabilities" with no distinction, and forces every amount through `math.Abs()`, which would hide something like an overdrawn bank account (abnormal negative asset balance) by displaying it as a normal positive number.
**Fix:** Add an explicit equity/capital bucket (there's already a `primary_group` you could match on, e.g. "Capital Account"/"Reserves & Surplus"), and add a response field or log warning when `assets ≠ liabilities + equity` so imbalances are visible rather than silently absorbed by `abs()`.

## 🟡 Minor

### Finding H: Inconsistent auth guard pattern across handlers

`TrialBalance`, `PnL`, `BalanceSheet`, and `Anomalies` do:

```go
userID, _ := r.Context().Value(auth.UserIDKey).(uuid.UUID)   // ignores ok
```

while `DashboardOverview`, `GetLedgers`, `GetVouchers` do:

```go
userID, ok := ...
if !ok || userID == uuid.Nil { http.Error(w, "Unauthorized", ...); return }
```

The first group relies entirely on `store.ValidateUserCompanyAccess` correctly rejecting `uuid.Nil` — probably fine if that function is written defensively, but it's an inconsistent pattern across otherwise-identical handlers in the same file, and worth standardizing regardless of whether it's exploitable today.

### Finding I: Dashboard's anomaly count only covers 3 of 7 categories

```sql
(SELECT COUNT(*) FROM analytics.gst_tax_mismatch ...) +
(SELECT COUNT(*) FROM analytics.cash_threshold_violations ...) +
(SELECT COUNT(*) FROM analytics.tds_no_pan_violations ...)
```

`structured_payments`, `related_party_proxies`, `same_day_reversals`, and `benfords_law_check` are excluded from the dashboard's headline `anomalies_count`, even though `Anomalies()` covers all 7. The dashboard could show "2 anomalies" while the full anomalies page shows 15. Worth deciding if this is intentional ("dashboard shows only high-severity categories") — if so, document it; if not, include all 7.

## ✅ Resolves Issue 7 (partially) — needs one more file to confirm

The existence and use of `store.ValidateUserCompanyAccess(ctx, pool, userID, companyID)` in _every_ report handler strongly suggests `tally.company_access` **is** actually wired into authorization — just for the reporting/JWT side, not the connector-ingestion side (which Doc 06 confirms uses `owner_user_id` directly). I'd retract my earlier "likely dead schema" guess pending seeing that function — could you share it (probably in `internal/store`, maybe `access.go` or similar)? It would also help resolve whether it correctly rejects `uuid.Nil`, which matters for Finding H above.

## ✅ Positive findings (no action needed)

- `multisource.go`'s `apd` error handling remains the best-practice reference pattern in the codebase — worth pointing new contributors at it.
- The `0002`/`0003` migration `.down.sql` files correctly drop views in reverse dependency order.
- `reports.balance_sheet` and `reports.pnl`'s SQL-level partitioning (via `is_revenue` and category matching) is a sound, complementary split — the bug is only in the Go-side re-interpretation of it (Finding E/G), not the SQL itself.

---

**Updated running list additions:** #19 (float64 in reports), #20 (GetLedgers closing_balance bug), #21 (GST mismatch view non-functional), #22 (AIDigest silent fabrication — 3rd instance of pattern), #23 (PnL fallback misclassification risk), #24 (TB tree vs flat), #25 (Balance Sheet invariant unchecked / equity merged), #26 (auth guard inconsistency), #27 (dashboard undercounts anomalies).

# Consolidated Review Summary — `business_data_view` (Tally Mirror Application)

**Files reviewed so far:** 9 developer guides (Docs 01–09), plus source: `reconcile.go`, `cursor.go`, connector `main.go`, `ingestion.go`, `voucher.go`, `multisource.go`, `ledger.go`, `reports.go`, `analytics.go`, migrations `0002`/`0003`.

**Not yet reviewed:** `internal/auth` (`connector_auth.go`, `jwt_auth.go`), `store.ValidateUserCompanyAccess`, Stripe/Shopify webhook handlers, `internal/agent`, frontend code, REPL code, `0001`/`0004`–`0006` migrations.

---

## 🔴 Critical — needs code fixes, prioritize these

| #   | Finding                                                                                                                                                                                                                                                                                                                                                                                                                                                   | Location                                                          | Fix                                                                                                                                                                                                                 |
| --- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 1   | **Silent auto-balancing of imbalanced vouchers.** `IngestVoucher` skips validation for cancelled vouchers, silently drops lines that fail `apd` parsing (no error), and fabricates a synthetic "Party Account"/"Suspense Account" line to force balance — only logged, not surfaced in API or rejected list. Undermines trial-balance reconciliation by erasing the very discrepancies it should detect.                                                  | `voucher.go`                                                      | Reject imbalanced/malformed vouchers into `rejected[]` instead of fabricating lines; if suspense-balancing is intentional, make it explicit, audited, and documented.                                               |
| 2   | **Dangerous owner-resolution fallback.** If auth context and company lookup both fail, `PostCompanies` falls back to the platform's _first-ever created user_ as the owner of a newly discovered company. Threatens the core multi-tenant isolation guarantee.                                                                                                                                                                                            | `ingestion.go` (`PostCompanies`)                                  | Fail closed (401/500) instead of falling back to an arbitrary account.                                                                                                                                              |
| 3   | **Ledger masters never auto-created.** No code path (voucher ingestion, multisource builders, or `ledger.go`) ever calls `IngestLedger` automatically. Any `voucher_lines.ledger_guid` without a matching `tally.ledgers` row is **silently excluded** from Trial Balance, P&L, and Balance Sheet (all built `FROM tally.ledgers`). Confirmed to affect all Stripe/Shopify/bank-feed vouchers, and any Tally voucher referencing a not-yet-synced ledger. | `multisource.go`, `voucher.go`, `ledger.go`, Doc 08 views         | (a) Auto-create minimal ledger master on first reference, or (b) explicitly `IngestLedger` the fixed synthetic ledger set per integration, and/or (c) make reporting views defensive against orphan `ledger_guid`s. |
| 4   | **Monetary values converted to `float64` in report API responses**, violating Doc 04's own "zero floats" rule and Doc 07's "exact string decimals" rule. Inconsistent with `DashboardOverview`/`GetLedgers`/`GetVouchers` in the _same file_, which correctly use decimal strings.                                                                                                                                                                        | `reports.go` (`TrialBalance`, `PnL`, `BalanceSheet`)              | Change DTOs to `string` amounts via `apd.Decimal.Text('f')`, matching the other three handlers.                                                                                                                     |
| 5   | **`GetLedgers` sets `closing_balance = opening_balance`** for every ledger — a literal bug, not just a design gap. Query never touches `reports.trial_balance` or any movement data.                                                                                                                                                                                                                                                                      | `reports.go` (`GetLedgers`)                                       | Join against `reports.trial_balance` for the real closing balance.                                                                                                                                                  |
| 6   | **GST Tax Mismatch view is likely non-functional in production.** `analytics.gst_tax_mismatch` depends on `tally.ledgers.state`, but the connector never parses/sends a Tally ledger's state field at all (`tallyLedgerXML` has no `State` field). Party state is always empty, causing near-universal false positives on interstate/intrastate tax mismatch detection.                                                                                   | `main.go` (connector), `ledger.go`, `0002_reporting_views.up.sql` | Add the Tally TDL state field (likely `LEDSTATENAME`) to the ledger fetch, DTO, and ingest path.                                                                                                                    |

---

## 🟠 High — real gaps, fix soon

| #   | Finding                                                                                                                                                                                                                                                                                                                                                                                                                                                                     | Location                                                  |
| --- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | --------------------------------------------------------- |
| 7   | **Trial balance reconciliation pipeline doesn't exist end-to-end.** `ReconcileService.ReconcileMonth` is dead code (tests only), computes _monthly movement_ totals rather than cumulative TB closing balances, has no per-ledger drill-down, has no link to triggering the tombstone sweep on mismatch, and has no scheduler. Also has a silent fallback that treats missing Tally data as "matched" (see #12). This is the component your core objective depends on most. | `reconcile.go`, Doc 08                                    |
| 8   | **Tombstone sweep covers vouchers only**, never ledgers/groups/stock items/godowns, despite `store.ReconcileTombstones` supporting all five types and Doc 05 §6 documenting it as multi-entity.                                                                                                                                                                                                                                                                             | `main.go` (`syncTombstones`)                              |
| 9   | **Tombstone sweep only ever checks the current fiscal year.** Vouchers deleted from prior years in Tally are never re-verified after initial sync — undermines the "periodic" deleted-voucher reconciliation objective.                                                                                                                                                                                                                                                     | `main.go`, `voucher.go` (`ReconcileTombstones`)           |
| 10  | **`sync_runs` audit trail is incomplete.** Only `PostVouchers`/`PostTombstones` log runs; master-entity syncs (`PostLedgers`/`PostGroups`/`PostStockItems`/`PostGodowns`) never do. `run_type` values `'backfill'` and `'master'` are defined in schema but never written — `PostVouchers` hardcodes `'incremental'` always.                                                                                                                                                | `ingestion.go`                                            |
| 11  | **Inconsistent non-Tally `data_source` override across master ingest functions.** `IngestLedger` (and `IngestVoucher`) bypass the `alter_id` monotonicity check for non-Tally sources; `IngestStockItem`/`IngestGroup`/`IngestGodown` don't. A non-Tally stock item/group/godown with a static `alter_id` would silently stop updating after its first insert.                                                                                                              | `ledger.go`                                               |
| 12  | **Recurring anti-pattern: failures in verification paths silently present as "success."** Three separate instances: (a) `reconcile.go` treats missing Tally data as a balance match; (b) `IngestVoucher` fabricates a balancing line instead of erroring; (c) `AIDigest` returns a static "all balanced, no risk flags" response — with `200 OK` — whenever Vertex AI is unconfigured or fails. Worth a team-wide convention, not three unrelated bugs.                     | `reconcile.go`, `voucher.go`, `analytics.go` (`AIDigest`) |
| 13  | **`voucher.Metadata` captured in DTO but never persisted.** Multisource builders populate rich provenance metadata (`external_id`, `gateway`, etc.); `tally.vouchers.metadata JSONB` exists for this; `IngestVoucher`'s INSERT/UPDATE never references it. Silently dropped on every ingest.                                                                                                                                                                                | `voucher.go`, `multisource.go`                            |
| 14  | **`PnL` handler's Go-side fallback bucketing can misclassify revenue as an expense** for any chart-of-accounts group that doesn't match Tally's exact standard names, due to a sign mismatch between the SQL view's classification and the Go fallback's `amt >= 0` heuristic.                                                                                                                                                                                              | `reports.go` (`PnL`)                                      |

---

## 🟡 Medium — design/consistency issues worth deciding on deliberately

| #   | Finding                                                                                                                                                                                                                                                                     | Location                           |
| --- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ---------------------------------- |
| 15  | `tally.company_access` (multi-user grants) — now believed likely **in use** via `store.ValidateUserCompanyAccess` (used consistently across all report handlers), contradicting earlier suspicion it was dead schema. **Not yet confirmed** — need to see that function.    | Doc 03, Doc 06, `reports.go`       |
| 16  | API doc/code drift: Doc 07 correctly documents `POST /api/v1/vouchers` (confirmed via `postVoucherBatch` in connector code); this was just a typo in an earlier internal file-list description, not a real bug.                                                             | Doc 07                             |
| 17  | `GetSyncRuns` documented with no filtering/pagination params despite the underlying table being indexed for per-company/time-ordered queries — handler not yet reviewed to confirm whether filtering exists in code.                                                        | Doc 07                             |
| 18  | No admin/scheduled endpoint exists to trigger reconciliation, ties back to #7.                                                                                                                                                                                              | Doc 07                             |
| 19  | `IngestGroup`/`IngestGodown` lack `IngestLedger`'s defensive ID-fallback chain (TallyGUID → ExternalID → Name) — empty `TallyGUID` risks GUID collisions across distinct records.                                                                                           | `ledger.go`                        |
| 20  | `IngestStockItem` falls through to using a raw unparsed string on decimal parse failure (logs a warning but proceeds) — same anti-pattern family as #12, lower severity since it will likely fail loudly at the DB layer instead of silently succeeding.                    | `ledger.go`                        |
| 21  | Cross-source "Suspense Account" gets different GUIDs depending on originating `dataSource` (`bank_feed` vs `tally`) since `ResolveUUID` namespaces by data source — fragments what should be one consolidated ledger.                                                       | `voucher.go`, `multisource.go`     |
| 22  | Trial Balance API response DTO has `Children`/`IsLedger` fields suggesting a tree structure, but the handler only returns a flat, ledger-only list — either update docs or build the hierarchy.                                                                             | `reports.go`, Doc 07               |
| 23  | Balance Sheet handler doesn't verify or surface the assets = liabilities + equity invariant Doc 08 claims; also merges equity/capital into "liabilities" with no distinction, and `math.Abs()`-forces all balances, which could mask an abnormal (overdrawn) asset balance. | `reports.go` (`BalanceSheet`)      |
| 24  | Dashboard's `anomalies_count` only sums 3 of the 7 anomaly categories that `Anomalies()` covers — likely fine if intentional (headline = high severity only) but undocumented either way.                                                                                   | `reports.go` (`DashboardOverview`) |
| 25  | Inconsistent auth-guard pattern: some handlers check `ok` from the context type-assertion and reject `uuid.Nil` explicitly; others (`TrialBalance`/`PnL`/`BalanceSheet`/`Anomalies`) ignore `ok` and rely entirely on `ValidateUserCompanyAccess` to catch it.              | `reports.go`, `analytics.go`       |
| 26  | Stripe cents→decimal-string conversion (Doc 04 §4.2) isn't visible in `multisource.go` — presumably lives in a webhook handler not yet reviewed.                                                                                                                            | Not yet reviewed                   |
| 27  | First-sync vs. incremental sync doesn't need a code-level distinction (confirmed correct architecture) — but fiscal-year-scoped backfill mechanics (`sync_run_fiscal_years`, `fiscal_year_sync_state`) are defined in schema but never explained or shown in code yet.      | Doc 03, Doc 05                     |

---

## ⚪ Known/acknowledged gaps (not bugs — roadmap items)

- **Full-text search + pg_vector**: confirmed by you as a known, not-yet-built gap. No `pgvector` extension, no `tsvector` columns/indexes, no embedding pipeline, no search API endpoint exist anywhere in the reviewed schema or docs.

## ✅ Verified correct / non-issues (no action needed)

- Incremental sync design (`GetCursor`/`SetCursor`, watermark-based, naturally unifies first-sync and incremental sync) — matches your intended architecture correctly.
- `reports.trial_balance`'s `LEFT JOIN` + filter-in-`ON` pattern is correct SQL (not a bug) — just worth a code comment against future "fixes."
- Master-entity `is_deleted = FALSE, deleted_at = NULL` revival logic on re-sync in `ledger.go` — correct and important behavior, also worth a comment.
- `multisource.go`'s `apd` decimal error handling is a clean, correct reference implementation of Doc 04's rules — the best example in the codebase, worth pointing other contributors to it.
- `0002`/`0003` migration `.down.sql` scripts correctly drop views in reverse dependency order.

This pair of files resolves some open questions and raises a genuinely serious new one. Let me go through it.

## 🔴 Critical — new finding, and it directly confirms Issue 2 is live in practice

### Finding J: The `PostCompanies` owner-fallback bug (Issue 2) is very likely reachable via a normal, undocumented code path — not just a rare edge case

Tracing the actual values that reach `PostCompanies`:

- `ConnectorAuthMiddleware` sets `ctx[UserIDKey] = usrUUID`, where `usrUUID` comes from `tally.connector_credentials.user_id`. That column is **nullable** (Doc 03 §4.1: `user_id UUID NULLABLE`).
- `ctx[CompanyIDKey] = targetCompID`, which is `uuid.Nil` whenever a connector credential is in the documented **"pre-discovery" state** — i.e., `company_id IS NULL`, exactly the normal state of a brand-new connector key before its first company discovery run (Doc 05 §3.2, Doc 06 §2.2).

Now look at Doc 07 §4.2's documented response for `POST /api/v1/admin/credentials`:

```json
{
  "status": "success",
  "key_hash": "...",
  "company_id": "...",
  "api_key": "<plaintext_hex>"
}
```

**There's no `user_id` in either the documented request or response for credential creation.** That strongly suggests the admin credential-creation endpoint may not set `user_id` at all when issuing a new key.

Put these together: **a brand-new connector credential — created exactly as documented in Doc 01 §2.2 — is very plausibly created with `user_id = NULL` and always starts with `company_id = NULL`.** The very first `POST /api/v1/masters/companies` call from that connector (Doc 01 §2.4, step "Auto-Binding") would then hit `PostCompanies` with `tenantCompanyID = uuid.Nil` AND `userID = uuid.Nil` simultaneously — which is exactly the condition that triggers the "fall back to the platform's first-ever-created user" bug I flagged earlier.

**This means the bug isn't a rare failure mode — it may be the default behavior on every fresh connector's first company discovery**, unless something I haven't seen (the `cmd/admin`/credential-creation handler itself) explicitly sets `user_id` at creation time in a way that contradicts what Doc 07 documents.

**I need to see the credential-creation handler** (likely `POST /api/v1/admin/credentials` in `internal/handler`, possibly `admin.go`) to confirm or rule this out definitively — this is now the single highest-priority file to check next.

## 🔴 New Critical: No visible role/admin check on admin endpoints

`JWTAuthMiddleware` validates only that the JWT is well-formed and signed correctly — it extracts `UserID` and injects it into context. There is **no role or admin-flag check anywhere in this file.** If the router simply wraps admin routes (`POST /api/v1/admin/users`, `POST /api/v1/admin/credentials`, `GET /api/v1/admin/sync-runs`, `GET /api/v1/admin/health`) with `JWTAuthMiddleware` alone and nothing else, then **any authenticated user — including a regular customer created via Doc 01 §4.4 — could call admin endpoints**, including creating new user accounts or minting connector API keys for arbitrary companies.

I can't confirm this is actually exploitable without seeing the router/mux setup (where middleware chains are assembled), but nothing in the two auth files shown provides role-based access control at all — `tally.users` (Doc 03 §4.1) doesn't even have a `role`/`is_admin` column. This needs to be checked against the router file before I'd call it confirmed, but it's important enough to flag now rather than wait.

## 🟠 High: Cached connector credentials don't re-check revocation or expiry for up to 60 seconds

```go
if itemVal, ok := keyCache.Load(hashedKey); ok {
    item := itemVal.(keyCacheItem)
    if time.Now().Before(item.expiry) {
        // uses cached companyID/userID directly — never rechecks is_active or expires_at
```

The cache only checks its own 60-second TTL, not the underlying credential's real `is_active` flag or `expires_at` timestamp. If an admin revokes a compromised connector key, that key remains fully functional for up to 60 seconds afterward for any request already served from cache. 60 seconds is a short window, but for a security-sensitive revocation path it's worth being explicit about in Doc 06 (which currently doesn't mention caching or revocation latency at all) — or shortening/removing the cache TTL bypass for the specific case of a credential going from active→inactive mid-cache-window, if that's a meaningful threat in your deployment model.

## 🟡 Medium: `allowDevAnonymous` / `allowDemoMode` interact ambiguously with `ValidateUserCompanyAccess`

Both dev-anonymous and demo modes inject `UserIDKey = uuid.Nil` into context. Every report handler reviewed earlier (`TrialBalance`, `PnL`, `BalanceSheet`, `Anomalies`, `DashboardOverview`, `GetLedgers`, `GetVouchers`) then calls `store.ValidateUserCompanyAccess(ctx, pool, userID, companyID)` with that `uuid.Nil`. Whether demo mode actually _works_ (i.e., whether `ValidateUserCompanyAccess` has special-case logic to grant read access when `userID == uuid.Nil`) is unknown without seeing that function — if it doesn't special-case this, demo mode as documented in Doc 06 §2.1 ("`ALLOW_DEMO_MODE`... Unauthenticated visitors can view real active company reports") would be silently broken (every report call would 403). This is the same function I need for Issue 15/25 anyway — one file answers three open questions.

## ✅ Resolves earlier open item: `company_access` is confirmed NOT used in connector/JWT auth paths

Both files match Doc 06 exactly: `resolveCompanyID`'s SQL checks `owner_user_id = $2` directly, with zero reference to `tally.company_access`. This confirms the connector-auth path is single-owner as documented. Whether `company_access` is used _anywhere_ still hinges entirely on `ValidateUserCompanyAccess`, which remains the one missing piece across three now-converging questions (Issue 15, demo mode, and the `uuid.Nil` guard question).

## ✅ Positive: credential expiry and event logging are handled correctly on the cache-miss path

`LogCredentialEvent` correctly distinguishes `"first_connected"` vs `"authenticated"` vs `"expired"`, and the `expires_at` check happens before caching. This is solid, deliberate design — no notes.

---

**Updated running list additions:**

| #   | Severity    | Finding                                                                                                                                                                                                      |
| --- | ----------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| 28  | 🔴 Critical | `PostCompanies` owner-fallback (#2) is very plausibly the **default** first-sync path for a brand-new connector credential, not a rare edge case — pending confirmation from the credential-creation handler |
| 29  | 🔴 Critical | No visible role/admin authorization check anywhere in the auth layer — any authenticated user might be able to call admin endpoints, pending router confirmation                                             |
| 30  | 🟠 High     | Cached connector credentials don't re-check `is_active`/`expires_at` for up to 60s after a cache hit — revocation isn't immediate                                                                            |
| 31  | 🟡 Medium   | Demo mode (`ALLOW_DEMO_MODE`) and dev-anonymous mode both depend entirely on unseen `ValidateUserCompanyAccess` behavior for `uuid.Nil` — may be silently non-functional                                     |

Good — this batch answers most of the open questions, and your new point about demo/no-login access turns out to be extremely relevant to what I just found in `AdminSyncRuns` and `ValidateUserCompanyAccess`. Let me address that first since it's urgent, then update the earlier findings.

## 🔴 Your new point: the demo/no-login feature exists, but as implemented it cannot safely do what you need

You're right to be worried. Here's exactly what's in the code today, in `tenant.go`:

```go
func ValidateUserCompanyAccess(ctx context.Context, db DBTX, userID, companyID uuid.UUID) (bool, error) {
	if userID == uuid.Nil {
		if os.Getenv("ALLOW_DEV_ANONYMOUS") == "true" || os.Getenv("ALLOW_DEMO_MODE") == "true" {
			return true, nil   // <- grants access to ANY companyID, unconditionally
		}
		return false, nil
	}
	...
}
```

**The mechanism is real, but it's all-or-nothing.** When `ALLOW_DEMO_MODE=true`, an anonymous visitor gets read access to **every company in the entire database** — there's no per-company allowlist, no `is_demo`/`is_public` flag on `tally.companies` (I checked Doc 03's schema — no such column exists), and nothing in this function scopes `companyID` down to a curated demo set.

This is confirmed and made worse by `AdminSyncRuns` (`admin.go`):

```go
if userID != uuid.Nil {
    // query only owned companies
} else {
    cRows, err := pool.Query(ctx, `SELECT company_id FROM tally.companies WHERE is_deleted = FALSE`)
    // ^ ALL companies, system-wide, with zero filtering
}
```

An anonymous demo visitor hitting the sync-runs admin endpoint would see sync history for **every tenant on the platform**, not just your intended demo companies. `AdminHealthExtended` similarly aggregates across all companies with no scoping.

**So: this was very likely a deliberate feature (as you remember), but as it exists in this snapshot it's actually dangerous to turn on in a real multi-tenant deployment** — it wasn't "removed" so much as it looks like the per-company demo scoping was either never built or was lost. Turning `ALLOW_DEMO_MODE=true` today, in a database that also holds real paying customers' data, would expose all of it to anonymous visitors. If this is meant to run **only** on a dedicated demo deployment with a database containing exclusively demo data, it's technically safe by isolation-of-environment — but that's fragile (one shared `DATABASE_URL` misconfiguration away from a real leak) and doesn't match "a few companies" from a pool that might include real tenants.

**Recommended fix — this needs actual schema + code work, not just a flag:**

1. Add a scoping mechanism: either `tally.companies.is_demo_visible BOOLEAN DEFAULT FALSE`, or a separate small allowlist table (`tally.demo_companies(company_id)`).
2. Change `ValidateUserCompanyAccess`'s demo branch to check that specific `companyID` against that allowlist, not return blanket `true`.
3. Fix `AdminSyncRuns`/`AdminHealthExtended`'s anonymous-user branch to use the same scoped list instead of "all companies, no filter."
4. Confirm the read-only enforcement (currently: demo mode only bypasses auth for `GET`/`HEAD`/`OPTIONS` in `JWTAuthMiddleware`) still holds — that part looks correctly designed, method-based read-only gating is sound, it's just the _scope_ of readable companies that's broken.

This is now a top-priority item given your production plans — happy to help design the allowlist schema/migration and the corrected `ValidateUserCompanyAccess` logic whenever you're ready.

---

## Updates to earlier findings

### Finding J / Issue 28 — downgraded, but not eliminated, and I now know the likely real cause

Good news: tracing both credential-issuance paths (`PostAdminCredentials` in `admin.go`, and `handleCreateConnectorKey` in the `cmd/admin` CLI) shows `user_id` is **always populated** on new credential creation — either from the authenticated admin's JWT (`HTTP` path, which requires `userID != uuid.Nil` to even reach the handler) or from a resolved owner lookup (CLI path). So a **freshly issued** credential should never have `user_id = NULL`, which lowers the odds that Finding 28 is "the default first-sync path" as I worried.

However — **Doc 03's migration list has `0006_credential_user_id.up.sql`, titled "Link user_id in connector credentials."** That strongly implies **credentials created before that migration existed without a `user_id` column being populated at all** (likely pre-0006 rows have `user_id = NULL` unless a backfill was included in that migration, which I haven't seen). If any such pre-migration credential is still active in a real deployment, it would hit exactly the dangerous fallback in `PostCompanies` I flagged earlier. **Downgraded from "critical, likely default path" to "critical, but scoped to legacy/pre-0006 credentials."** Worth checking whether `0006_credential_user_id.up.sql` included a backfill `UPDATE`, and worth fixing the `PostCompanies` fallback regardless, since "fail open to the oldest user" is the wrong behavior even for a rare edge case.

### Finding 29 (admin authorization) — confirmed, not hypothetical

`PostAdminCredentials` and `PostAdminCreateUser` both check only `userID != uuid.Nil` — no role or admin-flag check. Since `tally.users` has no `role`/`is_admin` column anywhere in the schema (Doc 03 §4.1), **there is currently no way to distinguish a platform admin from a regular customer at the data model level.** Concretely, this means: **any authenticated user (e.g., a normal customer created via Doc 01 §4.4's "onboard additional customers" flow) can call `POST /api/v1/admin/users` and create arbitrary new user accounts**, and can call `POST /api/v1/admin/credentials` to mint connector keys (scoped to companies they have access to, which is at least properly checked via `ValidateUserCompanyAccess` when `company_id` is explicitly passed — that part is fine).

The `PostAdminCreateUser` gap is the more serious one since it has no company-scoping check at all — it's a bare "any logged-in user can create accounts" endpoint. **Recommended fix:** add a `role`/`is_platform_admin` column to `tally.users`, and gate `PostAdminCreateUser` (and ideally `AdminHealthExtended`, which currently has no auth check in the handler body at all — depends entirely on router-level middleware) behind it.

### Issue 15 (`company_access` usage) — confirmed resolved: it's actively used

```sql
SELECT EXISTS (
    SELECT 1 FROM tally.companies WHERE company_id = $1 AND owner_user_id = $2
    UNION
    SELECT 1 FROM tally.company_access WHERE company_id = $1 AND user_id = $2
)
```

This confirms `tally.company_access` is live and correctly consulted for multi-user company access in the reporting/JWT path — my earlier "likely dead schema" suspicion (Part 2 of the review) was wrong. Good design, no action needed here.

### Finding 31 (demo mode function behavior) — confirmed, see the critical section above

---

## New finding from `admin.go`

### Finding K: `AdminSyncRuns`'s status mapping silently discards the real `failed`/`running`/`guard_tripped` distinction

```go
switch strings.ToLower(rawStatus) {
case "committed", "completed": sr.Status = "Completed"
case "failed": sr.Status = "Failed"
default: sr.Status = "No Changes"   // <- "running", "reconciling", "guard_tripped" all collapse here
```

A sync run that's currently `running` (in progress) and one that hit `guard_tripped` (a serious guard-rail failure, per Doc 03 §4.2's CHECK constraint) both display identically as "No Changes" to an admin viewing this endpoint — indistinguishable from a genuinely uneventful sync. For an operational audit trail, conflating "still running" with "tripped a safety guard" is a real observability gap. Minor severity, but worth a quick fix — pass through the real status or map `guard_tripped` to its own visible label.

---

## Updated running list additions

| #   | Severity                           | Finding                                                                                                                                                                                                   |
| --- | ---------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 32  | 🔴 Critical                        | Demo/anonymous read-only mode grants access to **all** companies system-wide, not a curated demo subset — no schema mechanism exists to scope it. Directly blocks your stated production deployment plan. |
| 29  | 🔴 Critical (confirmed)            | No role/admin authorization model exists at all — any authenticated user can create new user accounts via `PostAdminCreateUser`.                                                                          |
| 28  | 🟠 High (downgraded from Critical) | `PostCompanies` owner-fallback bug is real but likely only reachable via legacy pre-migration-0006 credentials with `user_id = NULL`, not fresh credentials.                                              |
| 33  | 🟡 Minor                           | `AdminSyncRuns` collapses `running`/`reconciling`/`guard_tripped` statuses into an indistinguishable "No Changes" label.                                                                                  |

## ✅ Resolved

- Issue 15 (`company_access` usage) — confirmed live and correctly used.
- Finding 31 (demo mode mechanics) — confirmed to exist and function as a global switch, but scoped incorrectly per Finding 32.

Here's the schema change, the corrected logic, and then a full wrap-up since this closes out the series.

## 1. Schema change — migration `0007_demo_company_scoping`

I'm going with a simple boolean flag on `tally.companies` rather than a separate allowlist table. Reasoning: a separate table (`tally.demo_companies`) is more "correct" in a purist relational sense, but for a flag that's just "is this company visible to anonymous demo visitors, yes/no," a column is simpler to reason about, query, index, and toggle from the admin UI later — and it avoids an extra join on every demo read. If you ever need per-visitor demo scoping (e.g. different demo sets for different marketing campaigns) a join table would earn its keep, but that's not what you described.

**`migrations/0007_demo_company_scoping.up.sql`**

```sql
-- Adds explicit opt-in scoping for anonymous/demo read-only access.
-- A company is visible to unauthenticated demo visitors ONLY if this is TRUE.
-- Default FALSE ensures no existing or newly-synced tenant company is
-- accidentally exposed when ALLOW_DEMO_MODE is turned on.
ALTER TABLE tally.companies
    ADD COLUMN is_demo_visible BOOLEAN NOT NULL DEFAULT FALSE;

-- Partial index: demo-mode queries only ever filter on this flag being TRUE,
-- so a partial index keeps it small and fast regardless of tenant count.
CREATE INDEX idx_companies_demo_visible
    ON tally.companies (company_id)
    WHERE is_demo_visible = TRUE AND NOT is_deleted;
```

**`migrations/0007_demo_company_scoping.down.sql`**

```sql
DROP INDEX IF EXISTS tally.idx_companies_demo_visible;
ALTER TABLE tally.companies DROP COLUMN IF EXISTS is_demo_visible;
```

To actually mark specific companies as demo-visible, you'd run something like this once per demo company (manually, or via a small admin CLI subcommand if you want it repeatable — happy to sketch that too when you're ready):

```sql
UPDATE tally.companies SET is_demo_visible = TRUE WHERE company_id = '<uuid>';
```

## 2. Corrected `ValidateUserCompanyAccess` (`internal/store/tenant.go`)

The key change: the anonymous-bypass branch now checks the _specific_ `companyID` being requested against `is_demo_visible`, instead of returning a blanket `true`.

```go
// ValidateUserCompanyAccess checks if a user has authorized access to a company.
//
// Anonymous access (userID == uuid.Nil) is granted ONLY when:
//   - ALLOW_DEV_ANONYMOUS=true (local development — grants access to any company), OR
//   - ALLOW_DEMO_MODE=true AND the specific company has been explicitly
//     marked demo-visible (tally.companies.is_demo_visible = TRUE).
//
// This ensures turning on demo mode never exposes real tenant data —
// only companies an admin has deliberately opted in.
func ValidateUserCompanyAccess(ctx context.Context, db DBTX, userID, companyID uuid.UUID) (bool, error) {
	if userID == uuid.Nil {
		if os.Getenv("ALLOW_DEV_ANONYMOUS") == "true" {
			log.Printf("[SECURITY WARNING] Anonymous dev bypass active for company %s", companyID)
			return true, nil
		}
		if os.Getenv("ALLOW_DEMO_MODE") == "true" {
			var demoVisible bool
			err := db.QueryRow(ctx, `
				SELECT is_demo_visible FROM tally.companies
				WHERE company_id = $1 AND NOT is_deleted
			`, companyID).Scan(&demoVisible)
			if err != nil {
				if errors.Is(err, pgx.ErrNoRows) {
					return false, nil
				}
				return false, err
			}
			return demoVisible, nil
		}
		return false, nil
	}
	var exists bool
	err := db.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM tally.companies WHERE company_id = $1 AND owner_user_id = $2
			UNION
			SELECT 1 FROM tally.company_access WHERE company_id = $1 AND user_id = $2
		)
	`, companyID, userID).Scan(&exists)
	return exists, err
}
```

(Needs `"errors"` and `pgx` already imported in that file — `pgx` is already there for `pgx.Tx`, just add the `errors` import if not already present.)

This alone fixes every report handler (`TrialBalance`, `PnL`, `BalanceSheet`, `Anomalies`, `DashboardOverview`, `GetLedgers`, `GetVouchers`) automatically, since they all funnel through this one function — that's the payoff of the original design being centralized here, even though the logic itself was wrong.

## 3. Corrected `AdminSyncRuns` and `AdminHealthExtended` (`internal/handler/admin.go`)

These two bypass `ValidateUserCompanyAccess` entirely and query `tally.companies` directly, so they need their own explicit fix — same principle, applied locally:

```go
func AdminSyncRuns(pool *pgxpool.Pool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		type syncRunDTO struct {
			ID                string `json:"id"`
			Timestamp         string `json:"timestamp"`
			CompanyName       string `json:"company_name"`
			VouchersProcessed int64  `json:"vouchers_processed"`
			MastersProcessed  int64  `json:"masters_processed"`
			Status            string `json:"status"`
		}

		userID, _ := r.Context().Value(auth.UserIDKey).(uuid.UUID)

		var compIDs []uuid.UUID
		var rows pgx.Rows
		var err error
		if userID != uuid.Nil {
			rows, err = pool.Query(r.Context(),
				`SELECT company_id FROM tally.companies WHERE owner_user_id = $1 AND is_deleted = FALSE`, userID)
		} else if os.Getenv("ALLOW_DEMO_MODE") == "true" {
			// Anonymous demo visitor: only companies explicitly opted into demo visibility.
			rows, err = pool.Query(r.Context(),
				`SELECT company_id FROM tally.companies WHERE is_demo_visible = TRUE AND is_deleted = FALSE`)
		} else {
			// No authenticated user and demo mode is off — no companies, not "all companies".
			rows = nil
		}
		if rows != nil && err == nil {
			defer rows.Close()
			for rows.Next() {
				var cid uuid.UUID
				if err := rows.Scan(&cid); err == nil {
					compIDs = append(compIDs, cid)
				}
			}
		}

		// ... rest of the function is unchanged from here (the per-company sync_runs loop) ...
	}
}
```

```go
func AdminHealthExtended(pool *pgxpool.Pool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID, _ := r.Context().Value(auth.UserIDKey).(uuid.UUID)
		if userID == uuid.Nil {
			// Admin health is an operational/internal endpoint — anonymous demo
			// visitors should never see cross-tenant pool stats or credential counts,
			// regardless of demo mode.
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}
		// ... rest unchanged ...
	}
}
```

I deliberately made `AdminHealthExtended` reject anonymous access outright rather than trying to scope it — connection pool stats and active-credential counts aren't "company data" in the trial-balance sense, they're platform-internal operational metrics, and there's no version of "demo-visible health stats" that makes sense. This one should just require real login, same as it does today implicitly (Doc 07 marks it as JWT-protected) — the only gap was that the handler body itself never enforced it, relying entirely on router-level middleware which I haven't been able to verify.

## 4. One more thing worth adding while you're touching this: an explicit `GET /api/v1/companies` filter for demo mode

I don't have that handler's code, but Doc 07 §4.1 documents it as "List accessible tenant companies for authenticated user" — this is almost certainly the endpoint the frontend calls to populate the company switcher a demo visitor would see. If it exists and follows the same `owner_user_id` pattern as everything else reviewed, it needs the identical `is_demo_visible` branch added for the `userID == uuid.Nil` case, or a demo visitor would see an empty company list and never be able to browse anything, even after all the fixes above. Worth checking when you're ready to implement this.

---

# Wrap-up: Full Consolidated Findings — Series 1

Since this closes the series, here's everything found across all files reviewed, organized for handoff to whoever fixes these.

**Files reviewed:** Docs 01–09 (developer guides), `reconcile.go`, `cursor.go`, connector `main.go`, `ingestion.go`, `voucher.go`, `multisource.go`, `ledger.go`, `reports.go`, `analytics.go`, migrations `0002`/`0003`, `connector_auth.go`, `jwt_auth.go`, `cmd/admin main.go`, `admin.go` (handler), `tenant.go`.

**Not reviewed:** router/mux setup, Stripe/Shopify webhook handler, `internal/agent`, frontend code, REPL code, migrations `0001`, `0004`–`0006`, `GET /api/v1/companies` handler.

### 🔴 Critical

1. **Demo mode exposes all companies, not a curated subset** — fixed above (schema + code sketch provided).
2. **No role/admin authorization model** — any authenticated user can call `PostAdminCreateUser`; `tally.users` has no role column.
3. **Silent auto-balancing of imbalanced vouchers** fabricates ledger lines instead of rejecting bad data (`voucher.go`).
4. **`PostCompanies` owner-fallback** — falls back to platform's first user on failure; likely reachable only via legacy pre-migration-0006 credentials, but still needs fail-closed behavior.
5. **Ledger masters never auto-created** — multisource (and potentially any) voucher lines can reference ledgers absent from `tally.ledgers`, making them invisible to Trial Balance/P&L/Balance Sheet.
6. **`float64` used for money in report API responses** (`TrialBalance`, `PnL`, `BalanceSheet`), violating your own Doc 04 rules.
7. **`GetLedgers` closing_balance bug** — always equals opening_balance.
8. **GST Tax Mismatch view likely non-functional** — ledger `state` field never populated by the connector.

### 🟠 High

9. Trial balance reconciliation pipeline (`ReconcileService`) is dead code, conceptually mismatched (monthly movement vs. cumulative TB), no per-ledger drill-down, no mismatch→tombstone trigger, no scheduler.
10. Tombstone sweep covers vouchers only, never masters.
11. Tombstone sweep only checks the current fiscal year, never re-verifies historical years.
12. `sync_runs` audit trail incomplete — master syncs never logged; `backfill`/`master` run_types never used.
13. Inconsistent non-Tally `data_source` alter_id bypass across ingest functions.
14. Recurring "failure presents as success" anti-pattern (reconcile fallback, voucher auto-balance, `AIDigest` canned response) — recommend a team-wide convention fix.
15. `voucher.Metadata` captured but never persisted.
16. `PnL` Go-side fallback bucketing can misclassify revenue as expense for nonstandard chart-of-accounts groups.
17. Cached connector credentials don't re-check revocation for up to 60s.

### 🟡 Medium

18. `IngestGroup`/`IngestGodown` lack defensive ID-fallback (GUID collision risk on empty TallyGUID).
19. `IngestStockItem` falls through to unparsed value on decimal parse failure.
20. Cross-source "Suspense Account" fragments into different GUIDs per data source.
21. Trial Balance API DTO implies tree structure but returns flat list.
22. Balance Sheet doesn't verify/surface the assets = liabilities + equity invariant; merges equity into liabilities; `abs()` masks abnormal balances.
23. Dashboard `anomalies_count` only sums 3 of 7 anomaly categories.
24. Inconsistent auth-guard patterns across handlers (ignoring `ok` vs. checking it).
25. `AdminSyncRuns` collapses `running`/`reconciling`/`guard_tripped` into "No Changes."
26. Fiscal-year-scoped backfill mechanics (`sync_run_fiscal_years`, `fiscal_year_sync_state`) defined in schema, never explained in docs or seen in code.
27. `GetSyncRuns` endpoint undocumented as filtered/paginated despite table design implying it should be.
28. No admin-triggered reconciliation endpoint exists.

### ⚪ Known/acknowledged gaps (roadmap, not bugs)

- Full-text search + pg_vector — not yet built (confirmed by you).

### ✅ Verified correct — no action needed

- Incremental sync watermark design (`cursor.go`).
- `reports.trial_balance`'s `LEFT JOIN` + filter-in-`ON` pattern.
- Master-entity revival logic (`is_deleted = FALSE` on re-sync).
- `multisource.go`'s `apd` decimal handling — best-practice reference in the codebase.
- `0002`/`0003` migration rollback ordering.
- `tally.company_access` — confirmed live and correctly used in the JWT/reporting path.
- Connector auth's single-owner model (`resolveCompanyID`) — correctly matches Doc 06.
- Credential expiry/event logging in `connector_auth.go`.
