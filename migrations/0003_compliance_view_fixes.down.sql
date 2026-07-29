-- 0003_compliance_view_fixes.down.sql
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
  AND v.voucher_type = 'Journal'
  AND (vendor.pan IS NULL OR vendor.pan = '' OR vendor.pan = 'PANNOTAVAILABLE')
  AND (vl.amount / NULLIF(be.base_amount, 0)) * 100 < 20.00;

CREATE OR REPLACE VIEW analytics.cash_threshold_violations WITH (security_invoker = true) AS
SELECT 
    v.company_id,
    v.vch_date,
    v.party_ledger_guid,
    v.party_ledger AS party_name,
    SUM(vl.amount) AS total_cash_paid_today
FROM tally.voucher_lines vl
JOIN tally.vouchers v ON vl.company_id = v.company_id AND vl.voucher_guid = v.voucher_guid
JOIN tally.ledgers l ON vl.company_id = l.company_id AND vl.ledger_guid = l.ledger_guid
WHERE vl.side = 'credit'
  AND v.party_ledger_guid IS NOT NULL
  AND l.parent_group = 'Cash-in-hand'
GROUP BY v.company_id, v.vch_date, v.party_ledger_guid, v.party_ledger
HAVING SUM(vl.amount) > 10000.00;
