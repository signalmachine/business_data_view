# 07 - Read-Path Analytics with DuckDB

This guide describes how to implement a high-performance read-path analytics engine by attaching your SQLite database file read-only to DuckDB.

---

## The Read/Write Separation Architecture

To guarantee that heavy analytical queries (such as summaries, counts, and financial ledger audits) do not block your write transaction pipeline:
1. **SQLite (Write-Path)**: Acts as the sole write path. Highly serialized, single-writer configurations using WAL mode ensure transactional integrity.
2. **DuckDB (Read-Path)**: Attaches the SQLite database file **read-only** using the `sqlite_scanner` extension. No analytical query will block SQLite writes, and DuckDB handles read/vector aggregations with high columnar efficiency.

```
                  ┌──────────────────────┐
                  │      AI Agent        │
                  └──────────┬───────────┘
                             │
            ┌────────────────┴────────────────┐
            │ Writes (Tx)                     │ Reads (SQL/Analytics)
            ▼                                 ▼
Ledger: ┌──────────────┐ Read-Only Attach ┌──────────────┐
SQLite  │  ledger.db   │ ═══════════════> │    DuckDB    │
        └──────────────┘ (sqlite_scanner) └──────────────┘
```

---

## Attaching SQLite to DuckDB

To query SQLite tables from DuckDB, load and attach the SQLite database file:

```sql
-- 1. Install and load the sqlite extension (usually auto-loaded by DuckDB)
INSTALL sqlite;
LOAD sqlite;

-- 2. Attach the SQLite file read-only
ATTACH 'ledger.db' AS sqlite_db (TYPE SQLITE, READ_ONLY);
```

Once attached, tables inside the SQLite file are transparently available under the attached namespace:
```sql
SELECT account_id, sum(cast(amount AS DOUBLE)) as balance
FROM sqlite_db.ledger_entries
GROUP BY account_id;
```

---

## Go Integration (`github.com/duckdb/duckdb-go`)

Use the official `duckdb-go` driver to open a connection and configure the attached database.

```go
package myapp

import (
	"context"
	"database/sql"
	"fmt"

	_ "github.com/duckdb/duckdb-go"
)

type AnalyticsEngine struct {
	duckDB *sql.DB
}

func NewAnalyticsEngine(sqlitePath string) (*AnalyticsEngine, error) {
	// 1. Open an in-memory DuckDB database (or file-backed if caching views)
	db, err := sql.Open("duckdb", "")
	if err != nil {
		return nil, fmt.Errorf("failed to open duckdb: %w", err)
	}

	// 2. Load the sqlite extension and attach the SQLite file read-only
	_, err = db.Exec("INSTALL sqlite; LOAD sqlite;")
	if err != nil {
		db.Close()
		return nil, fmt.Errorf("failed to load sqlite extension: %w", err)
	}

	attachCmd := fmt.Sprintf("ATTACH '%s' AS sqlite_db (TYPE SQLITE, READ_ONLY);", sqlitePath)
	_, err = db.Exec(attachCmd)
	if err != nil {
		db.Close()
		return nil, fmt.Errorf("failed to attach sqlite db: %w", err)
	}

	return &AnalyticsEngine{duckDB: db}, nil
}

func (ae *AnalyticsEngine) Close() error {
	return ae.duckDB.Close()
}

// GetLedgerSummary runs analytical calculations over the attached SQLite ledger table
func (ae *AnalyticsEngine) GetLedgerSummary(ctx context.Context) (float64, error) {
	var total float64
	query := `
		SELECT coalesce(sum(cast(amount AS DOUBLE)), 0.0) 
		FROM sqlite_db.ledger_entries`
	
	err := ae.duckDB.QueryRowContext(ctx, query).Scan(&total)
	if err != nil {
		return 0, err
	}
	return total, nil
}
```

---

## Migration & Version Control

Any custom database views, macros, or analytics schemas constructed on the DuckDB-side should be managed deliberately:
1. Version-control DuckDB initialization scripts containing views/macros definition.
2. Initialize and migrate those views dynamically inside your `NewAnalyticsEngine` constructor after attaching the SQLite DB.
3. Keep the SQL dialects clean: use SQLite-conforming types when writing to SQLite, and cast them to DuckDB types (like casting stored money `TEXT` to `DOUBLE` or `DECIMAL`) inside your read-path analytical views.
