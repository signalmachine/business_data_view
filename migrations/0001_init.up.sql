CREATE SCHEMA IF NOT EXISTS tally;
CREATE SCHEMA IF NOT EXISTS analytics;
CREATE SCHEMA IF NOT EXISTS reports;

-- 0. Database Role Provisioning & Privileges
DO $$ 
BEGIN
    BEGIN
        IF NOT EXISTS (SELECT FROM pg_catalog.pg_roles WHERE rolname = 'migrator') THEN
            CREATE ROLE migrator LOGIN PASSWORD 'migrator_pass' NOSUPERUSER;
        END IF;
        IF NOT EXISTS (SELECT FROM pg_catalog.pg_roles WHERE rolname = 'app_user') THEN
            CREATE ROLE app_user LOGIN PASSWORD 'app_pass' NOSUPERUSER NOBYPASSRLS;
        END IF;
        GRANT USAGE ON SCHEMA tally, reports, analytics TO app_user;
        GRANT SELECT, INSERT, UPDATE, DELETE ON ALL TABLES IN SCHEMA tally TO app_user;
        GRANT SELECT ON ALL TABLES IN SCHEMA reports, analytics TO app_user;
        GRANT USAGE, SELECT ON ALL SEQUENCES IN SCHEMA tally TO app_user;
        ALTER DEFAULT PRIVILEGES FOR ROLE migrator IN SCHEMA tally GRANT SELECT, INSERT, UPDATE, DELETE ON TABLES TO app_user;
        ALTER DEFAULT PRIVILEGES FOR ROLE migrator IN SCHEMA reports GRANT SELECT ON TABLES TO app_user;
        ALTER DEFAULT PRIVILEGES FOR ROLE migrator IN SCHEMA analytics GRANT SELECT ON TABLES TO app_user;
    EXCEPTION WHEN OTHERS THEN
        RAISE NOTICE 'Skipping role provisioning due to permissions: %', SQLERRM;
    END;
END $$;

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
    tally_guid             TEXT        NOT NULL UNIQUE,
    gstin                  TEXT,
    pan                    TEXT,
    state                  TEXT,
    tally_company_number   TEXT,
    books_begin_from       DATE,
    is_active              BOOLEAN     NOT NULL DEFAULT TRUE,
    currently_open         BOOLEAN     NOT NULL DEFAULT FALSE,
    last_seen_in_tally     TIMESTAMPTZ,
    gstin_backfilled       BOOLEAN     NOT NULL DEFAULT FALSE,
    owner_user_id          UUID        NOT NULL REFERENCES tally.users(id),
    registered_at          TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE tally.company_access (
    company_id UUID        NOT NULL REFERENCES tally.companies(company_id) ON DELETE CASCADE,
    user_id    UUID        NOT NULL REFERENCES tally.users(id) ON DELETE CASCADE,
    role       TEXT        NOT NULL DEFAULT 'viewer' CHECK (role IN ('owner','editor','viewer')),
    invited_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (company_id, user_id)
);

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

CREATE TABLE tally.connector_credentials (
    hashed_key             TEXT        PRIMARY KEY,
    company_id             UUID        REFERENCES tally.companies(company_id) ON DELETE CASCADE,
    is_active              BOOLEAN     NOT NULL DEFAULT TRUE,
    created_at             TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE tally.sync_cursors (
    company_id     UUID        NOT NULL REFERENCES tally.companies(company_id) ON DELETE CASCADE,
    record_type    TEXT        NOT NULL CHECK (record_type IN ('voucher','ledger','stock_item','godown','group')),
    last_alter_id  BIGINT      NOT NULL DEFAULT 0,
    last_synced_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (company_id, record_type)
);

CREATE TABLE tally.fiscal_year_sync_state (
    company_id              UUID        NOT NULL REFERENCES tally.companies(company_id) ON DELETE CASCADE,
    fiscal_year             TEXT        NOT NULL,
    fy_start                DATE        NOT NULL,
    fy_end                  DATE        NOT NULL,
    last_key_count          INT         NOT NULL DEFAULT 0,
    last_tombstone_sweep_at TIMESTAMPTZ,
    is_fully_backfilled     BOOLEAN     NOT NULL DEFAULT FALSE,
    PRIMARY KEY (company_id, fiscal_year)
);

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
    field_changed   TEXT        NOT NULL,
    old_value       TEXT,
    new_value       TEXT,
    detected_at     TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- 2. Master Data Tables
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
    metadata         JSONB,
    alter_id         BIGINT         NOT NULL DEFAULT 0,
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
    party_type       TEXT,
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
    opening_balance  NUMERIC(28,10) NOT NULL DEFAULT 0,
    opening_value    NUMERIC(28,10) NOT NULL DEFAULT 0,
    is_deleted       BOOLEAN        NOT NULL DEFAULT FALSE,
    deleted_at       TIMESTAMPTZ,
    PRIMARY KEY (company_id, item_guid)
);

-- 3. Double-Entry Transactions (OLTP Write Path)
CREATE TABLE tally.vouchers (
    company_id           UUID           NOT NULL REFERENCES tally.companies(company_id) ON DELETE CASCADE,
    voucher_guid         UUID           NOT NULL,
    data_source          TEXT           NOT NULL DEFAULT 'tally' CHECK (data_source IN ('tally','stripe','shopify','bank_feed','manual')),
    metadata             JSONB,
    alter_id             BIGINT         NOT NULL DEFAULT 0,
    fiscal_year          TEXT           NOT NULL,
    voucher_number       TEXT,
    voucher_type         TEXT           NOT NULL,
    vch_date             DATE           NOT NULL,
    party_ledger         TEXT,
    party_ledger_guid    UUID,
    amount               NUMERIC(28,10) NOT NULL CHECK (amount >= 0),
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
    ledger_guid        UUID           NOT NULL,
    ledger_name        TEXT           NOT NULL,
    amount             NUMERIC(28,10) NOT NULL CHECK (amount >= 0),
    is_deemed_positive BOOLEAN        NOT NULL DEFAULT TRUE,
    side               TEXT           NOT NULL CHECK (side IN ('debit','credit')),
    narration          TEXT,
    bankers_date       DATE,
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
    bill_type     TEXT           NOT NULL,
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
    item_guid       UUID           NOT NULL,
    stock_item_name TEXT           NOT NULL,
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
CREATE OR REPLACE VIEW analytics.orphan_voucher_lines WITH (security_invoker = true) AS
SELECT vl.company_id, vl.voucher_guid, vl.ledger_guid, vl.ledger_name
FROM tally.voucher_lines vl
LEFT JOIN tally.ledgers l
  ON l.company_id = vl.company_id AND l.ledger_guid = vl.ledger_guid
WHERE l.ledger_guid IS NULL;

CREATE OR REPLACE VIEW analytics.unbalanced_vouchers WITH (security_invoker = true) AS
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
    IF (TG_OP = 'INSERT') THEN
        SELECT vl.voucher_guid, SUM(CASE WHEN vl.side = 'debit' THEN vl.amount ELSE -vl.amount END)
        INTO unbalanced_guid, imbalance
        FROM tally.voucher_lines vl
        WHERE vl.voucher_guid IN (SELECT voucher_guid FROM new_table)
        GROUP BY vl.company_id, vl.voucher_guid
        HAVING SUM(CASE WHEN vl.side = 'debit' THEN vl.amount ELSE -vl.amount END) <> 0
        LIMIT 1;
    ELSIF (TG_OP = 'UPDATE') THEN
        SELECT vl.voucher_guid, SUM(CASE WHEN vl.side = 'debit' THEN vl.amount ELSE -vl.amount END)
        INTO unbalanced_guid, imbalance
        FROM tally.voucher_lines vl
        WHERE vl.voucher_guid IN (SELECT voucher_guid FROM new_table UNION SELECT voucher_guid FROM old_table)
        GROUP BY vl.company_id, vl.voucher_guid
        HAVING SUM(CASE WHEN vl.side = 'debit' THEN vl.amount ELSE -vl.amount END) <> 0
        LIMIT 1;
    ELSIF (TG_OP = 'DELETE') THEN
        SELECT vl.voucher_guid, SUM(CASE WHEN vl.side = 'debit' THEN vl.amount ELSE -vl.amount END)
        INTO unbalanced_guid, imbalance
        FROM tally.voucher_lines vl
        WHERE vl.voucher_guid IN (SELECT voucher_guid FROM old_table)
        GROUP BY vl.company_id, vl.voucher_guid
        HAVING SUM(CASE WHEN vl.side = 'debit' THEN vl.amount ELSE -vl.amount END) <> 0
        LIMIT 1;
    END IF;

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

-- 6. Indexes
CREATE INDEX idx_ledgers_company     ON tally.ledgers(company_id)     WHERE NOT is_deleted;
CREATE INDEX idx_groups_company      ON tally.groups(company_id)      WHERE NOT is_deleted;
CREATE INDEX idx_stock_items_company ON tally.stock_items(company_id) WHERE NOT is_deleted;
CREATE INDEX idx_godowns_company     ON tally.godowns(company_id)     WHERE NOT is_deleted;

CREATE INDEX idx_vouchers_cursor    ON tally.vouchers(company_id, alter_id);
CREATE INDEX idx_ledgers_cursor     ON tally.ledgers(company_id, alter_id);
CREATE INDEX idx_stock_items_cursor ON tally.stock_items(company_id, alter_id);

CREATE INDEX idx_vouchers_date_reporting ON tally.vouchers(company_id, vch_date) WHERE NOT is_deleted;
CREATE INDEX idx_vouchers_party_guid    ON tally.vouchers(company_id, party_ledger_guid) WHERE NOT is_deleted;
CREATE INDEX idx_voucher_lines_ledger   ON tally.voucher_lines(company_id, ledger_guid);
CREATE INDEX idx_inventory_lines_item   ON tally.voucher_inventory_lines(company_id, item_guid);
CREATE INDEX idx_sync_runs_company       ON tally.sync_runs(company_id, started_at DESC);
CREATE INDEX idx_skips_unresolved        ON tally.validation_skips(sync_run_id) WHERE NOT resolved;
CREATE INDEX idx_tombstone_company       ON tally.tombstone_log(company_id, fiscal_year);
CREATE INDEX idx_alteration_log          ON tally.voucher_alteration_log(company_id, voucher_guid);

-- 7. Row-Level Security (RLS) Setup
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

ALTER TABLE tally.company_access ENABLE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS tenant_company_access_isolation ON tally.company_access;
CREATE POLICY tenant_company_access_isolation ON tally.company_access 
  USING (
    company_id = NULLIF(current_setting('app.company_id', true), '')::uuid
    OR user_id = NULLIF(current_setting('app.user_id', true), '')::uuid
  );
