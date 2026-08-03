-- 0006_credential_user_id.down.sql
ALTER TABLE tally.connector_credentials
    DROP COLUMN IF EXISTS user_id;
