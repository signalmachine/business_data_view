-- 0005_multi_tenant_foundations.down.sql
DROP VIEW  IF EXISTS analytics.connector_health;
DROP TABLE IF EXISTS tally.credential_events CASCADE;
ALTER TABLE tally.connector_credentials DROP COLUMN IF EXISTS expires_at;
ALTER TABLE tally.connector_credentials DROP COLUMN IF EXISTS label;
ALTER TABLE tally.companies             DROP COLUMN IF EXISTS last_synced_at;
