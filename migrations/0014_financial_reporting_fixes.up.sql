-- 0014_financial_reporting_fixes.up.sql

DROP VIEW IF EXISTS reports.balance_sheet;
DROP VIEW IF EXISTS reports.pnl;
DROP VIEW IF EXISTS reports.trial_balance;
DROP VIEW IF EXISTS reports.ledgers_all;
DROP VIEW IF EXISTS reports.stock_valuation_entries;

-- Pure passthrough view for physical ledgers
CREATE OR REPLACE VIEW reports.ledgers_all WITH (security_invoker = true) AS
SELECT company_id, ledger_guid, name AS ledger_name, parent_group, opening_balance, is_deleted, FALSE AS is_virtual
FROM tally.ledgers;

-- Single source of truth for stock valuation entries consumed across reporting views.
-- Canonical debit/credit convention: positive = debit, negative = credit.
CREATE OR REPLACE VIEW reports.stock_valuation_entries WITH (security_invoker = true) AS
-- Opening Stock: Trading Account debit
SELECT
    company_id,
    md5(company_id::text || ':opening-stock')::uuid AS ledger_guid,
    'Opening Stock' AS ledger_name,
    'Current Assets' AS parent_group,
    'Direct Expenses' AS primary_group,
    COALESCE(SUM(opening_value), 0)::numeric(28,10) AS amount
FROM tally.stock_items
WHERE NOT is_deleted
GROUP BY company_id
HAVING SUM(opening_value) <> 0

UNION ALL

-- Closing Stock: Balance Sheet Asset
SELECT
    company_id,
    md5(company_id::text || ':closing-stock-asset')::uuid,
    'Closing Stock',
    'Current Assets',
    'Current Assets',
    COALESCE(SUM(closing_value), 0)::numeric(28,10)
FROM tally.stock_items
WHERE NOT is_deleted
GROUP BY company_id
HAVING SUM(closing_value) <> 0

UNION ALL

-- Closing Stock: Trading Account Credit offsetting COGS (classified under Direct Expenses as a negative debit)
SELECT
    company_id,
    md5(company_id::text || ':closing-stock-cogs-credit')::uuid,
    'Closing Stock (Valuation Credit)',
    'Current Assets',
    'Direct Expenses',
    -1 * COALESCE(SUM(closing_value), 0)::numeric(28,10)
FROM tally.stock_items
WHERE NOT is_deleted
GROUP BY company_id
HAVING SUM(closing_value) <> 0;

-- Trial Balance View (Master Ledger Balances)
CREATE OR REPLACE VIEW reports.trial_balance WITH (security_invoker = true) AS
SELECT
    l.company_id, l.ledger_guid, l.ledger_name, l.parent_group, l.opening_balance,
    COALESCE(SUM(CASE WHEN v.voucher_guid IS NOT NULL AND vl.side = 'debit' THEN vl.amount ELSE 0 END), 0) AS total_debit,
    COALESCE(SUM(CASE WHEN v.voucher_guid IS NOT NULL AND vl.side = 'credit' THEN vl.amount ELSE 0 END), 0) AS total_credit,
    l.opening_balance
      + COALESCE(SUM(CASE WHEN v.voucher_guid IS NOT NULL AND vl.side = 'debit' THEN vl.amount
                          WHEN v.voucher_guid IS NOT NULL AND vl.side = 'credit' THEN -vl.amount ELSE 0 END), 0) AS closing_balance,
    l.is_virtual
FROM reports.ledgers_all l
LEFT JOIN tally.voucher_lines vl ON vl.company_id = l.company_id AND vl.ledger_guid = l.ledger_guid
LEFT JOIN tally.vouchers v ON v.company_id = vl.company_id AND v.voucher_guid = vl.voucher_guid
 AND NOT v.is_deleted AND NOT v.is_cancelled AND NOT v.is_optional AND NOT v.is_scenario AND NOT v.is_postdated
WHERE NOT l.is_deleted
GROUP BY l.company_id, l.ledger_guid, l.ledger_name, l.parent_group, l.opening_balance, l.is_virtual

UNION ALL

SELECT company_id, ledger_guid, ledger_name, parent_group,
       0::numeric(28,10), 0::numeric(28,10), 0::numeric(28,10), amount, TRUE
FROM reports.stock_valuation_entries
WHERE primary_group = 'Current Assets';

-- P&L View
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

SELECT
    company_id, ledger_guid, ledger_name, parent_group, primary_group, amount AS net_amount
FROM reports.stock_valuation_entries
WHERE primary_group = 'Direct Expenses';

-- Balance Sheet View
CREATE OR REPLACE VIEW reports.balance_sheet WITH (security_invoker = true) AS
SELECT
    l.company_id, l.ledger_guid, l.name AS ledger_name, l.parent_group,
    COALESCE(gh.root_primary_group, l.parent_group) AS primary_group,
    l.opening_balance
      + COALESCE(SUM(CASE WHEN v.voucher_guid IS NOT NULL AND vl.side = 'debit' THEN vl.amount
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

SELECT company_id, ledger_guid, ledger_name, parent_group, primary_group, amount, TRUE
FROM reports.stock_valuation_entries
WHERE primary_group = 'Current Assets';
