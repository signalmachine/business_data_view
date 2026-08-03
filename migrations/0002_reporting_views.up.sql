-- 1. Statutory Accounting Views (reports schema)

CREATE OR REPLACE VIEW reports.daybook WITH (security_invoker = true) AS
SELECT 
    v.company_id,
    v.voucher_guid,
    v.vch_date,
    v.voucher_number,
    v.voucher_type,
    v.party_ledger,
    v.party_ledger_guid,
    v.amount,
    v.narration
FROM tally.vouchers v
WHERE NOT v.is_deleted 
  AND NOT v.is_cancelled 
  AND NOT v.is_optional
  AND NOT v.is_scenario
  AND NOT v.is_postdated;

CREATE OR REPLACE VIEW reports.cash_bank_books WITH (security_invoker = true) AS
SELECT 
    v.company_id,
    vl.voucher_guid,
    v.vch_date,
    v.voucher_number,
    v.voucher_type,
    l.name AS bank_cash_ledger,
    CASE WHEN vl.side = 'debit' THEN vl.amount ELSE -vl.amount END AS cash_flow_amount,
    vl.narration AS line_narration
FROM tally.voucher_lines vl
JOIN tally.vouchers v ON vl.company_id = v.company_id AND vl.voucher_guid = v.voucher_guid
JOIN tally.ledgers l ON vl.company_id = l.company_id AND vl.ledger_guid = l.ledger_guid
WHERE NOT v.is_deleted AND NOT v.is_cancelled AND NOT v.is_optional AND NOT v.is_scenario AND NOT v.is_postdated
  AND (l.parent_group = 'Bank Accounts' OR l.parent_group = 'Cash-in-hand');

CREATE OR REPLACE VIEW reports.sales_register WITH (security_invoker = true) AS
SELECT * FROM reports.daybook WHERE voucher_type = 'Sales';

CREATE OR REPLACE VIEW reports.purchase_register WITH (security_invoker = true) AS
SELECT * FROM reports.daybook WHERE voucher_type = 'Purchase';

CREATE OR REPLACE VIEW reports.ledger_vouchers WITH (security_invoker = true) AS
SELECT 
    vl.company_id,
    vl.ledger_guid,
    vl.ledger_name,
    v.vch_date,
    v.voucher_number,
    v.voucher_type,
    v.party_ledger,
    v.party_ledger_guid,
    CASE WHEN vl.side = 'debit' THEN vl.amount ELSE 0.00 END AS debit_amount,
    CASE WHEN vl.side = 'credit' THEN vl.amount ELSE 0.00 END AS credit_amount,
    vl.narration
FROM tally.voucher_lines vl
JOIN tally.vouchers v ON vl.company_id = v.company_id AND vl.voucher_guid = v.voucher_guid
WHERE NOT v.is_deleted AND NOT v.is_cancelled AND NOT v.is_optional AND NOT v.is_scenario AND NOT v.is_postdated;

CREATE OR REPLACE VIEW reports.trial_balance WITH (security_invoker = true) AS
SELECT
    l.company_id,
    l.ledger_guid,
    l.name AS ledger_name,
    l.parent_group,
    l.opening_balance,
    COALESCE(SUM(CASE WHEN v.voucher_guid IS NOT NULL AND vl.side = 'debit' THEN vl.amount ELSE 0 END), 0) AS total_debit,
    COALESCE(SUM(CASE WHEN v.voucher_guid IS NOT NULL AND vl.side = 'credit' THEN vl.amount ELSE 0 END), 0) AS total_credit,
    l.opening_balance
      + COALESCE(SUM(CASE WHEN v.voucher_guid IS NOT NULL AND vl.side = 'debit' THEN vl.amount 
                          WHEN v.voucher_guid IS NOT NULL AND vl.side = 'credit' THEN -vl.amount ELSE 0 END), 0) AS closing_balance
FROM tally.ledgers l
LEFT JOIN tally.voucher_lines vl
  ON vl.company_id = l.company_id AND vl.ledger_guid = l.ledger_guid
LEFT JOIN tally.vouchers v
  ON v.company_id = vl.company_id AND v.voucher_guid = vl.voucher_guid
 AND NOT v.is_deleted AND NOT v.is_cancelled AND NOT v.is_optional AND NOT v.is_scenario AND NOT v.is_postdated
WHERE NOT l.is_deleted
GROUP BY l.company_id, l.ledger_guid, l.name, l.parent_group, l.opening_balance;

CREATE OR REPLACE VIEW reports.group_hierarchy WITH (security_invoker = true) AS
WITH RECURSIVE gh AS (
    SELECT 
        company_id,
        name AS group_name,
        parent AS parent_group,
        COALESCE(primary_group, name) AS root_primary_group,
        is_revenue,
        1 AS depth
    FROM tally.groups
    WHERE parent IS NULL OR parent = '' OR primary_group IS NOT NULL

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
    company_id,
    group_name,
    parent_group,
    root_primary_group,
    is_revenue
FROM gh
ORDER BY company_id, group_name, depth ASC;

CREATE OR REPLACE VIEW reports.pnl WITH (security_invoker = true) AS
SELECT
    l.company_id,
    l.ledger_guid,
    l.name AS ledger_name,
    l.parent_group,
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
GROUP BY l.company_id, l.ledger_guid, l.name, l.parent_group, COALESCE(gh.root_primary_group, l.parent_group), l.opening_balance;

CREATE OR REPLACE VIEW reports.balance_sheet WITH (security_invoker = true) AS
SELECT
    l.company_id,
    l.ledger_guid,
    l.name AS ledger_name,
    l.parent_group,
    COALESCE(gh.root_primary_group, l.parent_group) AS primary_group,
    l.opening_balance
      + COALESCE(SUM(CASE WHEN v.voucher_guid IS NOT NULL AND vl.side = 'debit' THEN vl.amount 
                          WHEN v.voucher_guid IS NOT NULL AND vl.side = 'credit' THEN -vl.amount ELSE 0 END), 0) AS closing_balance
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
GROUP BY l.company_id, l.ledger_guid, l.name, l.parent_group, COALESCE(gh.root_primary_group, l.parent_group), l.opening_balance;

-- 2. Compliance & Anomaly Audit Views (analytics schema)

CREATE OR REPLACE VIEW analytics.gst_tax_mismatch WITH (security_invoker = true) AS
WITH party_states AS (
    SELECT 
        l.company_id,
        l.ledger_guid,
        l.name AS party_name,
        l.state AS party_state,
        c.state AS company_state
    FROM tally.ledgers l
    JOIN tally.companies c ON l.company_id = c.company_id
    WHERE l.party_type IN ('Regular', 'Composition')
),
gst_vouchers AS (
    SELECT 
        vl.company_id,
        vl.voucher_guid,
        MAX(CASE WHEN l.tax_subtype IN ('gst_cgst','gst_sgst') OR (l.tax_subtype IS NULL AND (l.name LIKE '%CGST%' OR l.name LIKE '%SGST%')) THEN 1 ELSE 0 END) AS has_intra_tax,
        MAX(CASE WHEN l.tax_subtype = 'gst_igst' OR (l.tax_subtype IS NULL AND l.name LIKE '%IGST%') THEN 1 ELSE 0 END) AS has_inter_tax
    FROM tally.voucher_lines vl
    JOIN tally.ledgers l ON vl.company_id = l.company_id AND vl.ledger_guid = l.ledger_guid
    GROUP BY vl.company_id, vl.voucher_guid
)
SELECT 
    v.company_id,
    v.voucher_guid,
    v.voucher_number,
    v.vch_date,
    v.party_ledger,
    ps.party_state,
    ps.company_state,
    CASE 
        WHEN ps.party_state = ps.company_state AND gv.has_inter_tax = 1 THEN 'IGST applied on Intrastate transaction'
        WHEN ps.party_state != ps.company_state AND gv.has_intra_tax = 1 THEN 'CGST/SGST applied on Interstate transaction'
        ELSE NULL
    END AS mismatch_reason
FROM tally.vouchers v
JOIN party_states ps ON v.company_id = ps.company_id AND v.party_ledger_guid = ps.ledger_guid
JOIN gst_vouchers gv ON v.company_id = gv.company_id AND v.voucher_guid = gv.voucher_guid
WHERE (
    (ps.party_state = ps.company_state AND gv.has_inter_tax = 1)
    OR (ps.party_state != ps.company_state AND gv.has_intra_tax = 1)
);

CREATE OR REPLACE VIEW analytics.tds_no_pan_violations WITH (security_invoker = true) AS
WITH base_expenses AS (
    SELECT vl_base.company_id, vl_base.voucher_guid, SUM(vl_base.amount) AS base_amount
    FROM tally.voucher_lines vl_base
    WHERE vl_base.side = 'debit'
    GROUP BY vl_base.company_id, vl_base.voucher_guid
)
SELECT 
    v.company_id,
    v.voucher_guid,
    v.voucher_number,
    v.vch_date,
    v.party_ledger AS vendor_name,
    vendor.pan AS vendor_pan,
    vl.amount AS tds_deduction_amount,
    (vl.amount / NULLIF(be.base_amount, 0)) * 100 AS effective_tds_rate
FROM tally.voucher_lines vl
JOIN tally.vouchers v ON vl.company_id = v.company_id AND vl.voucher_guid = v.voucher_guid
JOIN tally.ledgers l ON vl.company_id = l.company_id AND vl.ledger_guid = l.ledger_guid
JOIN tally.ledgers vendor ON v.company_id = vendor.company_id AND v.party_ledger_guid = vendor.ledger_guid
LEFT JOIN base_expenses be ON v.company_id = be.company_id AND v.voucher_guid = be.voucher_guid
WHERE l.parent_group = 'Duties & Taxes'
  AND (l.tax_subtype = 'tds' OR l.name LIKE '%TDS%' OR l.name LIKE '%Withholding%')
  AND v.voucher_type IN ('Journal', 'Purchase', 'Payment')
  AND (vendor.pan IS NULL OR vendor.pan = '' OR vendor.pan = 'PANNOTAVAILABLE')
  AND (vl.amount / NULLIF(be.base_amount, 0)) * 100 < 20.00;

CREATE OR REPLACE VIEW analytics.related_party_proxies WITH (security_invoker = true) AS
SELECT 
    l1.company_id,
    l1.name AS vendor_a,
    l2.name AS vendor_b,
    l1.address,
    l1.phone,
    l1.pan
FROM tally.ledgers l1
JOIN tally.ledgers l2 ON l1.company_id = l2.company_id 
  AND l1.ledger_guid < l2.ledger_guid
WHERE NOT l1.is_deleted AND NOT l2.is_deleted
  AND (
      (l1.address = l2.address AND l1.address IS NOT NULL AND l1.address != '')
      OR (l1.phone = l2.phone AND l1.phone IS NOT NULL AND l1.phone != '')
      OR (l1.pan = l2.pan AND l1.pan IS NOT NULL AND l1.pan != '')
  );

CREATE OR REPLACE VIEW analytics.cash_threshold_violations WITH (security_invoker = true) AS
SELECT 
    v.company_id,
    v.vch_date,
    COALESCE(v.party_ledger_guid, v.voucher_guid) AS party_ledger_guid,
    COALESCE(v.party_ledger, 'Direct Cash Expense') AS party_name,
    SUM(vl.amount) AS total_cash_paid_today
FROM tally.voucher_lines vl
JOIN tally.vouchers v ON vl.company_id = v.company_id AND vl.voucher_guid = v.voucher_guid
JOIN tally.ledgers l ON vl.company_id = l.company_id AND vl.ledger_guid = l.ledger_guid
WHERE vl.side = 'credit'
  AND l.parent_group = 'Cash-in-hand'
GROUP BY v.company_id, v.vch_date, COALESCE(v.party_ledger_guid, v.voucher_guid), COALESCE(v.party_ledger, 'Direct Cash Expense')
HAVING SUM(vl.amount) > 10000.00;

CREATE OR REPLACE VIEW analytics.benfords_law_check WITH (security_invoker = true) AS
WITH first_digits AS (
    SELECT 
        company_id,
        ledger_guid,
        ledger_name,
        substring(trunc(abs(amount))::text FROM '^[1-9]') AS first_digit
    FROM tally.voucher_lines
    WHERE amount >= 1.00
)
SELECT 
    company_id,
    ledger_guid,
    ledger_name,
    first_digit::integer AS first_digit,
    COUNT(*) AS digit_occurrence,
    (COUNT(*)::numeric / NULLIF(SUM(COUNT(*)) OVER (PARTITION BY company_id, ledger_guid), 0)) * 100.0 AS occurrence_percentage
FROM first_digits
WHERE first_digit IS NOT NULL
GROUP BY company_id, ledger_guid, ledger_name, first_digit;

CREATE OR REPLACE VIEW analytics.same_day_reversals WITH (security_invoker = true) AS
SELECT 
    vl1.company_id,
    vl1.voucher_guid AS original_voucher_guid,
    vl2.voucher_guid AS reversal_voucher_guid,
    v1.vch_date,
    vl1.ledger_guid,
    vl1.ledger_name,
    vl1.amount
FROM tally.voucher_lines vl1
JOIN tally.voucher_lines vl2 ON vl1.company_id = vl2.company_id
  AND vl1.ledger_guid = vl2.ledger_guid
  AND vl1.amount = vl2.amount
  AND vl1.side = 'debit' AND vl2.side = 'credit'
JOIN tally.vouchers v1 ON vl1.company_id = v1.company_id AND vl1.voucher_guid = v1.voucher_guid
JOIN tally.vouchers v2 ON vl2.company_id = v2.company_id AND vl2.voucher_guid = v2.voucher_guid
WHERE v1.vch_date = v2.vch_date
  AND vl1.voucher_guid < vl2.voucher_guid
  AND NOT v1.is_deleted AND NOT v1.is_cancelled AND NOT v1.is_optional AND NOT v1.is_scenario
  AND NOT v2.is_deleted AND NOT v2.is_cancelled AND NOT v2.is_optional AND NOT v2.is_scenario;

CREATE OR REPLACE VIEW analytics.structured_payments WITH (security_invoker = true) AS
WITH cash_vouchers AS (
    SELECT DISTINCT vl.company_id, vl.voucher_guid
    FROM tally.voucher_lines vl
    JOIN tally.ledgers l ON vl.company_id = l.company_id AND vl.ledger_guid = l.ledger_guid
    WHERE l.parent_group = 'Cash-in-hand'
)
SELECT 
    v1.company_id,
    v1.voucher_guid AS voucher_a,
    v2.voucher_guid AS voucher_b,
    v1.vch_date AS date_a,
    v2.vch_date AS date_b,
    v1.party_ledger_guid,
    v1.party_ledger,
    v1.amount AS amount_a,
    v2.amount AS amount_b,
    (v1.amount + v2.amount) AS aggregate_amount
FROM tally.vouchers v1
JOIN tally.vouchers v2 ON v1.company_id = v2.company_id
  AND v1.party_ledger_guid = v2.party_ledger_guid
  AND v1.voucher_guid < v2.voucher_guid
JOIN cash_vouchers cv1 ON v1.company_id = cv1.company_id AND v1.voucher_guid = cv1.voucher_guid
JOIN cash_vouchers cv2 ON v2.company_id = cv2.company_id AND v2.voucher_guid = cv2.voucher_guid
WHERE abs(v1.vch_date - v2.vch_date) <= 3
  AND v1.amount >= 9000.00 AND v1.amount < 10000.00
  AND v2.amount >= 9000.00 AND v2.amount < 10000.00;
