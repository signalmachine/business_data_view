# Resolution of the Tally Opening Stock Issue in `tally_app_xml`

## 1. Executive Summary

In **Tally Prime**, when the "Integrate Accounts with Inventory" feature is active, opening stock values are stored at the granular inventory item level (`stock_items`) rather than as an explicit opening balance recorded directly on the physical `Stock-in-Hand` ledger master. 

When external databases ingest Tally data over HTTP-XML and attempt to derive a **Trial Balance** purely from ledger master opening balances (`ledgers.opening_balance`), the `Stock-in-Hand` ledger reports an opening balance of `0.00`. This creates a persistent Trial Balance discrepancy equal to the total opening stock value.

The [`tally_app_xml`](file:///D:/TALLY_PROJECTS/tally_app_xml) application resolves this issue completely within its **DuckDB analytical engine** using an autonomous, virtualized SQL view layer ([`reports.ledgers_all`](file:///D:/TALLY_PROJECTS/tally_app_xml/internal/duckdb/duckdb.go#L158-L177)). This enables the application to calculate a mathematically exact, offline Trial Balance without depending on continuous calls to Tally Prime's pre-calculated collection export APIs.

---

## 2. Root Cause Analysis

### Tally Prime Data Disconnect

1. **Physical Ledger Masters (`tally_data.ledgers`)**:
   When Tally exports ledger masters over XML (`COLLECTION TYPE="Ledger"`), ledgers falling under the `Stock-in-Hand` group return `<OPENINGBALANCE>0.00</OPENINGBALANCE>` if inventory integration is enabled.
2. **Stock Item Masters (`tally_data.stock_items`)**:
   Individual inventory items contain their respective opening quantities, rates, and values (`<OPENINGVALUE>`).
3. **The Discrepancy**:
   Standard trial balance calculations compute derived closing balances via:
   $$\text{Closing Balance} = \text{Opening Balance} + \sum(\text{Debits}) - \sum(\text{Credits})$$
   Without incorporating stock item opening values into the ledger's opening balance, the trial balance debits and credits fail to balance by the exact aggregate amount of the opening stock.

---

## 3. The `tally_app_xml` Architectural Solution

`tally_app_xml` solves this problem cleanly in **four distinct layers**:

```
+-------------------------------------------------------------------+
|                     tally_data.stock_items                        |
|   (Contains opening_value per item: SUM(opening_value) = Stock)   |
+---------------------------------+---------------------------------+
                                  |
                                  v
+---------------------------------+---------------------------------+
|                       reports.ledgers_all                         |
|  - Physical Ledgers (from tally_data.ledgers)                     |
|  - UNION ALL Virtual Ledger 'Stock-in-Hand' (SUM(opening_value)) |
+---------------------------------+---------------------------------+
                                  |
                                  v
+---------------------------------+---------------------------------+
|                      reports.trial_balance                        |
|  - Aggregates opening_balance + net voucher line movements        |
|  - Derived closing balance matches Tally Prime to the paisa       |
+-------------------------------------------------------------------+
```

### Layer 1: Ingestion & Master Synchronization

During master sync ([`internal/duckdb/duckdb.go`](file:///D:/TALLY_PROJECTS/tally_app_xml/internal/duckdb/duckdb.go)), both physical ledgers and stock items are ingested into their respective analytical tables:

* **`tally_data.ledgers`**: Stores physical ledger metadata and explicit opening balances.
* **`tally_data.stock_items`**: Stores `opening_balance` (quantity) and `opening_value` (monetary value).

---

### Layer 2: Virtualized Base View (`reports.ledgers_all`)

Instead of mutating or injecting fake records into physical table rows, `tally_app_xml` constructs a virtual base view [`reports.ledgers_all`](file:///D:/TALLY_PROJECTS/tally_app_xml/internal/duckdb/duckdb.go#L158-L177) during DuckDB schema initialization ([`InitSchema`](file:///D:/TALLY_PROJECTS/tally_app_xml/internal/duckdb/duckdb.go#L41)):

```sql
-- Base View: Union physical and virtual Stock-in-Hand ledgers
CREATE VIEW IF NOT EXISTS reports.ledgers_all AS
SELECT 
    ledger_guid,
    name,
    parent_group,
    opening_balance,
    is_deleted,
    false AS is_virtual
FROM tally_data.ledgers

UNION ALL

SELECT 
    'virtual-stock-guid' AS ledger_guid,
    'Stock-in-Hand' AS name,
    'Current Assets' AS parent_group,
    COALESCE(SUM(opening_value), 0) AS opening_balance,
    false AS is_deleted,
    true AS is_virtual
FROM tally_data.stock_items
WHERE NOT is_deleted;
```

#### Key Implementation Details:
* **`UNION ALL` Logic**: Combines all physical ledger records with a dynamically computed row for `'Stock-in-Hand'`.
* **Dynamic Summation**: `COALESCE(SUM(opening_value), 0)` sums all active stock item opening monetary values.
* **Metadata Flags**: Marks `is_virtual = true` and assigns a deterministic synthetic GUID (`'virtual-stock-guid'`).

---

### Layer 3: Dynamic Trial Balance View (`reports.trial_balance`)

The Trial Balance report view [`reports.trial_balance`](file:///D:/TALLY_PROJECTS/tally_app_xml/internal/duckdb/duckdb.go#L180-L199) references `reports.ledgers_all` rather than querying `tally_data.ledgers` directly:

```sql
CREATE VIEW IF NOT EXISTS reports.trial_balance AS
WITH ledger_sums AS (
    SELECT 
        vl.ledger_guid,
        SUM(CASE WHEN vl.side = 'debit' THEN vl.amount ELSE 0 END) AS total_debit,
        SUM(CASE WHEN vl.side = 'credit' THEN vl.amount ELSE 0 END) AS total_credit
    FROM tally_data.voucher_lines vl
    JOIN tally_data.vouchers v ON vl.voucher_guid = v.voucher_guid
    WHERE NOT v.is_deleted AND NOT v.is_cancelled
    GROUP BY vl.ledger_guid
)
SELECT 
    CASE WHEN l.is_deleted THEN l.name || ' (Deleted)' ELSE l.name END AS ledger_name,
    l.ledger_guid,
    l.opening_balance,
    (l.opening_balance + COALESCE(s.total_debit, 0) - COALESCE(s.total_credit, 0)) AS closing_balance,
    l.is_deleted,
    l.is_virtual
FROM reports.ledgers_all l
LEFT JOIN ledger_sums s ON l.ledger_guid = s.ledger_guid
WHERE NOT l.is_deleted OR s.ledger_guid IS NOT NULL;
```

Because `l.opening_balance` for `'Stock-in-Hand'` is now derived from `reports.ledgers_all`, the closing balance calculation naturally incorporates opening stock into the final trial balance total.

---

### Layer 4: Verification & Automated CLI Reconciliation

To confirm mathematical correctness, `tally_app_xml` provides an automated CLI command [`tally_sync reconcile`](file:///D:/TALLY_PROJECTS/tally_app_xml/cmd/tally_sync/main.go#L215-L446):

1. **Fetches Live Trial Balance**: Queries Tally Prime's HTTP-XML interface via `BuildTrialBalanceExport`.
2. **Queries Local DuckDB**: Executes `SELECT * FROM reports.trial_balance`.
3. **Bidirectional Comparison**: Compares every ledger balance to the paisa using arbitrary-precision arithmetic (`github.com/cockroachdb/apd/v3`).

---

## 4. Key Advantages of This Design

1. **100% Standalone & Offline Capable**:
   DuckDB operates as an independent read-replica. Analytical reports, Trial Balances, and P&L queries can be computed offline without active connections to Tally Prime.
2. **Zero Schema Pollution**:
   Physical tables (`tally_data.ledgers`) mirror Tally's raw data accurately without injecting synthetic rows into base tables.
3. **Automatic Updates**:
   When new stock items are added or opening values are updated in Tally Prime, `reports.ledgers_all` recalculates opening stock dynamically on the next query execution.

---

## 5. Implementation Guide for a PostgreSQL-Only Stack

If replacing SQLite (control plane) and DuckDB (analytical database) with a **pure PostgreSQL stack** (Go + `pgx/v5` driver), the architecture becomes simpler, unified, and more robust.

### 5.1 Architecture & Schema Organization

Instead of maintaining dual database engines and separate SQLite lock files:
1. Use PostgreSQL **Schemas** (`control_plane`, `tally_data`, and `reports`).
2. Alternatively, for multi-tenant isolation, use per-company schemas (e.g. `comp_fy26.tally_data`, `comp_fy26.reports`) or add a `company_id VARCHAR NOT NULL` composite key across all tables.

```
PostgreSQL Database: tally_db
├── Schema: control_plane (replaces control.sqlite)
│   ├── companies
│   ├── sync_watermarks
│   ├── sync_runs
│   ├── tombstone_log
│   └── validation_skips
├── Schema: tally_data (replaces DuckDB tally_data)
│   ├── ledgers
│   ├── groups
│   ├── stock_items
│   ├── vouchers
│   ├── voucher_lines
│   ├── voucher_bill_allocations
│   ├── voucher_cost_centers
│   └── voucher_inventory_lines
└── Schema: reports (replaces DuckDB reports)
    ├── ledgers_all (View)
    ├── trial_balance (View)
    └── deleted_ledger_with_activity (View)
```

---

### 5.2 PostgreSQL Table DDLs & Money Precision

Store all monetary amounts as native PostgreSQL `NUMERIC(20,4)`.

```sql
CREATE SCHEMA IF NOT EXISTS control_plane;
CREATE SCHEMA IF NOT EXISTS tally_data;
CREATE SCHEMA IF NOT EXISTS reports;

-- Ledgers Master
CREATE TABLE IF NOT EXISTS tally_data.ledgers (
    company_id       VARCHAR NOT NULL,
    ledger_guid      VARCHAR NOT NULL,
    alterid          BIGINT NOT NULL,
    name             VARCHAR NOT NULL,
    parent_group     VARCHAR,
    opening_balance  NUMERIC(20,4) NOT NULL DEFAULT 0.0000,
    is_billwise      BOOLEAN NOT NULL DEFAULT FALSE,
    is_costcentre    BOOLEAN NOT NULL DEFAULT FALSE,
    is_deleted       BOOLEAN NOT NULL DEFAULT FALSE,
    deleted_at       TIMESTAMPTZ,
    last_sync_run_id VARCHAR NOT NULL,
    PRIMARY KEY (company_id, ledger_guid)
);

-- Stock Items Master
CREATE TABLE IF NOT EXISTS tally_data.stock_items (
    company_id       VARCHAR NOT NULL,
    item_guid        VARCHAR NOT NULL,
    alterid          BIGINT NOT NULL,
    name             VARCHAR NOT NULL,
    parent_group     VARCHAR,
    base_units       VARCHAR,
    opening_balance  NUMERIC(20,4) NOT NULL DEFAULT 0.0000,
    opening_value    NUMERIC(20,4) NOT NULL DEFAULT 0.0000,
    is_deleted       BOOLEAN NOT NULL DEFAULT FALSE,
    deleted_at       TIMESTAMPTZ,
    last_sync_run_id VARCHAR NOT NULL,
    PRIMARY KEY (company_id, item_guid)
);

-- Voucher Lines (Double-Entry Line Items)
CREATE TABLE IF NOT EXISTS tally_data.voucher_lines (
    company_id         VARCHAR NOT NULL,
    voucher_guid       VARCHAR NOT NULL,
    line_order         INT NOT NULL,
    ledger_guid        VARCHAR NOT NULL,
    ledger_name        VARCHAR NOT NULL,
    amount             NUMERIC(20,4) NOT NULL,
    is_deemed_positive VARCHAR NOT NULL,
    side               VARCHAR NOT NULL CHECK (side IN ('debit', 'credit')),
    narration          VARCHAR,
    PRIMARY KEY (company_id, voucher_guid, line_order)
);
```

---

### 5.3 PostgreSQL Opening Stock Base View & Trial Balance

#### Base View (`reports.ledgers_all`)
In PostgreSQL, group by `company_id` to support multi-company queries efficiently:

```sql
CREATE OR REPLACE VIEW reports.ledgers_all AS
SELECT 
    company_id,
    ledger_guid,
    name,
    parent_group,
    opening_balance,
    is_deleted,
    FALSE AS is_virtual
FROM tally_data.ledgers

UNION ALL

SELECT 
    company_id,
    'virtual-stock-guid' AS ledger_guid,
    'Stock-in-Hand' AS name,
    'Current Assets' AS parent_group,
    COALESCE(SUM(opening_value), 0.0000) AS opening_balance,
    FALSE AS is_deleted,
    TRUE AS is_virtual
FROM tally_data.stock_items
WHERE NOT is_deleted
GROUP BY company_id;
```

#### Trial Balance View (`reports.trial_balance`)
```sql
CREATE OR REPLACE VIEW reports.trial_balance AS
WITH ledger_sums AS (
    SELECT 
        vl.company_id,
        vl.ledger_guid,
        SUM(CASE WHEN vl.side = 'debit' THEN vl.amount ELSE 0 END) AS total_debit,
        SUM(CASE WHEN vl.side = 'credit' THEN vl.amount ELSE 0 END) AS total_credit
    FROM tally_data.voucher_lines vl
    JOIN tally_data.vouchers v ON vl.company_id = v.company_id AND vl.voucher_guid = v.voucher_guid
    WHERE NOT v.is_deleted AND NOT v.is_cancelled
    GROUP BY vl.company_id, vl.ledger_guid
)
SELECT 
    l.company_id,
    CASE WHEN l.is_deleted THEN l.name || ' (Deleted)' ELSE l.name END AS ledger_name,
    l.ledger_guid,
    l.opening_balance,
    (l.opening_balance + COALESCE(s.total_debit, 0) - COALESCE(s.total_credit, 0)) AS closing_balance,
    l.is_deleted,
    l.is_virtual
FROM reports.ledgers_all l
LEFT JOIN ledger_sums s ON l.company_id = s.company_id AND l.ledger_guid = s.ledger_guid
WHERE NOT l.is_deleted OR s.ledger_guid IS NOT NULL;
```

---

### 5.4 Go Code Patterns (`pgx/v5` & DBTX Interface)

When writing Go code for PostgreSQL, follow these explicit rules:

1. **`DBTX` Interface Pattern**:
   Define a database transaction interface compatible with both `*pgxpool.Pool` and `pgx.Tx`:

   ```go
   package postgres

   import (
       "context"
       "github.com/jackc/pgx/v5"
       "github.com/jackc/pgx/v5/pgconn"
   )

   type DBTX interface {
       Exec(ctx context.Context, sql string, arguments ...any) (pgconn.CommandTag, error)
       Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
       QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
   }
   ```

2. **Money Handling with CockroachDB `apd`**:
   To prevent binary/float representation loss, money fields in Go structs use `apd.Decimal` from `github.com/cockroachdb/apd/v3`. Pass string representations (`d.String()`) to PostgreSQL `NUMERIC` parameters:

   ```go
   import "github.com/cockroachdb/apd/v3"

   func UpsertLedger(ctx context.Context, db DBTX, companyID, ledgerGUID, name string, opBal apd.Decimal) error {
       query := `
           INSERT INTO tally_data.ledgers (company_id, ledger_guid, name, opening_balance, last_sync_run_id)
           VALUES ($1, $2, $3, $4, $5)
           ON CONFLICT (company_id, ledger_guid) DO UPDATE
           SET name = EXCLUDED.name,
               opening_balance = EXCLUDED.opening_balance,
               is_deleted = FALSE;
       `
       _, err := db.Exec(ctx, query, companyID, ledgerGUID, name, opBal.String(), "run_token_123")
       return err
   }
   ```

3. **Distributed Transaction Locking (`pg_advisory_xact_lock`)**:
   In PostgreSQL, you do not need SQLite WAL single-writer mutexes or OS file locks. Use PostgreSQL transactional advisory locks to serialize syncs per company safely:

   ```go
   func SyncCompanyTx(ctx context.Context, pool *pgxpool.Pool, companyID string) error {
       tx, err := pool.Begin(ctx)
       if err != nil {
           return err
       }
       defer tx.Rollback(ctx)

       // Acquire transactional advisory lock based on hashtext of companyID
       var lockAcquired bool
       err = tx.QueryRow(ctx, "SELECT pg_try_advisory_xact_lock(hashtext($1));", companyID).Scan(&lockAcquired)
       if err != nil || !lockAcquired {
           return fmt.Errorf("sync already in progress for company %s", companyID)
       }

       // Perform transactional sync operations safely...
       return tx.Commit(ctx)
   }
   ```

4. **Temporary Session Tables for ETL Staging**:
   PostgreSQL supports high-performance session temporary tables for staging incoming XML batches:

   ```sql
   CREATE TEMP TABLE staged_vouchers (LIKE tally_data.vouchers INCLUDING ALL) ON COMMIT DROP;
   ```

---

### 5.5 Comparison Summary (DuckDB vs. PostgreSQL)

| Feature | DuckDB + SQLite (Current `tally_app_xml`) | PostgreSQL-Only Stack |
| :--- | :--- | :--- |
| **Storage Architecture** | Dual-DB (SQLite WAL + per-company `.duckdb` files) | Single PostgreSQL Database with Schemas |
| **Concurrency Control** | Go channel mutex + OS file lock (`tally_sync.lock`) | Transactional Advisory Locks (`pg_advisory_xact_lock`) |
| **Money Data Type** | `DECIMAL(20,4)` bound as strings | `NUMERIC(20,4)` bound as strings |
| **Opening Stock View** | [`reports.ledgers_all`](file:///D:/TALLY_PROJECTS/tally_app_xml/internal/duckdb/duckdb.go#L158-L177) view | Native PostgreSQL View grouped by `company_id` |
| **Go Driver** | `github.com/duckdb/duckdb-go/v2` (CGO on Windows) | `github.com/jackc/pgx/v5` (Pure Go, high performance) |
| **Deployment Complexity** | Low (Embedded, local files) | Medium (Requires running PostgreSQL instance) |
