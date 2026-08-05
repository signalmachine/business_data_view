-- 0010_fix_analytics_postdated_filter.up.sql
-- Update compliance and anomaly audit views in analytics schema to exclude postdated, optional, and cancelled vouchers.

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
WHERE NOT v.is_deleted AND NOT v.is_cancelled AND NOT v.is_optional AND NOT v.is_postdated
  AND (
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
WHERE NOT v.is_deleted AND NOT v.is_cancelled AND NOT v.is_optional AND NOT v.is_postdated
  AND l.parent_group = 'Duties & Taxes'
  AND (l.tax_subtype = 'tds' OR l.name LIKE '%TDS%' OR l.name LIKE '%Withholding%')
  AND v.voucher_type IN ('Journal', 'Purchase', 'Payment')
  AND (vendor.pan IS NULL OR vendor.pan = '' OR vendor.pan = 'PANNOTAVAILABLE')
  AND (vl.amount / NULLIF(be.base_amount, 0)) * 100 < 20.00;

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
WHERE NOT v.is_deleted AND NOT v.is_cancelled AND NOT v.is_optional AND NOT v.is_postdated
  AND vl.side = 'credit'
  AND l.parent_group = 'Cash-in-hand'
GROUP BY v.company_id, v.vch_date, COALESCE(v.party_ledger_guid, v.voucher_guid), COALESCE(v.party_ledger, 'Direct Cash Expense')
HAVING SUM(vl.amount) > 10000.00;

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
  AND NOT v1.is_deleted AND NOT v1.is_cancelled AND NOT v1.is_optional AND NOT v1.is_scenario AND NOT v1.is_postdated
  AND NOT v2.is_deleted AND NOT v2.is_cancelled AND NOT v2.is_optional AND NOT v2.is_scenario AND NOT v2.is_postdated;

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
  AND NOT v1.is_deleted AND NOT v1.is_cancelled AND NOT v1.is_optional AND NOT v1.is_postdated
  AND NOT v2.is_deleted AND NOT v2.is_cancelled AND NOT v2.is_optional AND NOT v2.is_postdated
  AND v1.amount >= 9000.00 AND v1.amount < 10000.00
  AND v2.amount >= 9000.00 AND v2.amount < 10000.00;
