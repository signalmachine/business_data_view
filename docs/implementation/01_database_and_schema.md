# Phase 1: Database & Schema Design

This phase sets up the core multi-tenant relational schema in PostgreSQL and defines the Go connection pooling layer using native `pgx/v5`. The relational model is the primary representation of the ledger domain; all application code is built around it.

---

## 1. Database Driver & Connection Pooling (Go)

We define a unified native `pgx/v5` `DBTX` interface:
* Uses native `github.com/jackc/pgx/v5` and `github.com/jackc/pgx/v5/pgxpool` (`*pgxpool.Pool` and `pgx.Tx`) to support binary protocol performance, pipeline mode, and high-throughput `pgx.CopyFrom` bulk voucher ingestion.

### 1.1 SQL Store Initialization
Create [internal/store/store.go](file:///d:/TALLY_PROJECTS/business_data_view/internal/store/store.go):
```go
package store

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// DBTX is the common interface satisfied by *pgxpool.Pool and pgx.Tx.
type DBTX interface {
	Exec(ctx context.Context, sql string, arguments ...any) (pgconn.CommandTag, error)
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
	CopyFrom(ctx context.Context, tableName pgx.Identifier, columnNames []string, rowSrc pgx.CopyFromSource) (int64, error)
}

type Store struct {
	pool *pgxpool.Pool
}

func New(ctx context.Context, dsn string) (*Store, error) {
	config, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, err
	}

	// Production connection pooling defaults
	config.MaxConns = 25
	config.MinConns = 5
	config.MaxConnLifetime = 30 * time.Minute
	config.MaxConnIdleTime = 10 * time.Minute

	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		return nil, err
	}

	if err := pool.Ping(ctx); err != nil {
		return nil, err
	}

	return &Store{pool: pool}, nil
}
```

---

## 2. Relational Database Schema (PostgreSQL)

All application tables reside in the `tally` schema. Every data table uses a composite primary key starting with `company_id` to enforce multi-tenant partitioning. All money and quantities are stored as `NUMERIC(28,10)` to prevent precision loss.

### 2.1 Schema Definition SQL
Create the first migration file `/migrations/0001_init.up.sql`:

```sql
CREATE SCHEMA IF NOT EXISTS tally;
CREATE SCHEMA IF NOT EXISTS analytics;
CREATE SCHEMA IF NOT EXISTS reports;

-- 0. Database Role Provisioning & Privileges
-- Owner role for running migrations (bypasses RLS by nature of table ownership)
CREATE ROLE migrator LOGIN PASSWORD 'migrator_pass' NOSUPERUSER;

-- Application runtime role used by finance_server (enforces RLS strictly)
CREATE ROLE app_user LOGIN PASSWORD 'app_pass' NOSUPERUSER NOBYPASSRLS;
GRANT USAGE ON SCHEMA tally, reports, analytics TO app_user;
GRANT SELECT, INSERT, UPDATE, DELETE ON ALL TABLES IN SCHEMA tally TO app_user;
GRANT SELECT ON ALL TABLES IN SCHEMA reports, analytics TO app_user;
GRANT USAGE, SELECT ON ALL SEQUENCES IN SCHEMA tally TO app_user;

-- Ensure future tables created by migrator automatically grant permissions to app_user
ALTER DEFAULT PRIVILEGES FOR ROLE migrator IN SCHEMA tally
  GRANT SELECT, INSERT, UPDATE, DELETE ON TABLES TO app_user;
ALTER DEFAULT PRIVILEGES FOR ROLE migrator IN SCHEMA reports
  GRANT SELECT ON TABLES TO app_user;
ALTER DEFAULT PRIVILEGES FOR ROLE migrator IN SCHEMA analytics
  GRANT SELECT ON TABLES TO app_user;

-- 0.1 User Account Table
CREATE TABLE tally.users (
    id            UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    email         TEXT        NOT NULL UNIQUE,
    password_hash TEXT        NOT NULL,
    full_name     TEXT        NOT NULL,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- 1. Control/Tenant Configuration Tables
CREATE TABLE tally.companies (
    company_id             UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    display_name           TEXT        NOT NULL,
    tally_guid             TEXT        NOT NULL UNIQUE, -- Tally's company GUID
    gstin                  TEXT,
    pan                    TEXT,
    tally_company_number   TEXT,
    books_begin_from       DATE,
    is_active              BOOLEAN     NOT NULL DEFAULT TRUE,
    currently_open         BOOLEAN     NOT NULL DEFAULT FALSE,
    last_seen_in_tally     TIMESTAMPTZ,
    gstin_backfilled       BOOLEAN     NOT NULL DEFAULT FALSE,
    owner_user_id          UUID        NOT NULL REFERENCES tally.users(id), -- Ties to auth/reporting app user
    registered_at          TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Multi-user access and sharing junction table (Single Source of Truth for company permissions)
CREATE TABLE tally.company_access (
    company_id UUID        NOT NULL REFERENCES tally.companies(company_id) ON DELETE CASCADE,
    user_id    UUID        NOT NULL REFERENCES tally.users(id) ON DELETE CASCADE,
    role       TEXT        NOT NULL DEFAULT 'viewer' CHECK (role IN ('owner','editor','viewer')),
    invited_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (company_id, user_id)
);

-- Trigger to guarantee company creator is automatically granted 'owner' role in company_access
CREATE OR REPLACE FUNCTION tally.fn_auto_grant_company_owner()
RETURNS TRIGGER AS $$
BEGIN
    INSERT INTO tally.company_access (company_id, user_id, role)
    VALUES (NEW.company_id, NEW.owner_user_id, 'owner')
    ON CONFLICT (company_id, user_id) DO UPDATE SET role = 'owner';
    RETURN NEW;
END;
$$ LANGUAGE plpgsql SECURITY DEFINER;

CREATE TRIGGER trg_auto_grant_company_owner
AFTER INSERT ON tally.companies
FOR EACH ROW EXECUTE FUNCTION tally.fn_auto_grant_company_owner();

-- Table for storing hashed connector API keys mapped to companies
CREATE TABLE tally.connector_credentials (
    hashed_key             TEXT        PRIMARY KEY,
    company_id             UUID        NOT NULL REFERENCES tally.companies(company_id) ON DELETE CASCADE,
    is_active              BOOLEAN     NOT NULL DEFAULT TRUE,
    created_at             TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Tracks high-water mark AlterID cursors PER MASTER TYPE (vouchers, ledgers, stock_items, etc.)
CREATE TABLE tally.sync_cursors (
    company_id     UUID        NOT NULL REFERENCES tally.companies(company_id) ON DELETE CASCADE,
    record_type    TEXT        NOT NULL CHECK (record_type IN ('voucher','ledger','stock_item','godown','group')),
    last_alter_id  BIGINT      NOT NULL DEFAULT 0,
    last_synced_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (company_id, record_type)
);

-- Per fiscal year: tracks tombstone sweep scheduling for historical years
CREATE TABLE tally.fiscal_year_sync_state (
    company_id              UUID        NOT NULL REFERENCES tally.companies(company_id) ON DELETE CASCADE,
    fiscal_year             TEXT        NOT NULL,   -- 'FY2024'
    fy_start                DATE        NOT NULL,
    fy_end                  DATE        NOT NULL,
    last_key_count          INT         NOT NULL DEFAULT 0,
    last_tombstone_sweep_at TIMESTAMPTZ,
    is_fully_backfilled     BOOLEAN     NOT NULL DEFAULT FALSE,
    PRIMARY KEY (company_id, fiscal_year)
);

-- Tracks historical sync run metadata and status
CREATE TABLE tally.sync_runs (
    id                  BIGINT      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    run_token           TEXT        NOT NULL UNIQUE,
    company_id          UUID        NOT NULL REFERENCES tally.companies(company_id) ON DELETE CASCADE,
    run_type            TEXT        NOT NULL CHECK (run_type IN ('backfill','incremental','master','tombstone')),
    fiscal_year         TEXT,
    started_at          TIMESTAMPTZ NOT NULL,
    finished_at         TIMESTAMPTZ,
    status              TEXT        NOT NULL DEFAULT 'running' CHECK (status IN ('running','reconciling','committed','failed','guard_tripped')),
    rows_upserted       INT         NOT NULL DEFAULT 0,
    rows_tombstoned     INT         NOT NULL DEFAULT 0,
    rows_skipped        INT         NOT NULL DEFAULT 0,
    alter_id_before     BIGINT      NOT NULL DEFAULT 0,
    alter_id_after      BIGINT      NOT NULL DEFAULT 0,
    verification_status TEXT        NOT NULL DEFAULT 'unverified' CHECK (verification_status IN ('unverified','verified','mismatch','skipped','failed')),
    error_detail        TEXT
);

-- Junction table for incremental runs touching multiple fiscal years
CREATE TABLE tally.sync_run_fiscal_years (
    run_id      BIGINT  NOT NULL REFERENCES tally.sync_runs(id) ON DELETE CASCADE,
    fiscal_year TEXT    NOT NULL,
    PRIMARY KEY (run_id, fiscal_year)
);

CREATE TABLE tally.tombstone_log (
    id           BIGINT      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    company_id   UUID        NOT NULL REFERENCES tally.companies(company_id) ON DELETE CASCADE,
    fiscal_year  TEXT        NOT NULL,
    record_type  TEXT        NOT NULL CHECK (record_type IN ('voucher','ledger','group','stock_item')),
    record_guid  UUID        NOT NULL,
    sync_run_id  BIGINT      NOT NULL REFERENCES tally.sync_runs(id) ON DELETE CASCADE,
    detected_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE tally.validation_skips (
    id          BIGINT      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    sync_run_id BIGINT      NOT NULL REFERENCES tally.sync_runs(id) ON DELETE CASCADE,
    record_guid UUID        NOT NULL,
    reason      TEXT        NOT NULL,
    resolved    BOOLEAN     NOT NULL DEFAULT FALSE,
    detected_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE tally.voucher_alteration_log (
    id              BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    company_id      UUID        NOT NULL REFERENCES tally.companies(company_id) ON DELETE CASCADE,
    voucher_guid    UUID        NOT NULL,
    alter_id_before BIGINT      NOT NULL,
    alter_id_after  BIGINT      NOT NULL,
    field_changed   TEXT        NOT NULL, -- 'amount', 'vch_date', 'party_ledger', 'is_deleted'
    old_value       TEXT,
    new_value       TEXT,
    detected_at     TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- 2. Master Data Tables (Multi-Tenant, Multi-Source)
CREATE TABLE tally.groups (
    company_id       UUID           NOT NULL REFERENCES tally.companies(company_id) ON DELETE CASCADE,
    group_guid       UUID           NOT NULL,
    alter_id         BIGINT         NOT NULL DEFAULT 0,
    name             TEXT           NOT NULL,
    parent           TEXT,
    primary_group    TEXT,
    is_revenue       BOOLEAN        NOT NULL DEFAULT FALSE,
    is_deleted       BOOLEAN        NOT NULL DEFAULT FALSE,
    deleted_at       TIMESTAMPTZ,
    PRIMARY KEY (company_id, group_guid)
);

CREATE TABLE tally.ledgers (
    company_id       UUID           NOT NULL REFERENCES tally.companies(company_id) ON DELETE CASCADE,
    ledger_guid      UUID           NOT NULL,
    data_source      TEXT           NOT NULL DEFAULT 'tally' CHECK (data_source IN ('tally','stripe','shopify','bank_feed','manual')),
    metadata         JSONB,         -- Holds source-specific arbitrary fields (e.g. Stripe Customer ID)
    alter_id         BIGINT         NOT NULL DEFAULT 0, -- 0 for non-cursor sources
    name             TEXT           NOT NULL,
    parent_group     TEXT,
    tax_subtype      TEXT           CHECK (tax_subtype IN ('gst_cgst','gst_sgst','gst_igst','tds','tcs') OR tax_subtype IS NULL),
    opening_balance  NUMERIC(28,10) NOT NULL DEFAULT 0,
    is_billwise      BOOLEAN        NOT NULL DEFAULT FALSE,
    is_costcentre    BOOLEAN        NOT NULL DEFAULT FALSE,
    gstin            TEXT,
    pan              TEXT,
    state            TEXT,
    country          TEXT,
    address          TEXT,
    phone            TEXT,
    party_type       TEXT,          -- e.g. 'Regular', 'Composition', 'Consumer'
    credit_limit     NUMERIC(28,10),
    is_deleted       BOOLEAN        NOT NULL DEFAULT FALSE,
    deleted_at       TIMESTAMPTZ,
    PRIMARY KEY (company_id, ledger_guid)
);

CREATE TABLE tally.godowns (
    company_id   UUID           NOT NULL REFERENCES tally.companies(company_id) ON DELETE CASCADE,
    godown_guid  UUID           NOT NULL,
    name         TEXT           NOT NULL,
    parent       TEXT,
    is_deleted   BOOLEAN        NOT NULL DEFAULT FALSE,
    PRIMARY KEY (company_id, godown_guid)
);

CREATE TABLE tally.stock_items (
    company_id       UUID           NOT NULL REFERENCES tally.companies(company_id) ON DELETE CASCADE,
    item_guid        UUID           NOT NULL,
    alter_id         BIGINT         NOT NULL DEFAULT 0,
    name             TEXT           NOT NULL,
    parent_group     TEXT,
    base_units       TEXT,
    opening_balance  NUMERIC(28,10) NOT NULL DEFAULT 0, -- Quantity
    opening_value    NUMERIC(28,10) NOT NULL DEFAULT 0, -- Monetary value
    is_deleted       BOOLEAN        NOT NULL DEFAULT FALSE,
    deleted_at       TIMESTAMPTZ,
    PRIMARY KEY (company_id, item_guid)
);

-- 3. Double-Entry Transactions (OLTP Write Path - Multi-Source Unified Ledger)
CREATE TABLE tally.vouchers (
    company_id           UUID           NOT NULL REFERENCES tally.companies(company_id) ON DELETE CASCADE,
    voucher_guid         UUID           NOT NULL,
    data_source          TEXT           NOT NULL DEFAULT 'tally' CHECK (data_source IN ('tally','stripe','shopify','bank_feed','manual')),
    metadata             JSONB,         -- Holds source-specific arbitrary metadata (e.g. Stripe Charge ID, Shopify Order ID)
    alter_id             BIGINT         NOT NULL DEFAULT 0, -- Specific to Tally/cursor sync; 0 for non-cursor sources
    fiscal_year          TEXT           NOT NULL, -- e.g. 'FY2025'
    voucher_number       TEXT,
    voucher_type         TEXT           NOT NULL,
    vch_date             DATE           NOT NULL,
    party_ledger         TEXT,
    party_ledger_guid    UUID,          -- Stable UUID reference to tally.ledgers(company_id, ledger_guid)
    amount               NUMERIC(28,10) NOT NULL CHECK (amount >= 0), -- Total voucher amount (unsigned positive)
    narration            TEXT,
    is_postdated         BOOLEAN        NOT NULL DEFAULT FALSE,
    is_scenario          BOOLEAN        NOT NULL DEFAULT FALSE,
    is_optional          BOOLEAN        NOT NULL DEFAULT FALSE,
    is_cancelled         BOOLEAN        NOT NULL DEFAULT FALSE,
    is_deleted           BOOLEAN        NOT NULL DEFAULT FALSE,
    original_invoice_no  TEXT,
    original_invoice_date DATE,
    pulled_at            TIMESTAMPTZ    NOT NULL DEFAULT now(),
    PRIMARY KEY (company_id, voucher_guid)
);

CREATE TABLE tally.voucher_lines (
    company_id         UUID           NOT NULL REFERENCES tally.companies(company_id) ON DELETE CASCADE,
    voucher_guid       UUID           NOT NULL,
    line_order         INT            NOT NULL,
    ledger_guid        UUID           NOT NULL, -- Intentionally no hard FK constraint to allow async master sync
    ledger_name        TEXT           NOT NULL, -- Cached for performance / offline fallback
    amount             NUMERIC(28,10) NOT NULL CHECK (amount >= 0), -- Unsigned positive numeric value
    is_deemed_positive BOOLEAN        NOT NULL DEFAULT TRUE,
    side               TEXT           NOT NULL CHECK (side IN ('debit','credit')),
    narration          TEXT,
    bankers_date       DATE,                    -- Tally clearing date
    currency_symbol    TEXT,
    exchange_rate      NUMERIC(28,10),
    foreign_amount     NUMERIC(28,10),
    PRIMARY KEY (company_id, voucher_guid, line_order),
    FOREIGN KEY (company_id, voucher_guid) REFERENCES tally.vouchers(company_id, voucher_guid) ON DELETE CASCADE
);

CREATE TABLE tally.voucher_bill_allocations (
    company_id    UUID           NOT NULL REFERENCES tally.companies(company_id) ON DELETE CASCADE,
    voucher_guid  UUID           NOT NULL,
    line_order    INT            NOT NULL,
    alloc_order   INT            NOT NULL,
    bill_name     TEXT           NOT NULL,
    bill_type     TEXT           NOT NULL, -- New Ref, Agst Ref, Advance, On Account
    amount        NUMERIC(28,10) NOT NULL,
    credit_period TEXT,
    PRIMARY KEY (company_id, voucher_guid, line_order, alloc_order),
    FOREIGN KEY (company_id, voucher_guid, line_order) REFERENCES tally.voucher_lines(company_id, voucher_guid, line_order) ON DELETE CASCADE
);

CREATE TABLE tally.voucher_cost_centers (
    company_id   UUID           NOT NULL REFERENCES tally.companies(company_id) ON DELETE CASCADE,
    voucher_guid UUID           NOT NULL,
    line_order   INT            NOT NULL,
    cc_name      TEXT           NOT NULL,
    cc_category  TEXT           NOT NULL DEFAULT 'Primary Cost Category',
    amount       NUMERIC(28,10) NOT NULL,
    PRIMARY KEY (company_id, voucher_guid, line_order, cc_name),
    FOREIGN KEY (company_id, voucher_guid, line_order) REFERENCES tally.voucher_lines(company_id, voucher_guid, line_order) ON DELETE CASCADE
);

CREATE TABLE tally.voucher_inventory_lines (
    company_id      UUID           NOT NULL REFERENCES tally.companies(company_id) ON DELETE CASCADE,
    voucher_guid    UUID           NOT NULL,
    inventory_order INT            NOT NULL,
    item_guid       UUID           NOT NULL, -- Stable UUID reference to tally.stock_items
    stock_item_name TEXT           NOT NULL, -- Cached for performance / offline fallback
    billed_qty      NUMERIC(28,10) NOT NULL,
    actual_qty      NUMERIC(28,10) NOT NULL DEFAULT 0,
    rate_amount     NUMERIC(28,10),
    rate_unit       TEXT,
    amount          NUMERIC(28,10) NOT NULL,
    is_deemed_positive BOOLEAN     NOT NULL DEFAULT TRUE,
    PRIMARY KEY (company_id, voucher_guid, inventory_order),
    FOREIGN KEY (company_id, voucher_guid) REFERENCES tally.vouchers(company_id, voucher_guid) ON DELETE CASCADE
);

CREATE TABLE tally.voucher_batch_allocations (
    company_id      UUID           NOT NULL REFERENCES tally.companies(company_id) ON DELETE CASCADE,
    voucher_guid    UUID           NOT NULL,
    inventory_order INT            NOT NULL,
    batch_name      TEXT           NOT NULL,
    mfg_date        DATE,
    expiry_date     DATE,
    actual_qty      NUMERIC(28,10) NOT NULL DEFAULT 0,
    billed_qty      NUMERIC(28,10) NOT NULL DEFAULT 0,
    amount          NUMERIC(28,10) NOT NULL DEFAULT 0,
    godown_name     TEXT,
    PRIMARY KEY (company_id, voucher_guid, inventory_order, batch_name),
    FOREIGN KEY (company_id, voucher_guid, inventory_order) REFERENCES tally.voucher_inventory_lines(company_id, voucher_guid, inventory_order) ON DELETE CASCADE
);

-- 4. Operational Integrity & Diagnostic Views
CREATE OR REPLACE VIEW analytics.orphan_voucher_lines AS
SELECT vl.company_id, vl.voucher_guid, vl.ledger_guid, vl.ledger_name
FROM tally.voucher_lines vl
LEFT JOIN tally.ledgers l
  ON l.company_id = vl.company_id AND l.ledger_guid = vl.ledger_guid
WHERE l.ledger_guid IS NULL;

CREATE OR REPLACE VIEW analytics.unbalanced_vouchers AS
SELECT v.company_id, v.voucher_guid,
       SUM(CASE WHEN vl.side = 'debit' THEN vl.amount ELSE -vl.amount END) AS imbalance
FROM tally.vouchers v
JOIN tally.voucher_lines vl
  ON v.company_id = vl.company_id AND v.voucher_guid = vl.voucher_guid
GROUP BY v.company_id, v.voucher_guid
HAVING SUM(CASE WHEN vl.side = 'debit' THEN vl.amount ELSE -vl.amount END) <> 0;

-- 5. DB-Level Double-Entry Balance Constraint Trigger
CREATE OR REPLACE FUNCTION tally.fn_check_voucher_balance() RETURNS TRIGGER AS $$
DECLARE
    unbalanced_guid UUID;
    imbalance NUMERIC(28,10);
BEGIN
    -- Evaluate double-entry balance strictly for vouchers modified in the statement
    SELECT vl.voucher_guid, SUM(CASE WHEN vl.side = 'debit' THEN vl.amount ELSE -vl.amount END)
    INTO unbalanced_guid, imbalance
    FROM tally.voucher_lines vl
    WHERE vl.voucher_guid IN (
        SELECT voucher_guid FROM new_table
        UNION
        SELECT voucher_guid FROM old_table
    )
    GROUP BY vl.company_id, vl.voucher_guid
    HAVING SUM(CASE WHEN vl.side = 'debit' THEN vl.amount ELSE -vl.amount END) <> 0
    LIMIT 1;

    IF unbalanced_guid IS NOT NULL THEN
        RAISE EXCEPTION 'Voucher % is unbalanced by %', unbalanced_guid, imbalance;
    END IF;
    RETURN NULL;
END;
$$ LANGUAGE plpgsql;

CREATE TRIGGER trg_voucher_balance_check_insert
AFTER INSERT ON tally.voucher_lines
REFERENCING NEW TABLE AS new_table
FOR EACH STATEMENT
EXECUTE FUNCTION tally.fn_check_voucher_balance();

CREATE TRIGGER trg_voucher_balance_check_update
AFTER UPDATE ON tally.voucher_lines
REFERENCING NEW TABLE AS new_table OLD TABLE AS old_table
FOR EACH STATEMENT
EXECUTE FUNCTION tally.fn_check_voucher_balance();

CREATE TRIGGER trg_voucher_balance_check_delete
AFTER DELETE ON tally.voucher_lines
REFERENCING OLD TABLE AS old_table
FOR EACH STATEMENT
EXECUTE FUNCTION tally.fn_check_voucher_balance();
```

### 2.2 Go Sync Cursor Store Helpers
Create [internal/store/cursor.go](file:///d:/TALLY_PROJECTS/business_data_view/internal/store/cursor.go):
```go
package store

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

func GetCursor(ctx context.Context, db DBTX, companyID uuid.UUID, recordType string) (int64, error) {
	var v int64
	err := db.QueryRow(ctx, `
		SELECT last_alter_id FROM tally.sync_cursors
		WHERE company_id = $1 AND record_type = $2
	`, companyID, recordType).Scan(&v)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil
	}
	return v, err
}

func SetCursor(ctx context.Context, db DBTX, companyID uuid.UUID, recordType string, alterID int64) error {
	_, err := db.Exec(ctx, `
		INSERT INTO tally.sync_cursors (company_id, record_type, last_alter_id, last_synced_at)
		VALUES ($1, $2, $3, now())
		ON CONFLICT (company_id, record_type) DO UPDATE
		SET last_alter_id = EXCLUDED.last_alter_id, last_synced_at = now()
		WHERE EXCLUDED.last_alter_id > tally.sync_cursors.last_alter_id
	`, companyID, recordType, alterID)
	return err
}
```

---

## 3. Database Indexing Strategy & Tenant Isolation

Indexing is optimized to speed up multi-tenant querying, ledger card lookups, and synchronization cursors.

```sql
-- 1. Optimizes lookup of active master items per tenant
CREATE INDEX idx_ledgers_company     ON tally.ledgers(company_id)     WHERE NOT is_deleted;
CREATE INDEX idx_groups_company      ON tally.groups(company_id)      WHERE NOT is_deleted;
CREATE INDEX idx_stock_items_company ON tally.stock_items(company_id) WHERE NOT is_deleted;
CREATE INDEX idx_godowns_company     ON tally.godowns(company_id)     WHERE NOT is_deleted;

-- 2. Optimizes incremental sync cursor query (AlterID filters)
CREATE INDEX idx_vouchers_cursor    ON tally.vouchers(company_id, alter_id);
CREATE INDEX idx_ledgers_cursor     ON tally.ledgers(company_id, alter_id);
CREATE INDEX idx_stock_items_cursor ON tally.stock_items(company_id, alter_id);

-- 3. Optimizes financial statements, ledger cards, and reporting filters
CREATE INDEX idx_vouchers_date_reporting ON tally.vouchers(company_id, vch_date) WHERE NOT is_deleted;
CREATE INDEX idx_vouchers_party_guid    ON tally.vouchers(company_id, party_ledger_guid) WHERE NOT is_deleted;
CREATE INDEX idx_voucher_lines_ledger   ON tally.voucher_lines(company_id, ledger_guid);
CREATE INDEX idx_inventory_lines_item   ON tally.voucher_inventory_lines(company_id, item_guid);
CREATE INDEX idx_sync_runs_company       ON tally.sync_runs(company_id, started_at DESC);
CREATE INDEX idx_skips_unresolved        ON tally.validation_skips(sync_run_id) WHERE NOT resolved;
CREATE INDEX idx_tombstone_company       ON tally.tombstone_log(company_id, fiscal_year);
CREATE INDEX idx_alteration_log          ON tally.voucher_alteration_log(company_id, voucher_guid);
```

### 3.1 Tenant Isolation via Row-Level Security (PostgreSQL)
For defense-in-depth, PostgreSQL Row-Level Security (RLS) is enabled across all multi-tenant data tables to enforce tenant isolation at the database layer:
```sql
-- Enable RLS and create isolation policies on all tenant-partitioned tables
DO $$ 
DECLARE 
    tbl TEXT;
BEGIN
    FOR tbl IN SELECT unnest(ARRAY[
        'vouchers', 'voucher_lines', 'ledgers', 'groups', 'stock_items', 'godowns',
        'voucher_bill_allocations', 'voucher_cost_centers', 'voucher_inventory_lines',
        'voucher_batch_allocations', 'sync_cursors', 'sync_runs',
        'voucher_alteration_log', 'tombstone_log', 'fiscal_year_sync_state'
    ]) LOOP
        EXECUTE format('ALTER TABLE tally.%I ENABLE ROW LEVEL SECURITY;', tbl);
        EXECUTE format('DROP POLICY IF EXISTS %I ON tally.%I;', 'tenant_' || tbl || '_isolation', tbl);
        EXECUTE format('CREATE POLICY %I ON tally.%I USING (company_id = NULLIF(current_setting(''app.company_id'', true), '''')::uuid) WITH CHECK (company_id = NULLIF(current_setting(''app.company_id'', true), '''')::uuid);', 'tenant_' || tbl || '_isolation', tbl);
    END LOOP;
END $$;

-- company_access requires a dual-scoped RLS policy (company_id for tenant operations, user_id for initial login company discovery)
ALTER TABLE tally.company_access ENABLE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS tenant_company_access_isolation ON tally.company_access;
CREATE POLICY tenant_company_access_isolation ON tally.company_access 
  USING (
    company_id = NULLIF(current_setting('app.company_id', true), '')::uuid
    OR user_id = NULLIF(current_setting('app.user_id', true), '')::uuid
  );
```
*(Note: When executing queries against pooled connections — including API endpoints and REPL commands — the application middleware and connection handlers must execute `SET LOCAL app.company_id = ...` inside a transaction block for every request to populate the session variable safely).*

---

## 4. Verification Plan

1. **Local Migration Spin-up:** Verify that the schema compiles and initializes on a local PostgreSQL instance:
   ```bash
   docker run --name pg-test -e POSTGRES_DB=finance_platform -e POSTGRES_PASSWORD=postgres -p 5432:5432 -d postgres:16
   # Apply migration using golang-migrate or raw psql
   psql -h localhost -U postgres -d finance_platform -f migrations/0001_init.up.sql
   ```
2. **Double-Entry Constraint Checks:** Write a Go test executing a raw native `pgx` transaction containing a voucher write, confirming that non-negative CHECK constraints, composite PKs, foreign keys, and `trg_voucher_balance_check_insert/update/delete` act as expected.
3. **RLS Structural Invariant Check:** Execute an invariant query in CI asserting that all tenant tables in `tally` have RLS enabled and are protected:
   ```sql
   SELECT c.relname
   FROM pg_class c
   JOIN pg_namespace n ON n.oid = c.relnamespace
   WHERE n.nspname = 'tally'
     AND c.relkind = 'r'
     AND c.relname NOT IN ('users', 'connector_credentials')
     AND NOT c.relrowsecurity;
   -- Must return 0 rows
   ```
