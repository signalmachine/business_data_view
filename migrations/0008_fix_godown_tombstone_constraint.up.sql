-- 0008_fix_godown_tombstone_constraint.up.sql
ALTER TABLE tally.tombstone_log DROP CONSTRAINT IF EXISTS tombstone_log_record_type_check;
ALTER TABLE tally.tombstone_log ADD CONSTRAINT tombstone_log_record_type_check 
    CHECK (record_type IN ('voucher','ledger','group','stock_item','godown'));
