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
