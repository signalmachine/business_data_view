-- 0006_credential_user_id.up.sql
ALTER TABLE tally.connector_credentials
    ADD COLUMN user_id UUID REFERENCES tally.users(id) ON DELETE CASCADE;
