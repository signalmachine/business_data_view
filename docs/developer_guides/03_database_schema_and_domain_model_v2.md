# Developer Guide 03: Database Schema & Domain Model

**Target Audience:** Database Engineers, Backend Developers, and Data Engineers.  
**Scope:** Relational database architecture, PostgreSQL schema layout (`tally`, `reports`, `analytics`), core master & transaction tables, migration framework, Row-Level Security (RLS) enforcement, database triggers, and performance indexing strategies.

---

## 1. Architectural Foundation & DB Engine Constraints

`business_data_view` relies on PostgreSQL 16+ as its single source of truth. The application follows a **Schema-First, SQL-First** approach without ORMs.

### Key Database Properties:
* **Storage Engine:** Standard PostgreSQL with custom connection tuning (`pgxpool.Pool`).
* **Schemas:** Three explicit schemas isolate system domain concepts:
  * `tally`: Base transactional, master entity, sync control, security, and audit tables.
  * `reports`: Read-only financial statutory reporting views (Trial Balance, P&L, Balance Sheet, Daybook, etc.).
  * `analytics`: Read-only compliance anomaly detection and observability views (GST, TDS, Cash rules, Connector Health).
* **Multi-Tenant Row-Level Security (RLS):** All master and transaction tables in `tally.*` enforce RLS based on the PostgreSQL session variable `app.company_id`.
* **Double-Entry Balance Check Trigger:** Accounting balance equality ($\sum \text{Debits} - \sum \text{Credits} = 0$) is enforced per-voucher at statement execution time by statement-level `AFTER` triggers (`trg_voucher_balance_check_insert`, `trg_voucher_balance_check_update`, `trg_voucher_balance_check_delete`) executing `tally.fn_check_voucher_balance()`.
* **High-Precision Money Handling:** All monetary amounts are stored in PostgreSQL as `NUMERIC(28,10)` and handled in Go via `github.com/cockroachdb/apd/v3` to eliminate floating-point rounding errors.

---

## 2. Database Migrations Engine (`migrations/`)

Database schema evolution is managed via `golang-migrate` paired with Go standard library `//go:embed` (`migrations/embed.go`).

```
migrations/
├── 0001_init.up.sql                          # Core schema, 21 tables, triggers, RLS setup
├── 0001_init.down.sql                        # Rollback script for 0001
├── 0002_reporting_views.up.sql              # Statutory report views (reports.*) & anomaly audit views (analytics.*)
├── 0002_reporting_views.down.sql            # Rollback script for 0002
├── 0003_compliance_view_fixes.up.sql        # GST, TDS, & Cash statutory anomaly view updates
├── 0003_compliance_view_fixes.down.sql      # Rollback script for 0003
├── 0004_godowns_cursor_and_tombstones.up.sql# Godowns alter_id/deleted_at columns & cursor indexing
├── 0004_godowns_cursor_and_tombstones.down.sql
├── 0005_multi_tenant_foundations.up.sql     # Credential events, company sync timestamps & connector health view
├── 0005_multi_tenant_foundations.down.sql
├── 0006_credential_user_id.up.sql           # Link user_id in connector credentials
├── 0006_credential_user_id.down.sql
├── 0007_security_and_scoping.up.sql          # Demo mode visibility and admin role columns
├── 0007_security_and_scoping.down.sql
├── 0008_fix_godown_tombstone_constraint.up.sql # Fix unique constraint for godown tombstones
├── 0008_fix_godown_tombstone_constraint.down.sql
├── 0009_reporting_layer_fixes.up.sql        # Group hierarchy recursive anchor, ledgers_all base view MD5 UUIDs, reporting views
├── 0009_reporting_layer_fixes.down.sql
├── 0010_fix_analytics_postdated_filter.up.sql # Analytics compliance views postdated voucher exclusions
├── 0010_fix_analytics_postdated_filter.down.sql
└── embed.go                                 # //go:embed iofs wrapper
```

When `cmd/server` starts up, it automatically checks the schema version in PostgreSQL and executes pending `.up.sql` migrations sequentially before accepting HTTP traffic.

---

## 3. Core Entity Relationship Model

```
 ┌─────────────┐       1:N       ┌──────────────────────┐       1:N       ┌─────────────────────┐
 │ tally.users │ ──────────────> │   tally.companies    │ ──────────────> │ tally.sync_cursors  │
 └──────┬──────┘                 └──────────┬───────────┘                 └─────────────────────┘
        │                                   │
        │ 1:N                               │ 1:N
        ▼                                   ▼
 ┌──────────────────────────────┐  ┌─────────────────────────────────┐
 │ tally.connector_credentials  │  │ tally.vouchers                  │
 └──────────────────────────────┘  └────────────────┬────────────────┘
                                                    │ 1:N
                                                    ▼
                                   ┌─────────────────────────────────┐
                                   │ tally.voucher_lines             │
                                   └────────────────┬────────────────┘
                                                    │ N:1
                                                    ▼
                                   ┌─────────────────────────────────┐
                                   │ tally.ledgers                   │
                                   └─────────────────────────────────┘
```

---

## 4. Key Table Specifications

### 4.1 Tenant & Access Control Tables

#### `tally.users`
System user accounts for Web application login and owner scoping.
* `id` (`UUID PRIMARY KEY DEFAULT gen_random_uuid()`): Unique user ID.
* `email` (`TEXT UNIQUE NOT NULL`): Account login email address.
* `password_hash` (`TEXT NOT NULL`): Bcrypt password hash.
* `full_name` (`TEXT NOT NULL`): User's full display name.
* `is_admin` (`BOOLEAN NOT NULL DEFAULT FALSE`): Platform administrator privilege flag.
* `created_at` (`TIMESTAMPTZ NOT NULL DEFAULT now()`): Account creation timestamp.

#### `tally.companies`
Root tenant records for synchronized business entities.
* `company_id` (`UUID PRIMARY KEY DEFAULT gen_random_uuid()`): Unique tenant identifier inside Cloud Core.
* `display_name` (`TEXT NOT NULL`): Display name of the business entity.
* `tally_guid` (`TEXT UNIQUE NOT NULL`): Immutable Tally Prime company GUID.
* `owner_user_id` (`UUID NOT NULL REFERENCES tally.users(id)`): User owning this business.
* `currently_open` (`BOOLEAN NOT NULL DEFAULT FALSE`): Flag indicating if company is currently active in local Tally Prime desktop instance.
* `is_demo_visible` (`BOOLEAN NOT NULL DEFAULT FALSE`): Unauthenticated demo mode visibility flag.
* `tally_company_number` (`TEXT`), `gstin` (`TEXT`), `pan` (`TEXT`), `state` (`TEXT`), `books_begin_from` (`DATE`), `is_active` (`BOOLEAN NOT NULL DEFAULT TRUE`), `last_seen_in_tally` (`TIMESTAMPTZ`), `gstin_backfilled` (`BOOLEAN NOT NULL DEFAULT FALSE`), `registered_at` (`TIMESTAMPTZ NOT NULL DEFAULT now()`), `last_synced_at` (`TIMESTAMPTZ`).

#### `tally.company_access`
Multi-tenant user-company access grants.
* `PRIMARY KEY (company_id, user_id)`
* `company_id` (`UUID NOT NULL REFERENCES tally.companies(company_id) ON DELETE CASCADE`)
* `user_id` (`UUID NOT NULL REFERENCES tally.users(id) ON DELETE CASCADE`)
* `role` (`TEXT NOT NULL DEFAULT 'viewer' CHECK (role IN ('owner','editor','viewer'))`)
* `invited_at` (`TIMESTAMPTZ NOT NULL DEFAULT now()`)

#### `tally.connector_credentials`
Authentication API keys for `tally_connector` daemons.
* `hashed_key` (`TEXT PRIMARY KEY`): SHA-256 hash of 64-character hex API key.
* `company_id` (`UUID NULLABLE REFERENCES tally.companies(company_id) ON DELETE CASCADE`): Bound company ID (NULL prior to initial company discovery).
* `user_id` (`UUID NULLABLE REFERENCES tally.users(id) ON DELETE CASCADE`): User owning the connector key.
* `label` (`TEXT`): Human-readable key label.
* `is_active` (`BOOLEAN NOT NULL DEFAULT TRUE`): Active status flag.
* `created_at` (`TIMESTAMPTZ NOT NULL DEFAULT now()`): Issuance timestamp.
* `expires_at` (`TIMESTAMPTZ`): Optional expiration timestamp.

---

### 4.2 Sync & Audit Control Tables

#### `tally.sync_cursors`
Tracks incremental sync watermarks (`AlterID`) per company and entity type.
* `PRIMARY KEY (company_id, record_type)`
* `company_id` (`UUID NOT NULL REFERENCES tally.companies(company_id) ON DELETE CASCADE`): Tenant company ID.
* `record_type` (`TEXT NOT NULL CHECK (record_type IN ('voucher','ledger','stock_item','godown','group'))`): Entity type.
* `last_alter_id` (`BIGINT NOT NULL DEFAULT 0`): Highest `AlterID` successfully committed.
* `last_synced_at` (`TIMESTAMPTZ NOT NULL DEFAULT now()`): Watermark timestamp.

#### `tally.sync_runs`
Audit ledger of sync job executions for observability.
* `id` (`BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY`)
* `run_token` (`TEXT NOT NULL UNIQUE`): Unique sync run UUID token string.
* `company_id` (`UUID NOT NULL REFERENCES tally.companies(company_id) ON DELETE CASCADE`): Tenant company ID.
* `run_type` (`TEXT NOT NULL CHECK (run_type IN ('backfill','incremental','master','tombstone'))`): Execution mode.
* `fiscal_year` (`TEXT`): Target fiscal year (e.g. `'2024-2025'`).
* `started_at` (`TIMESTAMPTZ NOT NULL`), `finished_at` (`TIMESTAMPTZ`)
* `status` (`TEXT NOT NULL DEFAULT 'running' CHECK (status IN ('running','reconciling','committed','failed','guard_tripped'))`)
* `rows_upserted` (`INT NOT NULL DEFAULT 0`), `rows_tombstoned` (`INT NOT NULL DEFAULT 0`), `rows_skipped` (`INT NOT NULL DEFAULT 0`), `alter_id_before` (`BIGINT NOT NULL DEFAULT 0`), `alter_id_after` (`BIGINT NOT NULL DEFAULT 0`)
* `verification_status` (`TEXT NOT NULL DEFAULT 'unverified' CHECK (verification_status IN ('unverified','verified','mismatch','skipped','failed'))`)
* `error_detail` (`TEXT`)

#### Additional Audit & Sync Management Tables:
* `tally.fiscal_year_sync_state`: Per-fiscal-year sync status tracking (`PRIMARY KEY (company_id, fiscal_year)`).
* `tally.sync_run_fiscal_years`: Association mapping between sync runs and fiscal years (`PRIMARY KEY (run_id, fiscal_year)`).
* `tally.tombstone_log`: Audit log of soft-deleted entities (`PRIMARY KEY id`, `company_id`, `fiscal_year`, `record_type IN ('voucher','ledger','group','stock_item','godown')`, `record_guid`, `sync_run_id`, `detected_at`).
* `tally.validation_skips`: Audit table tracking records skipped during sync due to validation warnings (`PRIMARY KEY id`, `sync_run_id`, `record_guid`, `reason`, `resolved`, `detected_at`).
* `tally.voucher_alteration_log`: Historical audit log tracking `alter_id` transitions for vouchers (`PRIMARY KEY id`, `company_id`, `voucher_guid`, `alter_id_before`, `alter_id_after`, `field_changed`, `old_value`, `new_value`, `detected_at`).
* `tally.credential_events`: Audit log for credential creation, rotation, and revocation events (`PRIMARY KEY id`, `hashed_key`, `event_type`, `occurred_at`, `metadata`).

---

### 4.3 Master Entities Tables

#### `tally.groups`
* `PRIMARY KEY (company_id, group_guid)`
* `company_id` (`UUID NOT NULL REFERENCES tally.companies(company_id) ON DELETE CASCADE`)
* `group_guid` (`UUID NOT NULL`)
* `alter_id` (`BIGINT NOT NULL DEFAULT 0`)
* `name` (`TEXT NOT NULL`), `parent` (`TEXT`), `primary_group` (`TEXT`)
* `is_revenue` (`BOOLEAN NOT NULL DEFAULT FALSE`), `is_deleted` (`BOOLEAN NOT NULL DEFAULT FALSE`), `deleted_at` (`TIMESTAMPTZ`)

#### `tally.ledgers`
* `PRIMARY KEY (company_id, ledger_guid)`
* `company_id` (`UUID NOT NULL REFERENCES tally.companies(company_id) ON DELETE CASCADE`)
* `ledger_guid` (`UUID NOT NULL`)
* `data_source` (`TEXT NOT NULL DEFAULT 'tally' CHECK (data_source IN ('tally','stripe','shopify','bank_feed','manual'))`)
* `metadata` (`JSONB`), `alter_id` (`BIGINT NOT NULL DEFAULT 0`), `name` (`TEXT NOT NULL`), `parent_group` (`TEXT`)
* `tax_subtype` (`TEXT CHECK (tax_subtype IN ('gst_cgst','gst_sgst','gst_igst','tds','tcs') OR tax_subtype IS NULL)`)
* `opening_balance` (`NUMERIC(28,10) NOT NULL DEFAULT 0`)
* `is_billwise` (`BOOLEAN NOT NULL DEFAULT FALSE`), `is_costcentre` (`BOOLEAN NOT NULL DEFAULT FALSE`)
* `gstin` (`TEXT`), `pan` (`TEXT`), `state` (`TEXT`), `country` (`TEXT`), `address` (`TEXT`), `phone` (`TEXT`), `party_type` (`TEXT`), `credit_limit` (`NUMERIC(28,10)`)
* `is_deleted` (`BOOLEAN NOT NULL DEFAULT FALSE`), `deleted_at` (`TIMESTAMPTZ`)

#### `tally.godowns`
* `PRIMARY KEY (company_id, godown_guid)`
* `company_id` (`UUID NOT NULL REFERENCES tally.companies(company_id) ON DELETE CASCADE`)
* `godown_guid` (`UUID NOT NULL`)
* `alter_id` (`BIGINT NOT NULL DEFAULT 0`)
* `name` (`TEXT NOT NULL`), `parent` (`TEXT`)
* `is_deleted` (`BOOLEAN NOT NULL DEFAULT FALSE`), `deleted_at` (`TIMESTAMPTZ`)

#### `tally.stock_items`
* `PRIMARY KEY (company_id, item_guid)`
* `company_id` (`UUID NOT NULL REFERENCES tally.companies(company_id) ON DELETE CASCADE`)
* `item_guid` (`UUID NOT NULL`)
* `alter_id` (`BIGINT NOT NULL DEFAULT 0`)
* `name` (`TEXT NOT NULL`), `parent_group` (`TEXT`), `base_units` (`TEXT`)
* `opening_balance` (`NUMERIC(28,10) NOT NULL DEFAULT 0`), `opening_value` (`NUMERIC(28,10) NOT NULL DEFAULT 0`)
* `is_deleted` (`BOOLEAN NOT NULL DEFAULT FALSE`), `deleted_at` (`TIMESTAMPTZ`)

---

### 4.4 Transaction Tables & Child Allocations

#### `tally.vouchers`
Master header for double-entry financial accounting vouchers.
* `PRIMARY KEY (company_id, voucher_guid)`
* `company_id` (`UUID NOT NULL REFERENCES tally.companies(company_id) ON DELETE CASCADE`)
* `voucher_guid` (`UUID NOT NULL`)
* `data_source` (`TEXT NOT NULL DEFAULT 'tally' CHECK (data_source IN ('tally','stripe','shopify','bank_feed','manual'))`)
* `metadata` (`JSONB`), `alter_id` (`BIGINT NOT NULL DEFAULT 0`), `fiscal_year` (`TEXT NOT NULL`)
* `voucher_number` (`TEXT`), `voucher_type` (`TEXT NOT NULL`), `vch_date` (`DATE NOT NULL`)
* `party_ledger` (`TEXT`), `party_ledger_guid` (`UUID`), `amount` (`NUMERIC(28,10) NOT NULL CHECK (amount >= 0)`), `narration` (`TEXT`)
* `is_postdated` (`BOOLEAN NOT NULL DEFAULT FALSE`), `is_scenario` (`BOOLEAN NOT NULL DEFAULT FALSE`), `is_optional` (`BOOLEAN NOT NULL DEFAULT FALSE`), `is_cancelled` (`BOOLEAN NOT NULL DEFAULT FALSE`), `is_deleted` (`BOOLEAN NOT NULL DEFAULT FALSE`)
* `original_invoice_no` (`TEXT`), `original_invoice_date` (`DATE`), `pulled_at` (`TIMESTAMPTZ NOT NULL DEFAULT now()`)

#### `tally.voucher_lines`
Individual debit/credit split entry legs for a voucher.
* `PRIMARY KEY (company_id, voucher_guid, line_order)`
* `company_id` (`UUID NOT NULL`), `voucher_guid` (`UUID NOT NULL`), `line_order` (`INT NOT NULL`)
* `ledger_guid` (`UUID NOT NULL`), `ledger_name` (`TEXT NOT NULL`)
* `amount` (`NUMERIC(28,10) NOT NULL CHECK (amount >= 0)`)
* `is_deemed_positive` (`BOOLEAN NOT NULL DEFAULT TRUE`)
* `side` (`TEXT NOT NULL CHECK (side IN ('debit', 'credit'))`)
* `narration` (`TEXT`), `bankers_date` (`DATE`), `currency_symbol` (`TEXT`), `exchange_rate` (`NUMERIC(28,10)`), `foreign_amount` (`NUMERIC(28,10)`)
* `FOREIGN KEY (company_id, voucher_guid) REFERENCES tally.vouchers(company_id, voucher_guid) ON DELETE CASCADE`

#### Child Allocation Tables:
* `tally.voucher_bill_allocations`: Billwise receivable/payable breakdown (`PRIMARY KEY (company_id, voucher_guid, line_order, alloc_order)`, `bill_name`, `bill_type`, `amount`, `credit_period`).
* `tally.voucher_cost_centers`: Cost category and cost center allocations (`PRIMARY KEY (company_id, voucher_guid, line_order, cc_name)`, `cc_name`, `cc_category`, `amount`).
* `tally.voucher_inventory_lines`: Inventory item lines (`PRIMARY KEY (company_id, voucher_guid, inventory_order)`, `item_guid`, `stock_item_name`, `billed_qty`, `actual_qty`, `rate_amount`, `rate_unit`, `amount`, `is_deemed_positive`).
* `tally.voucher_batch_allocations`: Batch & godown tracking (`PRIMARY KEY (company_id, voucher_guid, inventory_order, batch_name)`, `batch_name`, `mfg_date`, `expiry_date`, `actual_qty`, `billed_qty`, `amount`, `godown_name`).

---

### 4.5 Reporting & Analytics Views

#### Statutory Financial Reporting Views (`reports.*`)
1. `reports.daybook`: Non-deleted, non-cancelled operational vouchers.
2. `reports.cash_bank_books`: Cash & Bank ledger transactional flow statements.
3. `reports.sales_register`: Sales voucher register.
4. `reports.purchase_register`: Purchase voucher register.
5. `reports.ledger_vouchers`: Per-ledger transaction debit/credit breakdown.
6. `reports.trial_balance`: Ledger-level opening, debit, credit, and closing balance summary.
7. `reports.group_hierarchy`: Recursive CTE walking parent-child accounting group hierarchies.
8. `reports.pnl`: Profit & Loss revenue/expense aggregation.
9. `reports.balance_sheet`: Balance Sheet asset, liability, and equity aggregation.

#### Compliance & Observability Anomaly Views (`analytics.*`)
1. `analytics.orphan_voucher_lines`: Voucher lines referencing deleted or un-synced ledgers.
2. `analytics.unbalanced_vouchers`: Vouchers failing double-entry debit-credit sum equality.
3. `analytics.gst_tax_mismatch`: IGST vs. CGST/SGST tax subtype application errors across state boundaries.
4. `analytics.tds_no_pan_violations`: TDS deductions under 20% on vendors with missing/invalid PAN.
5. `analytics.related_party_proxies`: Cross-ledger vendor matching on shared address, phone, or PAN.
6. `analytics.cash_threshold_violations`: Single-day cash payments exceeding ₹10,000 threshold.
7. `analytics.benfords_law_check`: First-digit occurrence distribution testing for financial fraud analysis.
8. `analytics.same_day_reversals`: Matching debit/credit voucher pairs on the same date.
9. `analytics.structured_payments`: Split cash payments structured just below ₹10,000 threshold.
10. `analytics.connector_health`: Connector daemon connectivity, sync staleness, and credential status analytics.

---

## 5. Double-Entry Balance Verification Trigger

To guarantee absolute financial integrity, PostgreSQL verifies that every voucher balances to zero ($\sum \text{Debits} - \sum \text{Credits} = 0$) at statement completion time using statement-level `AFTER` triggers on `tally.voucher_lines` with transition tables:

```sql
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
```

---

## 6. PostgreSQL Row-Level Security (RLS) Mechanics

RLS is enabled across all multi-tenant tables in `tally.*`:

```sql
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
```

### Rule for Go Database Access (`store.WithTenantTx`):
Any Go code querying or writing to RLS-protected tables MUST execute within a transaction wrapper that sets `app.company_id` ([`internal/store/tenant.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/store/tenant.go#L15-L34)):

```go
func WithTenantTx(ctx context.Context, pool *pgxpool.Pool, companyID uuid.UUID, fn func(tx pgx.Tx) error) error {
	if pool == nil {
		return fmt.Errorf("database pool is uninitialized")
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	if _, err := tx.Exec(ctx, "SELECT set_config('app.company_id', $1, true)", companyID.String()); err != nil {
		return err
	}

	if err := fn(tx); err != nil {
		return err
	}

	return tx.Commit(ctx)
}
```

If a query is executed directly on `*pgxpool.Pool` without setting `app.company_id`, PostgreSQL RLS policies evaluate `company_id = NULL` and return zero rows silently.

---

## 7. Performance Indexing Strategy

To support high-throughput sync ingestion and sub-second reporting queries, the database relies on targeted B-tree indexes:

```sql
-- Partial Active Master Indexes
CREATE INDEX idx_ledgers_company     ON tally.ledgers(company_id)     WHERE NOT is_deleted;
CREATE INDEX idx_groups_company      ON tally.groups(company_id)      WHERE NOT is_deleted;
CREATE INDEX idx_stock_items_company ON tally.stock_items(company_id) WHERE NOT is_deleted;
CREATE INDEX idx_godowns_company     ON tally.godowns(company_id)     WHERE NOT is_deleted;

-- Sync Watermark Indexes
CREATE INDEX idx_vouchers_cursor       ON tally.vouchers(company_id, alter_id);
CREATE INDEX idx_ledgers_cursor        ON tally.ledgers(company_id, alter_id);
CREATE INDEX idx_stock_items_cursor    ON tally.stock_items(company_id, alter_id);
CREATE INDEX idx_godowns_company_alter ON tally.godowns(company_id, alter_id);

-- Operational & Reporting Query Indexes
CREATE INDEX idx_vouchers_date_reporting ON tally.vouchers(company_id, vch_date) WHERE NOT is_deleted;
CREATE INDEX idx_vouchers_party_guid    ON tally.vouchers(company_id, party_ledger_guid) WHERE NOT is_deleted;
CREATE INDEX idx_voucher_lines_ledger   ON tally.voucher_lines(company_id, ledger_guid);
CREATE INDEX idx_inventory_lines_item   ON tally.voucher_inventory_lines(company_id, item_guid);
CREATE INDEX idx_sync_runs_company       ON tally.sync_runs(company_id, started_at DESC);
CREATE INDEX idx_skips_unresolved        ON tally.validation_skips(sync_run_id) WHERE NOT resolved;
CREATE INDEX idx_tombstone_company       ON tally.tombstone_log(company_id, fiscal_year);
CREATE INDEX idx_alteration_log          ON tally.voucher_alteration_log(company_id, voucher_guid);
CREATE INDEX idx_credential_events_key   ON tally.credential_events(hashed_key, occurred_at DESC);
CREATE INDEX idx_credential_events_event_type ON tally.credential_events(event_type, occurred_at DESC);
```

