-- 0007_security_and_scoping.down.sql
ALTER TABLE tally.companies DROP COLUMN IF EXISTS is_demo_visible;
ALTER TABLE tally.users DROP COLUMN IF EXISTS is_admin;
