# Trial Balance & Financial Reports Implementation in `tally_app_xml`

## 1. Executive Summary

The [`tally_app_xml`](file:///D:/TALLY_PROJECTS/tally_app_xml) application implements a comprehensive **Trial Balance and Financial Reporting Engine** designed around DuckDB and SQLite (with full compatibility for PostgreSQL). 

Rather than relying on static snapshots or continuous XML requests to Tally Prime, `tally_app_xml` maintains a **real-time, double-entry analytical read-replica** in DuckDB. Reports are constructed using **materialized/dynamic SQL views**, **parameterized date-range aggregation queries**, and a **self-healing monthly reconciliation loop** that automatically identifies and repairs discrepancies down to the paisa.

---

## 2. Architecture & Design Principles

```
+-------------------------------------------------------------------------------+
|                             Raw Master & Voucher Tables                       |
|   (tally_data.ledgers, tally_data.stock_items, tally_data.vouchers, lines)    |
+---------------------------------------+---------------------------------------+
                                        |
                                        v
+---------------------------------------+---------------------------------------+
|                         Base View: reports.ledgers_all                         |
|    - Physical Ledgers (tally_data.ledgers)                                    |
|    - UNION ALL Virtual 'Stock-in-Hand' Ledger (SUM(opening_value))            |
+-------------------+-----------------------------------+-----------------------+
                    |                                   |
                    v                                   v
+-------------------+-------------------+   +-----------+-----------------------+
|   View: reports.trial_balance         |   | View: deleted_ledger_with_activity|
|   - Real-time double-entry totals     |   | - Audit of soft-deleted ledgers   |
|   - (Opening + Debits - Credits)      |   |   retaining transaction lines     |
+-------------------+-------------------+   +-----------------------------------+
                    |
                    v
+-------------------+-----------------------------------------------------------+
|              Parameterized Date-Range Query Engine (GetLocalTrialBalance)     |
|   - pre_sums CTE: Movements before `fromDate` (Dynamic Opening Balance)       |
|   - range_sums CTE: Movements between `fromDate` & `toDate` (Period Closing) |
+-------------------+-----------------------------------------------------------+
                    |
                    v
+-------------------+-----------------------------------------------------------+
|            Automated Self-Healing Reconciliation Engine & CLI                 |
|   - Command: `tally_sync reconcile` (Generates trial_balance.csv)             |
|   - Function: `ReconcileTrialBalance` (12-Month bucketing & targeted sync)     |
+-------------------------------------------------------------------------------+
```

---

## 3. Database Views Architecture in `tally_app_xml`

The schema initialization routine [`InitSchema`](file:///D:/TALLY_PROJECTS/tally_app_xml/internal/duckdb/duckdb.go#L41) defines three primary reporting views under the `reports` schema:

### 3.1 Base View: `reports.ledgers_all`
This view unifies physical ledger masters with virtual inventory stock item opening balances:

```sql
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

---

### 3.2 Trial Balance View: `reports.trial_balance`
This view derives real-time closing balances for all ledgers by combining opening balances with double-entry voucher line movements:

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

---

### 3.3 Audit View: `reports.deleted_ledger_with_activity`
This audit view identifies soft-deleted ledgers that still carry active transaction history (detecting potential referential integrity anomalies):

```sql
CREATE VIEW IF NOT EXISTS reports.deleted_ledger_with_activity AS
SELECT 
    l.name AS ledger_name,
    l.ledger_guid,
    (
        SELECT COUNT(*) 
        FROM tally_data.voucher_lines vl 
        JOIN tally_data.vouchers v ON vl.voucher_guid = v.voucher_guid 
        WHERE vl.ledger_guid = l.ledger_guid 
          AND NOT v.is_deleted 
          AND NOT v.is_cancelled
    ) AS transaction_count
FROM tally_data.ledgers l
WHERE l.is_deleted 
  AND EXISTS (
      SELECT 1 FROM tally_data.voucher_lines vl
      WHERE vl.ledger_guid = l.ledger_guid
  );
```

---

## 4. Parameterized Date-Range Trial Balance Engine

For arbitrary date-range queries (e.g. quarterly or custom date range reporting), `tally_app_xml` implements [`GetLocalTrialBalance`](file:///D:/TALLY_PROJECTS/tally_app_xml/internal/sync/sync.go#L980-L1040). 

It uses two Common Table Expressions (CTEs) to accurately roll forward opening balances to the requested `fromDate`:

```sql
WITH pre_sums AS (
    -- Aggregates movements BEFORE fromDate to calculate dynamic opening balance
    SELECT 
        vl.ledger_guid,
        SUM(CASE WHEN vl.side = 'debit' THEN vl.amount ELSE 0 END) AS pre_debit,
        SUM(CASE WHEN vl.side = 'credit' THEN vl.amount ELSE 0 END) AS pre_credit
    FROM tally_data.voucher_lines vl
    JOIN tally_data.vouchers v ON vl.voucher_guid = v.voucher_guid
    WHERE NOT v.is_deleted AND NOT v.is_cancelled
      AND v.vch_date < ?
    GROUP BY vl.ledger_guid
),
range_sums AS (
    -- Aggregates movements WITHIN [fromDate, toDate]
    SELECT 
        vl.ledger_guid,
        SUM(CASE WHEN vl.side = 'debit' THEN vl.amount ELSE 0 END) AS range_debit,
        SUM(CASE WHEN vl.side = 'credit' THEN vl.amount ELSE 0 END) AS range_credit
    FROM tally_data.voucher_lines vl
    JOIN tally_data.vouchers v ON vl.voucher_guid = v.voucher_guid
    WHERE NOT v.is_deleted AND NOT v.is_cancelled
      AND v.vch_date >= ? AND v.vch_date <= ?
    GROUP BY vl.ledger_guid
)
SELECT 
    l.name,
    CAST(
        l.opening_balance 
        + COALESCE(p.pre_debit, 0) - COALESCE(p.pre_credit, 0) 
        + COALESCE(r.range_debit, 0) - COALESCE(r.range_credit, 0) 
        AS VARCHAR
    ) AS closing_balance
FROM reports.ledgers_all l
LEFT JOIN pre_sums p ON l.ledger_guid = p.ledger_guid
LEFT JOIN range_sums r ON l.ledger_guid = r.ledger_guid
WHERE NOT l.is_virtual;
```

---

## 5. Bidirectional Trial Balance Reconciliation CLI

The application includes a command-line tool executed via [`tally_sync reconcile`](file:///D:/TALLY_PROJECTS/tally_app_xml/cmd/tally_sync/main.go#L215-L446):

1. **Live XML Fetch**: Exports Tally Prime's live Trial Balance via `tallyxml.BuildTrialBalanceExport`.
2. **Local DuckDB Query**: Executes `GetLocalTrialBalance`.
3. **Exact Comparison**: Uses CockroachDB's `apd.Decimal` package for exact arbitrary-precision arithmetic to compare every ledger balance to the paisa.
4. **Summary & Output**:
   * Prints aggregate summary tables (`Total Debits`, `Total Credits`, `Differences`).
   * Displays missing ledgers (present in Tally but missing in DuckDB, or vice versa).
   * Generates a detail CSV export (`trial_balance.csv`).

---

## 6. Automated Self-Healing Reconciliation Engine

During synchronization cycles, `tally_app_xml` executes [`ReconcileTrialBalance`](file:///D:/TALLY_PROJECTS/tally_app_xml/internal/sync/sync.go#L900-L977) to automatically detect and repair missing or corrupted vouchers:

```
Step 1: Check Fiscal Year Aggregate Totals (Tally vs. Local DuckDB)
   │
   ├── If Totals Match  ──> Sync Success ("verified")
   │
   └── If Totals Mismatch
         │
         ▼
Step 2: Transition Run Status to "reconciling"
         │
         ▼
Step 3: Execute 12-Month Bucketing Check (getFiscalYearMonths)
         │  - Compare Tally vs. Local totals for each month individually
         │  - Isolate specific mismatched month ranges
         │
         ▼
Step 4: Execute Targeted Backfill Syncs
         │  - Run Date-Chunked Incremental Sync ONLY for mismatched months
         │
         ▼
Step 5: Verification Loop
         │  - Re-run overall fiscal year totals check
         │  - If resolved ──> Mark "verified"
         │  - If variance remains ──> Log to SQLite validation_skips
```

---

## 7. Complete Evaluation of All Reports in `tally_app_xml`

Beyond the Trial Balance, `tally_app_xml` includes several audit and operational reports across both DuckDB and SQLite:

| Report / View Name | Database Engine | Location in Code | Purpose & Function |
| :--- | :--- | :--- | :--- |
| **`reports.trial_balance`** | DuckDB | [`duckdb.go:180`](file:///D:/TALLY_PROJECTS/tally_app_xml/internal/duckdb/duckdb.go#L180) | Live dynamic double-entry Trial Balance report. |
| **`reports.ledgers_all`** | DuckDB | [`duckdb.go:158`](file:///D:/TALLY_PROJECTS/tally_app_xml/internal/duckdb/duckdb.go#L158) | Base view unioning physical ledgers with virtual Stock-in-Hand opening values. |
| **`reports.deleted_ledger_with_activity`** | DuckDB | [`duckdb.go:203`](file:///D:/TALLY_PROJECTS/tally_app_xml/internal/duckdb/duckdb.go#L203) | Audit view flagging soft-deleted ledgers with non-zero active voucher lines. |
| **`control_plane.validation_skips`** | SQLite | [`sqlite.go:88`](file:///D:/TALLY_PROJECTS/tally_app_xml/internal/sqlite/sqlite.go) | Audit log recording vouchers skipped due to referential or balancing errors. |
| **`control_plane.tombstone_log`** | SQLite | [`sqlite.go:76`](file:///D:/TALLY_PROJECTS/tally_app_xml/internal/sqlite/sqlite.go) | Audit trail of soft-deleted vouchers removed from Tally Prime. |
| **`control_plane.sync_runs`** | SQLite | [`sqlite.go:56`](file:///D:/TALLY_PROJECTS/tally_app_xml/internal/sqlite/sqlite.go) | Operational log tracking run tokens, phases, row counts, and status (`committed`, `guard_tripped`, `mismatch`). |
| **`trial_balance.csv`** | File System | [`main.go:215`](file:///D:/TALLY_PROJECTS/tally_app_xml/cmd/tally_sync/main.go#L215) | CSV export generated during `tally_sync reconcile` runs. |

---

## 8. PostgreSQL Implementation Guide

For a pure **PostgreSQL stack** (using Go + `pgx/v5`), the reporting views and date-range queries translate directly:

### 8.1 PostgreSQL Reporting Views

```sql
CREATE SCHEMA IF NOT EXISTS reports;

-- Base View
CREATE OR REPLACE VIEW reports.ledgers_all AS
SELECT 
    company_id, ledger_guid, name, parent_group, opening_balance, is_deleted, FALSE AS is_virtual
FROM tally_data.ledgers
UNION ALL
SELECT 
    company_id, 'virtual-stock-guid' AS ledger_guid, 'Stock-in-Hand' AS name, 'Current Assets' AS parent_group,
    COALESCE(SUM(opening_value), 0.0000) AS opening_balance, FALSE AS is_deleted, TRUE AS is_virtual
FROM tally_data.stock_items
WHERE NOT is_deleted
GROUP BY company_id;

-- Dynamic Trial Balance View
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

### 8.2 PostgreSQL Date-Range Query Function (`pgx/v5` & DBTX)

```go
package postgres

import (
    "context"
    "fmt"
    "github.com/cockroachdb/apd/v3"
    "github.com/jackc/pgx/v5"
    "github.com/jackc/pgx/v5/pgconn"
)

type DBTX interface {
    Exec(ctx context.Context, sql string, arguments ...any) (pgconn.CommandTag, error)
    Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
    QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

type TrialBalanceRow struct {
    LedgerName     string
    ClosingBalance apd.Decimal
}

func GetPostgresTrialBalance(ctx context.Context, db DBTX, companyID, fromDate, toDate string) ([]TrialBalanceRow, error) {
    query := `
    WITH pre_sums AS (
        SELECT 
            vl.ledger_guid,
            SUM(CASE WHEN vl.side = 'debit' THEN vl.amount ELSE 0 END) AS pre_debit,
            SUM(CASE WHEN vl.side = 'credit' THEN vl.amount ELSE 0 END) AS pre_credit
        FROM tally_data.voucher_lines vl
        JOIN tally_data.vouchers v ON vl.company_id = v.company_id AND vl.voucher_guid = v.voucher_guid
        WHERE vl.company_id = $1 AND NOT v.is_deleted AND NOT v.is_cancelled
          AND v.vch_date < $2::DATE
        GROUP BY vl.ledger_guid
    ),
    range_sums AS (
        SELECT 
            vl.ledger_guid,
            SUM(CASE WHEN vl.side = 'debit' THEN vl.amount ELSE 0 END) AS range_debit,
            SUM(CASE WHEN vl.side = 'credit' THEN vl.amount ELSE 0 END) AS range_credit
        FROM tally_data.voucher_lines vl
        JOIN tally_data.vouchers v ON vl.company_id = v.company_id AND vl.voucher_guid = v.voucher_guid
        WHERE vl.company_id = $1 AND NOT v.is_deleted AND NOT v.is_cancelled
          AND v.vch_date >= $2::DATE AND v.vch_date <= $3::DATE
        GROUP BY vl.ledger_guid
    )
    SELECT 
        l.name,
        (l.opening_balance + COALESCE(p.pre_debit, 0) - COALESCE(p.pre_credit, 0)
         + COALESCE(r.range_debit, 0) - COALESCE(r.range_credit, 0))::TEXT AS closing_balance
    FROM reports.ledgers_all l
    LEFT JOIN pre_sums p ON l.ledger_guid = p.ledger_guid
    LEFT JOIN range_sums r ON l.ledger_guid = r.ledger_guid
    WHERE l.company_id = $1 AND NOT l.is_virtual;`

    rows, err := db.Query(ctx, query, companyID, fromDate, toDate)
    if err != nil {
        return nil, fmt.Errorf("postgres trial balance query: %w", err)
    }
    defer rows.Close()

    var results []TrialBalanceRow
    for rows.Next() {
        var name, clBalStr string
        if err := rows.Scan(&name, &clBalStr); err != nil {
            return nil, err
        }
        d, _, err := apd.NewFromString(clBalStr)
        if err != nil {
            return nil, fmt.Errorf("parse decimal %q: %w", clBalStr, err)
        }
        results = append(results, TrialBalanceRow{
            LedgerName:     name,
            ClosingBalance: *d,
        })
    }
    return results, nil
}
```
