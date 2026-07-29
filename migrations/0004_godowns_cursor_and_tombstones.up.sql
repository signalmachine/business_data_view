ALTER TABLE tally.godowns
    ADD COLUMN alter_id BIGINT NOT NULL DEFAULT 0,
    ADD COLUMN deleted_at TIMESTAMPTZ;

CREATE INDEX idx_godowns_company_alter ON tally.godowns(company_id, alter_id);
