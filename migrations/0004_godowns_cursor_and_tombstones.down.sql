DROP INDEX IF EXISTS tally.idx_godowns_company_alter;

ALTER TABLE tally.godowns
    DROP COLUMN IF EXISTS alter_id,
    DROP COLUMN IF EXISTS deleted_at;
