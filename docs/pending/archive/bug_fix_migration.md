## Bug `root_primary_group` resolves to blank for _every_ category — this alone explains both P&L and Balance Sheet

Look at your query 2 output:

```
group_name: Direct Expenses      | root_primary_group:                      | is_revenue: true
group_name: Sales Accounts       | root_primary_group:                      | is_revenue: true
```

`root_primary_group` isn't `'Primary'` anymore (Fix 5 did fix that part) — it's **blank**. Here's why, in your actual deployed view:

```sql
WHERE parent IS NULL OR parent = '' OR LOWER(parent) = 'primary' OR primary_group IS NOT NULL
```

That last clause — `primary_group IS NOT NULL` — was written assuming `tally.groups.primary_group` is `NULL` for ordinary groups and only populated for pre-resolved roots. But it isn't NULL. It's an **empty string `''`**, for essentially every row in `tally.groups`, not just genuine roots. In SQL, `'' IS NOT NULL` evaluates to `TRUE`. So this clause silently matches _every group in the table_, not just roots — every group short-circuits into the base case at `depth = 1`, and the recursive branch (which would have correctly resolved `root_primary_group` to the group's own top-level ancestor) never gets a chance to run for anything, because `DISTINCT ON ... ORDER BY depth ASC` always keeps the depth-1 row.

And at depth 1, `root_primary_group` is computed as:

```sql
COALESCE(primary_group, name)
```

Since `primary_group = ''` (not `NULL`), `COALESCE` has nothing to fall back from — it keeps the empty string. Every group, blank.

**Trace this through to your handlers** — no Go bug needed, the SQL alone explains everything:

- `reports.pnl` and `reports.balance_sheet` both do `LEFT JOIN reports.group_hierarchy gh ... COALESCE(gh.root_primary_group, l.parent_group) AS primary_group`. Since `gh.root_primary_group` is `''` (not `NULL`), `COALESCE` never falls back to `l.parent_group` either — every ledger gets `primary_group = ''`.
- `PnL()` in `reports_financial.go` switches on `pg := strings.TrimSpace(item.PrimaryGroup)`. Blank matches none of `"Sales Accounts"`, `"Purchase Accounts"`, etc. → falls into `default:` → logged as `[PnL Warning] unrecognized primary_group ""` and **excluded** from every section. This is exactly why your P&L CSV shows real structure but all zeros — your query 3 proves `reports.pnl` actually computed correct `net_amount` values per ledger (e.g. `Electricity: 7350.00`, `Salaries and Wages: 86000.00`) — the _arithmetic_ was never broken, only the _label_ used to bucket it.
- `BalanceSheet()` does the same blank-string check, falls into `if !isAsset && !isExplicitLiability` → logs `[Balance Sheet Warning]` → **defaults to Asset**, for literally every ledger. That's your "everything in Property & Assets" symptom, explained exactly.

**Why did the Trial Balance's group view look fine, then?** Because `reports.trial_balance` never joins `group_hierarchy` at all — it groups directly by `l.parent_group`, the ledger's _immediate_ parent. In this company's data, that immediate parent already happens to equal the top-level category (a flat, one-level group structure), so it looked correct by coincidence. The moment any ledger sits under a nested sub-group, that view would show the same blank/wrong grouping.

### The fix — one migration, no Go changes needed

Since the bug is entirely in `primary_group IS NOT NULL` failing to distinguish "genuinely NULL" from "empty string," and in `COALESCE` failing to treat `''` as "absent," the fix is to make both blank-aware:

```sql
-- 0011_fix_group_hierarchy_blank_primary_group.up.sql
CREATE OR REPLACE VIEW reports.group_hierarchy WITH (security_invoker = true) AS
WITH RECURSIVE gh AS (
    SELECT
        company_id,
        name AS group_name,
        parent AS parent_group,
        -- NULLIF collapses '' to NULL so COALESCE actually falls back to the group's own name
        COALESCE(NULLIF(TRIM(primary_group), ''), name) AS root_primary_group,
        is_revenue,
        1 AS depth
    FROM tally.groups
    WHERE parent IS NULL
       OR TRIM(parent) = ''
       OR LOWER(TRIM(parent)) = 'primary'
       -- Tally quirk: tally.groups.primary_group is exported as '' (empty string), not SQL NULL,
       -- for ordinary groups. Only treat it as "already resolved" when genuinely non-blank.
       OR (primary_group IS NOT NULL AND TRIM(primary_group) <> '')

    UNION ALL

    SELECT
        g.company_id,
        g.name AS group_name,
        g.parent AS parent_group,
        gh.root_primary_group,
        g.is_revenue OR gh.is_revenue,
        gh.depth + 1
    FROM tally.groups g
    JOIN gh ON g.company_id = gh.company_id AND g.parent = gh.group_name
)
SELECT DISTINCT ON (company_id, group_name)
    company_id, group_name, parent_group, root_primary_group, is_revenue
FROM gh
ORDER BY company_id, group_name, depth ASC;
```

```sql
-- 0011_fix_group_hierarchy_blank_primary_group.down.sql
CREATE OR REPLACE VIEW reports.group_hierarchy WITH (security_invoker = true) AS
WITH RECURSIVE gh AS (
    SELECT
        company_id, name AS group_name, parent AS parent_group,
        COALESCE(primary_group, name) AS root_primary_group,
        is_revenue, 1 AS depth
    FROM tally.groups
    WHERE parent IS NULL OR parent = '' OR LOWER(parent) = 'primary' OR primary_group IS NOT NULL
    UNION ALL
    SELECT
        g.company_id, g.name AS group_name, g.parent AS parent_group,
        gh.root_primary_group, g.is_revenue OR gh.is_revenue, gh.depth + 1
    FROM tally.groups g
    JOIN gh ON g.company_id = gh.company_id AND g.parent = gh.group_name
)
SELECT DISTINCT ON (company_id, group_name)
    company_id, group_name, parent_group, root_primary_group, is_revenue
FROM gh
ORDER BY company_id, group_name, depth ASC;
```

Since `reports.pnl` and `reports.balance_sheet` both consume `group_hierarchy` live (they're not materialized), they pick this up automatically — **no changes needed to `reports_financial.go`**. Your existing string-matching in `PnL()`/`BalanceSheet()` was working correctly all along; it just never received a non-blank `primary_group` to match against.

One side note, not a bug: `is_revenue = true` showing for _Direct Expenses_, _Purchase Accounts_, etc. in your query 2 output looks alarming at first glance but is actually correct Tally semantics — `ISREVENUE` in Tally means "this account belongs on the P&L statement" (Revenue nature) as opposed to "Balance Sheet" (Capital nature). It's `true` for _all_ P&L-side groups (both incomes and expenses), not just income. Worth a one-line comment in the migration so the next person doesn't "fix" it into a bug.
