# Multi-Tenant & Multi-Connector Foundational Additions

**Date:** August 1, 2026
**Status:** Design Approved — Pending Implementation
**Scope:** Schema additions to reinforce multi-tenant, multi-connector architecture foundations.
**Migration:** `migrations/0005_multi_tenant_foundations.up.sql`

> **Note:** This document covers only net-new foundational additions. Issues 1-9 from
> [`code_review_7.md`](file:///D:/TALLY_PROJECTS/business_data_view/docs/reviews/code_review_7.md)
> are tracked separately and must be resolved concurrently.

---

## Context

The current codebase has solid multi-tenant foundations — RLS isolation, per-company sync
cursors, credential hashing, and owner scoping are all in place. As the system scales to
support multiple business clients each running their own `tally_connector.exe` from
different locations, four small schema additions will prevent operational pain that is
disproportionately expensive to retrofit once tenants are live and data is flowing.

None of these additions change existing behaviour. They add new columns and one new table
that the application can populate incrementally.

---

## Addition 1 — `last_synced_at` on `tally.companies`

### Rationale

`tally.companies` currently has `last_seen_in_tally` (when Tally Prime last reported the
company as open) and `currently_open` (whether Tally is running). Neither answers the
operational question: **"When did this company last successfully sync data to the server?"**

With multiple business clients active, this question becomes the primary health indicator.
Without it, answering "which clients have not synced in 3 days?" requires a correlated
subquery across `tally.sync_runs` per company — a complex, slow query that will be written
ad-hoc in the REPL rather than available as a reliable data point.

A single `TIMESTAMPTZ` column, updated on every successful ingestion, is a primitive that
surfaces in dashboards, health checks, and alert logic.

### What Already Exists

`tally.sync_cursors` has a `last_synced_at` per `(company_id, record_type)`. This is
record-type granular and requires joining across multiple rows per company to derive a
single "last activity" timestamp for the company as a whole.

### Schema Change

```sql
ALTER TABLE tally.companies
    ADD COLUMN last_synced_at TIMESTAMPTZ;
```

`NULL` means the company has never completed a successful sync. This is the correct
default — it distinguishes "never synced" from any timestamp.

### Required Go Changes

In `internal/handler/ingestion.go`, after a successful voucher or master ingestion batch
is committed, update `last_synced_at`:

```go
// After successful WithTenantTx commit — runs against pool directly, outside the
// data transaction, following the same pattern as sync run status updates (Rule 8).
// tally.companies is NOT RLS-protected (no ENABLE ROW LEVEL SECURITY in the schema),
// so WithTenantTx is neither required nor appropriate here. The pool.Exec pattern
// also ensures this write survives any prior transaction rollback.
if _, err := pool.Exec(ctx, `
    UPDATE tally.companies
    SET last_synced_at = now()
    WHERE company_id = $1
`, companyID); err != nil {
    log.Printf("warn: failed to update last_synced_at for company %s: %v", companyID, err)
}
```

The error is logged as a warning rather than returned. `last_synced_at` is an
observability timestamp, not a financial integrity value — a failed write must not abort
the ingestion response. It must not be silently discarded either.

---

## Addition 2 — `label` and `expires_at` on `tally.connector_credentials`

### Rationale

#### `label TEXT`

`tally.connector_credentials` currently stores only `hashed_key`, `company_id`,
`is_active`, and `created_at`. When an operator manages 15 connectors, the only way to
identify which credential belongs to which business location is via the `company_id` UUID
— which requires a join and is meaningless before company discovery completes (when
`company_id` is still `NULL`).

A `label` column — `"Mumbai Head Office"`, `"Delhi Branch"`, `"Pune Warehouse"` — is set
at credential creation time by the admin and provides immediate human context without
requiring a database join. This is essential for operational clarity and for the admin
API to return meaningful data to any future management UI.

#### `expires_at TIMESTAMPTZ`

API key rotation is a security hygiene requirement that becomes non-negotiable in a
multi-tenant context. The column is added now but enforcement is optional — you can
start enforcing expiry at any point by adding a check in the auth middleware without
another migration. Adding it after connectors are live means coordinating a rotation
across every active business location simultaneously, which is a painful operational event.

### Schema Change

```sql
ALTER TABLE tally.connector_credentials
    ADD COLUMN label      TEXT,
    ADD COLUMN expires_at TIMESTAMPTZ;
```

Both columns are nullable. `label` is set at creation; `expires_at` defaults to `NULL`
(no expiry) until an expiry policy is adopted.

### Required Go Changes

**`internal/handler/admin.go` — `PostAdminCredentials`:**

Accept an optional `label` and `expires_at` in the request body and persist them:

```go
type createCredReq struct {
    Label     string `json:"label"`
    ExpiresAt string `json:"expires_at,omitempty"` // RFC3339, optional
}
```

```sql
-- Extend the existing INSERT to include the new columns.
-- is_active is explicit (not relying on DEFAULT) to match the current handler pattern.
INSERT INTO tally.connector_credentials (hashed_key, is_active, label, expires_at)
VALUES ($1, TRUE, $2, $3)
ON CONFLICT (hashed_key) DO UPDATE SET
    company_id = EXCLUDED.company_id,
    is_active = TRUE,
    label = COALESCE(EXCLUDED.label, tally.connector_credentials.label),
    expires_at = COALESCE(EXCLUDED.expires_at, tally.connector_credentials.expires_at)
```

**Auth middleware — when credential expiry enforcement is adopted (future):**

```go
if cred.ExpiresAt != nil && time.Now().After(*cred.ExpiresAt) {
    http.Error(w, "connector credential expired", http.StatusUnauthorized)
    return
}
```

---

## Addition 3 — `tally.credential_events` Audit Table

### Rationale

This is the addition with the highest long-term value and the hardest to retrofit.

When a business client reports "our sync stopped working," the diagnostic questions are:
- When did the connector last successfully authenticate?
- Was the credential ever revoked and re-issued?
- Did the connector bind to the correct company on first discovery?

None of these questions can be answered from the current schema. `tally.sync_runs` records
ingestion activity but not authentication events. `tally.connector_credentials` records
the current state but not the history of changes.

Without this table, every multi-tenant support incident becomes a manual log-scraping
exercise. With it, the answer to "what happened to this connector?" is a single query.

### Schema Change

```sql
CREATE TABLE tally.credential_events (
    id          UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    hashed_key  TEXT        NOT NULL REFERENCES tally.connector_credentials(hashed_key)
                            ON DELETE CASCADE,
    event_type  TEXT        NOT NULL CHECK (event_type IN (
                                'issued',
                                'first_connected',
                                'authenticated',
                                'company_bound',
                                'rotated',
                                'revoked',
                                'expired'
                            )),
    occurred_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    metadata    JSONB
);

CREATE INDEX idx_credential_events_key
    ON tally.credential_events(hashed_key, occurred_at DESC);
CREATE INDEX idx_credential_events_event_type
    ON tally.credential_events(event_type, occurred_at DESC);
```

### Event Type Definitions

| Event Type | When It Fires |
|---|---|
| `issued` | Admin calls `POST /api/admin/credentials` |
| `first_connected` | Connector authenticates for the first time (company_id was NULL) |
| `authenticated` | Connector authenticates successfully on a subsequent request |
| `company_bound` | `company_id` is set on the credential after discovery |
| `rotated` | Old key is revoked and a new key is issued for the same company |
| `revoked` | `is_active` set to `FALSE` by an admin |
| `expired` | Auth middleware rejects the key because `expires_at` has passed |

> **Throttling `authenticated` events:** Log at most once per sync cycle, not per HTTP
> request, to avoid table bloat. The auth cache (`auth.ClearKeyCache`) provides a natural
> throttle point — log the event only when the cache misses and hits the database.

### `metadata` JSONB Examples

```json
// company_bound event
{ "company_id": "uuid...", "tally_guid": "...", "display_name": "ABC Traders" }

// revoked event
{ "revoked_by": "admin_user_id", "reason": "key compromise" }
```

### Required Go Changes

**`internal/auth/` — credential resolution:**

```go
func logCredentialEvent(
    ctx context.Context,
    pool *pgxpool.Pool,
    hashedKey, eventType string,
    metadata any,
) {
    metaJSON, _ := json.Marshal(metadata)
    // Error intentionally not propagated — event logging must never block
    // the primary authentication path. This is observability telemetry,
    // not financial arithmetic, and is a justified exception to Rule 5.
    _, _ = pool.Exec(ctx, `
        INSERT INTO tally.credential_events (hashed_key, event_type, metadata)
        VALUES ($1, $2, $3)
    `, hashedKey, eventType, metaJSON)
}
```

**`internal/handler/admin.go` — `PostAdminCredentials`:**

Log an `issued` event immediately after credential insertion:

```go
logCredentialEvent(ctx, pool, hashedKey, "issued", map[string]any{
    "label": req.Label,
})
```

---

## Addition 4 — `analytics.connector_health` View

### Rationale

With multiple connectors active, the most common operational query is:
**"What is the current sync health of each connected business?"**

Answering it requires joining `tally.companies`, `tally.connector_credentials`, and the
new `last_synced_at` column with conditional logic. A view makes it a single `SELECT *`
for both the admin API and the REPL.

### Schema Change

```sql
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
        -- No credential row at all (FULL JOIN produced NULL cc)
        WHEN cc.hashed_key IS NULL                             THEN 'no_credential'
        -- Credential exists but company not yet discovered
        WHEN cc.company_id IS NULL                             THEN 'pending_discovery'
        -- Credential expired
        WHEN cc.expires_at IS NOT NULL AND cc.expires_at < now() THEN 'credential_expired'
        -- Credential explicitly revoked (NOT NULL-safe: cc.is_active is NOT NULL)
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
```

`WITH (security_invoker = true)` is mandatory per **Rule 39** of AGENTS.md — this view
queries `tally.companies` which is owner-scoped, and RLS on the underlying tables must
be respected. `FULL OUTER JOIN` ensures pre-discovery credentials (`cc.company_id IS NULL`)
are included in health monitoring.

### Health Status Values

| Status | Meaning |
|---|---|
| `no_credential` | Company exists in `tally.companies` but has no credential row |
| `pending_discovery` | Credential issued but Tally company not yet discovered (`company_id` is NULL) |
| `credential_expired` | `expires_at` is set and is in the past |
| `credential_revoked` | `is_active = FALSE` — connector is explicitly blocked |
| `never_synced` | Company discovered, credential active, but no successful sync completed yet |
| `stale` | Last sync more than 24 hours ago |
| `healthy` | Synced within the last 24 hours |

The 24-hour threshold is configurable by editing only this view — no migration required.

---

## Complete Migration

### Up: `migrations/0005_multi_tenant_foundations.up.sql`

```sql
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
```

### Down: `migrations/0005_multi_tenant_foundations.down.sql`

```sql
DROP VIEW  IF EXISTS analytics.connector_health;
DROP TABLE IF EXISTS tally.credential_events CASCADE;
ALTER TABLE tally.connector_credentials DROP COLUMN IF EXISTS expires_at;
ALTER TABLE tally.connector_credentials DROP COLUMN IF EXISTS label;
ALTER TABLE tally.companies             DROP COLUMN IF EXISTS last_synced_at;
```

---

## Go Changes Summary

| File | Change Required |
|---|---|
| `internal/handler/ingestion.go` | Update `last_synced_at` on successful voucher / master batch commit and tombstone reconciliation |
| `internal/handler/admin.go` | Accept `label` + `expires_at` (with RFC3339 validation) in `PostAdminCredentials`; log `issued` event |
| `internal/auth/` | Log `authenticated`, `first_connected`, `company_bound` events at credential resolution |

---

## What This Does NOT Change

- **Existing RLS policies** — no new tables require RLS; `tally.credential_events` is
  keyed on `hashed_key` (not `company_id`) and access is controlled at the API layer.
  However, any admin API endpoint that queries `tally.credential_events` MUST join
  through `tally.connector_credentials → tally.companies` and filter by
  `owner_user_id = <authenticated user>` to prevent one tenant's admin from reading
  another tenant's credential event history.
- **Existing sync cursor behaviour** — `tally.sync_cursors.last_synced_at` (per record
  type) is unchanged; the new column on `tally.companies` is a company-level aggregate.
- **Existing connector authentication flow** — all changes are purely additive; no
  existing code paths are modified, only extended.

---

*End of Document.*
