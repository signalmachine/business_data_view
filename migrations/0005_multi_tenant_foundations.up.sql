-- 0005_multi_tenant_foundations.up.sql
-- 1. Company-level last sync timestamp
ALTER TABLE tally.companies
    ADD COLUMN last_synced_at TIMESTAMPTZ;

-- 2. Connector credential human label and expiry
ALTER TABLE tally.connector_credentials
    ADD COLUMN label      TEXT,
    ADD COLUMN expires_at TIMESTAMPTZ;

-- 3. Credential event audit log
CREATE TABLE tally.credential_events (
    id          UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    hashed_key  TEXT        NOT NULL REFERENCES tally.connector_credentials(hashed_key)
                            ON DELETE CASCADE,
    event_type  TEXT        NOT NULL CHECK (event_type IN (
                                'issued', 'first_connected', 'authenticated',
                                'company_bound', 'rotated', 'revoked', 'expired'
                            )),
    occurred_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    metadata    JSONB
);

CREATE INDEX idx_credential_events_key
    ON tally.credential_events(hashed_key, occurred_at DESC);
CREATE INDEX idx_credential_events_event_type
    ON tally.credential_events(event_type, occurred_at DESC);

-- 4. Connector health analytics view
CREATE OR REPLACE VIEW analytics.connector_health WITH (security_invoker = true) AS
SELECT
    COALESCE(c.company_id, cc.company_id)             AS company_id,
    c.display_name,
    c.currently_open,
    c.last_synced_at,
    c.last_seen_in_tally,
    cc.label                                           AS connector_label,
    cc.is_active                                       AS credential_active,
    cc.expires_at                                      AS credential_expires_at,
    CASE
        WHEN cc.hashed_key IS NULL                             THEN 'no_credential'
        WHEN cc.company_id IS NULL                             THEN 'pending_discovery'
        WHEN cc.expires_at IS NOT NULL AND cc.expires_at < now() THEN 'credential_expired'
        WHEN NOT cc.is_active                                  THEN 'credential_revoked'
        WHEN c.last_synced_at IS NULL                          THEN 'never_synced'
        WHEN c.last_synced_at < now() - INTERVAL '24 hours'    THEN 'stale'
        ELSE 'healthy'
    END                                                AS health_status,
    EXTRACT(EPOCH FROM (now() - c.last_synced_at))    AS seconds_since_last_sync
FROM tally.companies c
FULL OUTER JOIN tally.connector_credentials cc
    ON cc.company_id = c.company_id
WHERE c.is_active IS NULL OR c.is_active = TRUE;
