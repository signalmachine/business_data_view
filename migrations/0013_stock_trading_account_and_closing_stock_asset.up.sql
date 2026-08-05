-- 0013_stock_trading_account_and_closing_stock_asset.up.sql

-- ledgers_all reverts to a pure passthrough — stock no longer belongs here.
-- Opening Stock now lives only in the Trading Account (reports.pnl);
-- Closing Stock now lives only on the Balance Sheet.
CREATE OR REPLACE VIEW reports.ledgers_all WITH (security_invoker = true) AS
SELECT company_id, ledger_guid, name AS ledger_name, parent_group, opening_balance, is_deleted, FALSE AS is_virtual
FROM tally.ledgers;

CREATE OR REPLACE VIEW reports.pnl WITH (security_invoker = true) AS
SELECT
    l.company_id, l.ledger_guid, l.name AS ledger_name, l.parent_group,
    COALESCE(gh.root_primary_group, l.parent_group) AS primary_group,
    CASE
        WHEN COALESCE(gh.root_primary_group, l.parent_group) IN ('Sales Accounts', 'Direct Incomes', 'Indirect Incomes')
        THEN -l.opening_balance + COALESCE(SUM(CASE WHEN v.voucher_guid IS NOT NULL AND vl.side = 'credit' THEN vl.amount
                                                    WHEN v.voucher_guid IS NOT NULL AND vl.side = 'debit' THEN -vl.amount ELSE 0 END), 0)
        ELSE l.opening_balance + COALESCE(SUM(CASE WHEN v.voucher_guid IS NOT NULL AND vl.side = 'debit' THEN vl.amount
                                                   WHEN v.voucher_guid IS NOT NULL AND vl.side = 'credit' THEN -vl.amount ELSE 0 END), 0)
    END AS net_amount
FROM tally.ledgers l
LEFT JOIN reports.group_hierarchy gh ON l.company_id = gh.company_id AND l.parent_group = gh.group_name
LEFT JOIN tally.voucher_lines vl ON vl.company_id = l.company_id AND vl.ledger_guid = l.ledger_guid
LEFT JOIN tally.vouchers v ON v.company_id = vl.company_id AND v.voucher_guid = vl.voucher_guid
 AND NOT v.is_deleted AND NOT v.is_cancelled AND NOT v.is_optional AND NOT v.is_scenario AND NOT v.is_postdated
WHERE NOT l.is_deleted
  AND (
      COALESCE(gh.root_primary_group, l.parent_group) IN ('Sales Accounts', 'Purchase Accounts', 'Direct Expenses', 'Indirect Expenses', 'Direct Incomes', 'Indirect Incomes')
      OR COALESCE(gh.is_revenue, FALSE) = TRUE
  )
GROUP BY l.company_id, l.ledger_guid, l.name, l.parent_group, COALESCE(gh.root_primary_group, l.parent_group), l.opening_balance

UNION ALL

-- Trading Account debit: Opening Stock, sourced from Tally's own stock valuation (tally.stock_items.opening_value)
SELECT
    s.company_id, md5(s.company_id::text || ':opening-stock-pnl')::uuid, 'Opening Stock',
    'Current Assets', 'Direct Expenses',
    COALESCE(SUM(s.opening_value), 0)::numeric(28,10)
FROM tally.stock_items s
WHERE NOT s.is_deleted
GROUP BY s.company_id
HAVING SUM(s.opening_value) <> 0

UNION ALL

-- Trading Account credit: Closing Stock, sourced from Tally's own costing engine (tally.stock_items.closing_value)
SELECT
    s.company_id, md5(s.company_id::text || ':closing-stock-pnl')::uuid, 'Closing Stock',
    'Current Assets', 'Sales Accounts',
    COALESCE(SUM(s.closing_value), 0)::numeric(28,10)
FROM tally.stock_items s
WHERE NOT s.is_deleted
GROUP BY s.company_id
HAVING SUM(s.closing_value) <> 0;

CREATE OR REPLACE VIEW reports.balance_sheet WITH (security_invoker = true) AS
SELECT
    l.company_id, l.ledger_guid, l.name AS ledger_name, l.parent_group,
    COALESCE(gh.root_primary_group, l.parent_group) AS primary_group,
    l.opening_balance + COALESCE(SUM(CASE WHEN v.voucher_guid IS NOT NULL AND vl.side = 'debit' THEN vl.amount
                                          WHEN v.voucher_guid IS NOT NULL AND vl.side = 'credit' THEN -vl.amount ELSE 0 END), 0) AS closing_balance,
    FALSE AS is_virtual
FROM tally.ledgers l
LEFT JOIN reports.group_hierarchy gh ON l.company_id = gh.company_id AND l.parent_group = gh.group_name
LEFT JOIN tally.voucher_lines vl ON vl.company_id = l.company_id AND vl.ledger_guid = l.ledger_guid
LEFT JOIN tally.vouchers v ON v.company_id = vl.company_id AND v.voucher_guid = vl.voucher_guid
 AND NOT v.is_deleted AND NOT v.is_cancelled AND NOT v.is_optional AND NOT v.is_scenario AND NOT v.is_postdated
WHERE NOT l.is_deleted
  AND (
      COALESCE(gh.root_primary_group, l.parent_group) NOT IN ('Sales Accounts', 'Purchase Accounts', 'Direct Expenses', 'Indirect Expenses', 'Direct Incomes', 'Indirect Incomes')
      AND COALESCE(gh.is_revenue, FALSE) = FALSE
  )
GROUP BY l.company_id, l.ledger_guid, l.name, l.parent_group, COALESCE(gh.root_primary_group, l.parent_group), l.opening_balance

UNION ALL

-- Closing Stock as a Current Asset -- Balance Sheet shows CLOSING valuation
SELECT
    s.company_id, md5(s.company_id::text || ':closing-stock-bs')::uuid, 'Closing Stock',
    'Current Assets', 'Current Assets',
    COALESCE(SUM(s.closing_value), 0)::numeric(28,10),
    TRUE
FROM tally.stock_items s
WHERE NOT s.is_deleted
GROUP BY s.company_id
HAVING SUM(s.closing_value) <> 0;
