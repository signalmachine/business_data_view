# Code Review

Good set — this lets me verify the doc's own claims against real code, and there are some real discrepancies worth flagging before we go further.

## Cross-checking AGENTS.md's "known violations" against actual code

**1. Rule 37 (`cmdCompanyList` unscoped query) — claim does NOT match code.**
The actual query is:

```sql
SELECT company_id, display_name, tally_guid FROM tally.companies
WHERE owner_user_id = (SELECT owner_user_id FROM tally.companies WHERE company_id = $1)
```

This _is_ scoped to the active company's owner. Either this was already fixed after the doc was written, or the doc is describing an earlier state. **Not a live bug**, but worth telling whoever wrote the doc that Rule 37's "current known violation" note is stale.

**2. Rule 39 (`security_invoker` missing on two views) — claim does NOT match code.**
Both `analytics.orphan_voucher_lines` and `analytics.unbalanced_vouchers` already have `WITH (security_invoker = true)` in `0001_init.up.sql`. Also stale.

**3. Rule 36 (fake success in `ui.go` stub handlers) — claim does NOT match code.**
`handleLocalSyncTrigger` and `handleLocalTombstoneTrigger` correctly return `501` with `{"error": "not_implemented"}`. `handleLocalConfigSave` isn't actually a stub — it performs real state mutation (updates `cloudURL`/`apiKey`/`tallyURL` under the mutex) before returning `{"status": "saved"}`, so that response is honest, not fabricated. Also stale.

**Takeaway: `AGENTS.md`'s "current known violations" list is out of date relative to the code you've shared.** That's useful to know before we treat it as a checklist — I'd treat every remaining "known violation" note in that doc as _unverified_ rather than confirmed, and check each against real code rather than assuming it's still true.

## A real issue I did find (not flagged in either doc)

**The balance trigger is not what the docs describe, and the mismatch has teeth.**

Both `AGENTS.md` (Rule 10) and the architecture doc call it a single **deferred constraint trigger** `trg_voucher_balance_check`. The actual SQL creates **three ordinary `AFTER STATEMENT` triggers** (`_insert`, `_update`, `_delete`) using transition tables (`REFERENCING NEW TABLE`/`OLD TABLE`) — not `CREATE CONSTRAINT TRIGGER ... DEFERRABLE INITIALLY DEFERRED`.

Why this matters:

- A true deferred constraint trigger waits until `COMMIT`, so a voucher's header + lines can be built up across multiple statements within one transaction and only gets checked at the end.
- This implementation checks balance **immediately after each statement**, by re-reading current table state for the affected `voucher_guid`s.
- If `IngestVoucher` (in `internal/store/voucher.go`, which we haven't seen yet) inserts all of a voucher's lines in a **single multi-row `INSERT ... VALUES (...), (...)`**, this works fine.
- But if it inserts lines **one at a time** (e.g. a loop of single-row `Exec` calls per line, which is a very natural pattern with `pgx` and savepoints), the trigger will fire after the _first_ line alone, see an "imbalance," and raise an exception on a perfectly valid in-progress voucher.
- Similarly, any "delete existing lines then re-insert corrected lines" update pattern would fail at the DELETE step, before the replacement INSERT ever runs, since these are separate statements.

I can't confirm whether this is an actual bug without seeing `internal/store/voucher.go` — it depends entirely on whether lines are inserted in one batched statement per voucher or many. This is the single most important file to check next, since it sits directly on the double-entry correctness guarantee (Axiom 4/6 in your Tier 1 priority).

One minor, harmless side-note: `0001_init.down.sql` still does `DROP TRIGGER IF EXISTS trg_voucher_balance_check` (the old singular name) rather than the three real trigger names — dead code, but irrelevant since the same file ends with `DROP SCHEMA ... CASCADE`, which removes everything anyway.

Good — these three let me trace the double-entry check end-to-end. Here's what I found.

## Resolved: the trigger-timing concern from last turn

Good news — false alarm. `IngestVoucher` deletes all `voucher_lines` for a voucher, then inserts the **entire new line set in a single multi-row `INSERT`** (the `sb.WriteString` batching). Since the balance trigger is `AFTER STATEMENT` and fires once per statement (not per row), and all lines land in one statement, the trigger sees the complete, final line set when it checks balance. So the mismatch between the docs (which describe a "deferred constraint trigger") and the actual code (three `AFTER STATEMENT` triggers) is a **documentation accuracy problem**, not a live correctness bug, given the current batched-insert pattern. Worth telling whoever wrote `AGENTS.md`/the architecture doc to correct the description — but nothing to fix in code here.

That said, this correctness now silently _depends on_ the line-insert staying batched. If someone later "simplifies" that loop into one `Exec` per line (a very natural refactor), the balance check would start firing on partial states and randomly reject valid vouchers. I'd add a code comment at the batched-insert site explaining why it must stay batched.

## New finding — real, and worth prioritizing: `apd` Condition flags discarded on arithmetic, not just parsing

Your `AGENTS.md` Rule 5 is emphatic about `NewFromString`/`SetString` condition checking, but the same class of bug exists on the **arithmetic** calls, in both files:

`balance.go`, `ValidateDoubleEntry`:

```go
_, err = ctx.Sub(sum, sum, amt) // Subtract credits
...
_, err = ctx.Add(sum, sum, amt) // Add debits
```

Both `Add`/`Sub` return `(Condition, error)`. Only `err` is captured; the `Condition` (first return value) is discarded via `_`. If accumulating many lines pushes past the 34-digit precision or produces `Inexact`/`Rounded`, this silently passes.

`voucher.go`, `IngestVoucher` — worse, discards **both**:

```go
_, _ = apdCtx.Add(&totalDebits, &totalDebits, dAmt)
...
_, _ = apdCtx.Sub(diff, &totalDebits, &totalCredits)
```

This is the exact double-discard pattern your rules call "equally prohibited as discard" and "the most severe violation" when it happens on `NewFromString`. For accounting sums, an unnoticed `Inexact` or `Rounded` flag on an addition is the same class of silent-corruption risk as skipping it on parse.

**Fix pattern**, matching your own rules' style:

```go
cond, err := apdCtx.Add(&totalDebits, &totalDebits, dAmt)
if err != nil || cond.Any() {
    return "", fmt.Errorf("arithmetic error accumulating debit total: cond=%v err=%w", cond, err)
}
```

Given precision 34 and `NUMERIC(28,10)` inputs, real-world overflow/inexact is unlikely today — but the rule you've encoded doesn't carve out an exception for "unlikely," and this is exactly the kind of thing that becomes a live bug the day someone feeds in a value with more decimal places than expected (e.g. a foreign-currency line with `exchange_rate` compounding).

## Duplicate, divergent business logic: two independent double-entry checks

`balance.go`'s `ValidateDoubleEntry` is never called by `IngestVoucher`. `IngestVoucher` reimplements the same invariant inline with its own loop. Consequences:

- `ValidateDoubleEntry` requires `len(entries) >= 2`; `IngestVoucher` has no such minimum — a voucher with **zero lines** skips the balance check entirely (`if !diff.IsZero() && len(v.Lines) > 0` — the `> 0` guard means an empty line set never fails). A zero-line voucher gets inserted into `tally.vouchers` with no corresponding lines at all.
- If this is intentional (e.g. memo-only voucher types with no accounting effect), it should be an explicit, named exception with a comment — right now it reads as an accidental gap in the guard clause.
- If it's not intentional, this is a real hole: a malformed sync payload with an empty `Lines` array for a normally-two-sided voucher type would insert silently, no error, no rejection.

Either way, having the invariant implemented twice means one implementation can drift from the other as the code evolves (exactly what already happened with the ≥2-lines requirement). I'd recommend consolidating on one, ideally `ValidateDoubleEntry`, called from `IngestVoucher`.

## Inconsistent apd validation coverage on money-adjacent fields

Inside the inventory-line building loop, `billed_qty`, `actual_qty`, and `amount` are all parsed and validated through `apd.NewFromString` with condition checks — but `rate_amount` is passed straight through unvalidated:

```go
invRows = append(invRows, []any{
    ..., bQty.String(), aQty.String(), item.RateAmount, item.RateUnit, amt.String(), ...
})
```

`rate_amount` is a `NUMERIC(28,10)` column. It's not double-entry-critical, but it's still a monetary figure that skips the same `apd` scrutiny everything else in this function gets. Worth flagging for consistency, even if low severity.

## Discarded error on ledger auto-creation

```go
_, _ = db.Exec(ctx, `INSERT INTO tally.ledgers (...) ON CONFLICT (company_id, ledger_guid) DO NOTHING`, ...)
```

Full discard of both return values. `ON CONFLICT DO NOTHING` legitimately handles the "already exists" case, but any _other_ Postgres error (bad UTF-8 in `lineLedgerName`, connection drop mid-transaction, etc.) disappears silently, and the code proceeds to insert `voucher_lines` referencing a `ledger_guid` that may not actually exist in `tally.ledgers`. Since there's no FK from `voucher_lines.ledger_guid` to `tally.ledgers` (confirmed from the DDL — this is by design, caught later via `analytics.orphan_voucher_lines`), nothing blows up immediately, but a real DB error here should still propagate rather than vanish.

## Schema/doc mismatches worth resolving before deeper review

- **`repl.go`'s `cmdOutliers`** queries `analytics.cash_threshold_violations`, but the architecture doc names the equivalent view `analytics.cash_vouchers_over_threshold`. Either the doc is stale or this view doesn't exist in the migrations you haven't shown yet (0002–0008).
- **`cmdConnectorHealth`** queries `analytics.connector_health` — not mentioned in either doc at all.
- **`ValidateUserCompanyAccess`** (tenant.go) queries `tally.companies.is_demo_visible`, and Rule 41 references `tally.users.is_admin` — neither column exists in `0001_init.up.sql`. Presumably added in a later migration.

To resolve these I'd need **migrations 0002 through 0008** — please share those next, since they likely define `reports.*`/`analytics.*` views and the `is_demo_visible`/`is_admin` columns, and I want to check the `security_invoker` claim (Rule 39) against the _actual_ reporting views rather than just the two in `0001`.

Here's the consolidated list of confirmed, actionable issues from the files reviewed so far (`repl.go`, `0001_init.up.sql`, `voucher.go`, `balance.go`, `tenant.go`).

---

## Issue 1 — `apd` Condition flags discarded on arithmetic (not just parsing)

**Files:** `internal/store/balance.go` (`ValidateDoubleEntry`), `internal/store/voucher.go` (`IngestVoucher`)

Your own Rule 5 requires checking `Condition` flags on `apd` calls, but this is only enforced on `NewFromString`/`SetString`. The `Add`/`Sub` arithmetic calls also return `(Condition, error)`, and the `Condition` is discarded everywhere:

```go
// balance.go
_, err = ctx.Sub(sum, sum, amt)   // Condition discarded
_, err = ctx.Add(sum, sum, amt)   // Condition discarded

// voucher.go — double-discard, both Condition and error
_, _ = apdCtx.Add(&totalDebits, &totalDebits, dAmt)
_, _ = apdCtx.Sub(diff, &totalDebits, &totalCredits)
```

**Fix:**

```go
cond, err := apdCtx.Add(&totalDebits, &totalDebits, dAmt)
if err != nil || cond.Any() {
    return "", fmt.Errorf("arithmetic error accumulating debit total: cond=%v err=%w", cond, err)
}
```

Apply the same pattern to every `Add`/`Sub` call in both files (4 call sites total: 2 in `balance.go`, 2 in `voucher.go`).

---

## Issue 2 — Double-entry validation implemented twice, and the two versions disagree

**Files:** `internal/store/balance.go`, `internal/store/voucher.go`

`ValidateDoubleEntry` exists but is never called. `IngestVoucher` reimplements the same check inline, with different behavior:

- `ValidateDoubleEntry` requires `len(entries) >= 2`.
- `IngestVoucher`'s guard is `if !diff.IsZero() && len(v.Lines) > 0` — a voucher with **zero lines** skips the balance check entirely and gets inserted with no line items.

**Fix:**

- Decide whether zero-line vouchers are a legitimate case (e.g. a memo voucher type). If yes, make that an explicit, named, commented exception — not an accidental side effect of the guard clause. If no, reject with an error.
- Consolidate on a single implementation. Have `IngestVoucher` call `ValidateDoubleEntry(v.Lines)` (adjusting its signature/types as needed) instead of maintaining a separate inline sum. Two independent implementations of the same financial invariant will drift again.

---

## Issue 3 — `rate_amount` bypasses `apd` validation that every other monetary field gets

**File:** `internal/store/voucher.go`, inventory line loop

`billed_qty`, `actual_qty`, and `amount` are all parsed via `apd.NewFromString` with condition checks; `item.RateAmount` is passed straight through unvalidated into a `NUMERIC(28,10)` column:

```go
invRows = append(invRows, []any{
    ..., bQty.String(), aQty.String(), item.RateAmount, item.RateUnit, amt.String(), ...
})
```

**Fix:** Parse and validate `RateAmount` the same way as the sibling fields:

```go
rateAmt, condRate, err := apd.NewFromString(item.RateAmount)
if err != nil || condRate.Any() {
    return "", fmt.Errorf("invalid rate_amount %q on inventory line %d: %w", item.RateAmount, invIdx, err)
}
// use rateAmt.String() in the row
```

---

## Issue 4 — Silently discarded error on ledger auto-creation

**File:** `internal/store/voucher.go`

```go
_, _ = db.Exec(ctx, `INSERT INTO tally.ledgers (...) ON CONFLICT (company_id, ledger_guid) DO NOTHING`, ...)
```

`ON CONFLICT DO NOTHING` correctly handles the "already exists" case, but any _other_ Postgres error (constraint violation, connection failure, bad encoding) disappears silently, and the code proceeds to insert `voucher_lines` referencing a possibly-nonexistent `ledger_guid`.

**Fix:**

```go
if _, err := db.Exec(ctx, `INSERT INTO tally.ledgers (...) ON CONFLICT (company_id, ledger_guid) DO NOTHING`, ...); err != nil {
    return "", fmt.Errorf("failed to auto-create suspense ledger: %w", err)
}
```

---

## Issue 5 — Undocumented dependency: balance trigger correctness relies on line inserts staying batched

**File:** `internal/store/voucher.go` / `migrations/0001_init.up.sql`

The balance triggers are `AFTER STATEMENT` (not `DEFERRABLE INITIALLY DEFERRED` as the design docs describe). This currently works correctly _only_ because `IngestVoucher` inserts all voucher lines in a single multi-row `INSERT`. If a future change splits that into a per-line loop of single-row `Exec` calls, the trigger will fire after the first line alone and reject valid, still-in-progress vouchers.

**Fix:** Add an explicit code comment at the batched-insert site (and ideally in `AGENTS.md`/architecture doc) stating this constraint, e.g.:

```go
// IMPORTANT: all lines for a voucher MUST be inserted in a single statement.
// tally.voucher_lines has AFTER STATEMENT (not DEFERRED) balance-check triggers;
// splitting this into per-row inserts will cause spurious "unbalanced voucher" errors.
```

Also correct `AGENTS.md` Rule 10 / architecture doc §3.2, which describe this as a single deferred constraint trigger — it's actually three `AFTER STATEMENT` triggers (insert/update/delete) using transition tables. Not a code bug, but the docs should match reality so a future engineer doesn't "fix" the naming and accidentally break the batching assumption.

---

## Non-fixes / notes (no action needed, just for your records)

The three "known violations" `AGENTS.md` cites (Rule 37 `cmdCompanyList`, Rule 39 missing `security_invoker`, Rule 36 fake-success stubs) **do not reproduce** in the code shared — all three are already correctly implemented. Recommend updating `AGENTS.md` to drop those stale notes so future reviewers don't chase already-fixed issues.
