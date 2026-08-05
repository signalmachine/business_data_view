-- 0015_trial_balance_opening_stock.up.sql

DROP VIEW IF EXISTS reports.balance_sheet;
DROP VIEW IF EXISTS reports.pnl;
DROP VIEW IF EXISTS reports.trial_balance;
DROP VIEW IF EXISTS reports.stock_valuation_entries;

-- Single source of truth for stock valuation entries consumed across reporting views.
-- Inventory assets are strictly positive (debit) monetary valuations. ABS() guards
-- against raw Tally XML minus-sign conventions on stock items.
CREATE OR REPLACE VIEW reports.stock_valuation_entries WITH (security_invoker = true) AS
-- 1. Opening Stock for Trial Balance (Current Assets Debit)
SELECT
    company_id,
    md5(company_id::text || ':opening-stock-tb')::uuid AS ledger_guid,
    'Stock-in-Hand' AS ledger_name,
    'Current Assets' AS parent_group,
    'Trial Balance Stock' AS primary_group,
    ABS(COALESCE(SUM(opening_value), 0))::numeric(28,10) AS amount
FROM tally.stock_items
WHERE NOT is_deleted
GROUP BY company_id
HAVING SUM(opening_value) <> 0

UNION ALL

-- 2. Opening Stock for Trading Account (P&L Debit)
SELECT
    company_id,
    md5(company_id::text || ':opening-stock-pnl')::uuid,
    'Opening Stock',
    'Current Assets',
    'Direct Expenses',
    ABS(COALESCE(SUM(opening_value), 0))::numeric(28,10)
FROM tally.stock_items
WHERE NOT is_deleted
GROUP BY company_id
HAVING SUM(opening_value) <> 0

UNION ALL

-- 3. Closing Stock Asset for Balance Sheet (Current Assets Debit)
SELECT
    company_id,
    md5(company_id::text || ':closing-stock-bs')::uuid,
    'Stock-in-Hand',
    'Current Assets',
    'Closing Stock Asset',
    ABS(COALESCE(SUM(closing_value), 0))::numeric(28,10)
FROM tally.stock_items
WHERE NOT is_deleted
GROUP BY company_id
HAVING SUM(closing_value) <> 0

UNION ALL

-- 4. Closing Stock Credit for Trading Account (P&L Credit offsetting COGS)
SELECT
    company_id,
    md5(company_id::text || ':closing-stock-cogs-credit')::uuid,
    'Closing Stock (Valuation Credit)',
    'Current Assets',
    'Direct Expenses',
    -1 * ABS(COALESCE(SUM(closing_value), 0))::numeric(28,10)
FROM tally.stock_items
WHERE NOT is_deleted
GROUP BY company_id
HAVING SUM(closing_value) <> 0;

-- Trial Balance View (Master Ledger Balances + Opening Stock)
-- ABS() guards Asset / Expense group balances so they always present on the DEBIT column.
CREATE OR REPLACE VIEW reports.trial_balance WITH (security_invoker = true) AS
SELECT
    l.company_id,
    l.ledger_guid,
    l.ledger_name,
    l.parent_group,
    CASE
        WHEN COALESCE(gh.root_primary_group, l.parent_group) IN ('Current Assets', 'Fixed Assets', 'Investments', 'Bank Accounts', 'Cash-in-Hand', 'Stock-in-Hand', 'Sundry Debtors', 'Purchase Accounts', 'Direct Expenses', 'Indirect Expenses')
        THEN ABS(l.opening_balance)
        ELSE l.opening_balance
    END AS opening_balance,
    COALESCE(SUM(CASE WHEN v.voucher_guid IS NOT NULL AND vl.side = 'debit' THEN vl.amount ELSE 0 END), 0) AS total_debit,
    COALESCE(SUM(CASE WHEN v.voucher_guid IS NOT NULL AND vl.side = 'credit' THEN vl.amount ELSE 0 END), 0) AS total_credit,
    CASE
        WHEN COALESCE(gh.root_primary_group, l.parent_group) IN ('Current Assets', 'Fixed Assets', 'Investments', 'Bank Accounts', 'Cash-in-Hand', 'Stock-in-Hand', 'Sundry Debtors', 'Purchase Accounts', 'Direct Expenses', 'Indirect Expenses')
        THEN ABS(l.opening_balance + COALESCE(SUM(CASE WHEN v.voucher_guid IS NOT NULL AND vl.side = 'debit' THEN vl.amount WHEN v.voucher_guid IS NOT NULL AND vl.side = 'credit' THEN -vl.amount ELSE 0 END), 0))
        ELSE l.opening_balance + COALESCE(SUM(CASE WHEN v.voucher_guid IS NOT NULL AND vl.side = 'debit' THEN vl.amount WHEN v.voucher_guid IS NOT NULL AND vl.side = 'credit' THEN -vl.amount ELSE 0 END), 0)
    END AS closing_balance,
    l.is_virtual
FROM reports.ledgers_all l
LEFT JOIN reports.group_hierarchy gh ON gh.company_id = l.company_id AND gh.group_name = l.parent_group
LEFT JOIN tally.voucher_lines vl ON vl.company_id = l.company_id AND vl.ledger_guid = l.ledger_guid
LEFT JOIN tally.vouchers v ON v.company_id = vl.company_id AND v.voucher_guid = vl.voucher_guid
 AND NOT v.is_deleted AND NOT v.is_cancelled AND NOT v.is_optional AND NOT v.is_scenario AND NOT v.is_postdated
WHERE NOT l.is_deleted
GROUP BY l.company_id, l.ledger_guid, l.ledger_name, l.parent_group, l.opening_balance, l.is_virtual, gh.root_primary_group

UNION ALL

SELECT company_id, ledger_guid, ledger_name, parent_group,
       amount AS opening_balance, 0::numeric(28,10) AS total_debit, 0::numeric(28,10) AS total_credit, amount AS closing_balance, TRUE AS is_virtual
FROM reports.stock_valuation_entries
WHERE primary_group = 'Trial Balance Stock';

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

SELECT company_id, ledger_guid, ledger_name, parent_group, 'Current Assets' AS primary_group, amount, TRUE
FROM reports.stock_valuation_entries
WHERE primary_group = 'Closing Stock Asset';
