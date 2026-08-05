DROP TRIGGER IF EXISTS trg_voucher_balance_check_insert ON tally.voucher_lines;
DROP TRIGGER IF EXISTS trg_voucher_balance_check_update ON tally.voucher_lines;
DROP TRIGGER IF EXISTS trg_voucher_balance_check_delete ON tally.voucher_lines;
DROP TRIGGER IF EXISTS trg_voucher_balance_check ON tally.voucher_lines;
DROP FUNCTION IF EXISTS tally.fn_check_voucher_balance();
DROP TRIGGER IF EXISTS trg_auto_grant_company_owner ON tally.companies;
DROP FUNCTION IF EXISTS tally.fn_auto_grant_company_owner();

DROP VIEW IF EXISTS analytics.unbalanced_vouchers;
DROP VIEW IF EXISTS analytics.orphan_voucher_lines;

DROP TABLE IF EXISTS tally.voucher_batch_allocations CASCADE;
DROP TABLE IF EXISTS tally.voucher_inventory_lines CASCADE;
DROP TABLE IF EXISTS tally.voucher_cost_centers CASCADE;
DROP TABLE IF EXISTS tally.voucher_bill_allocations CASCADE;
DROP TABLE IF EXISTS tally.voucher_lines CASCADE;
DROP TABLE IF EXISTS tally.vouchers CASCADE;
DROP TABLE IF EXISTS tally.stock_items CASCADE;
DROP TABLE IF EXISTS tally.godowns CASCADE;
DROP TABLE IF EXISTS tally.ledgers CASCADE;
DROP TABLE IF EXISTS tally.groups CASCADE;

DROP TABLE IF EXISTS tally.voucher_alteration_log CASCADE;
DROP TABLE IF EXISTS tally.validation_skips CASCADE;
DROP TABLE IF EXISTS tally.tombstone_log CASCADE;
DROP TABLE IF EXISTS tally.sync_run_fiscal_years CASCADE;
DROP TABLE IF EXISTS tally.sync_runs CASCADE;
DROP TABLE IF EXISTS tally.fiscal_year_sync_state CASCADE;
DROP TABLE IF EXISTS tally.sync_cursors CASCADE;
DROP TABLE IF EXISTS tally.connector_credentials CASCADE;
DROP TABLE IF EXISTS tally.company_access CASCADE;
DROP TABLE IF EXISTS tally.companies CASCADE;
DROP TABLE IF EXISTS tally.users CASCADE;

DROP SCHEMA IF EXISTS reports CASCADE;
DROP SCHEMA IF EXISTS analytics CASCADE;
DROP SCHEMA IF EXISTS tally CASCADE;
