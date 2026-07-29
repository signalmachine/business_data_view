# 05 - Database Integration & Financial Precision

This guide describes database integration standards for AI agents, including how to handle persistence across different relational databases and math precision conventions.

## Database-Agnostic Design

The `agent` package is completely decoupled from any specific database driver or database technology. It does not import any SQL libraries or enforce a storage schema. 

* **History Persistence**: The execution loop (`Run`) receives a slice of `responses.ResponseInputItemUnionParam` items and returns the updated slice in `RunResult.Items`. It is the caller's choice to serialize this slice (usually to JSON) and store it in any database (such as **Postgres** or **SQLite**).
* **Tool Dependencies**: Your `ToolHandler` functions execute within your application context and can close over any database connection pools (`*sql.DB`, `*pgxpool.Pool`, etc.) without the helper package being aware.

---

## Relational Model Over ORMs

Do not use ORMs. Rely on schema-first relational designs. Application code should wrap database accesses using functions accepting `DBTX`, enabling compatibility with both `*sql.DB` and transactional `*sql.Tx`:

```go
type DBTX interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}
```

### Storing Conversation History in Postgres (JSONB)
If your application uses Postgres, you can serialize the history slice to JSON and store it in a `jsonb` column:

```sql
CREATE TABLE agent_sessions (
    session_id UUID PRIMARY KEY,
    history JSONB NOT NULL DEFAULT '[]'::jsonb,
    updated_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP
);
```

You can save and load history directly using standard database queries:

```go
import (
	"context"
	"encoding/json"
	"github.com/openai/openai-go/v3/responses"
)

func SaveHistory(ctx context.Context, db DBTX, sessionID string, items []responses.ResponseInputItemUnionParam) error {
	data, err := json.Marshal(items)
	if err != nil {
		return err
	}
	_, err = db.ExecContext(ctx, `
		INSERT INTO agent_sessions (session_id, history, updated_at) 
		VALUES ($1, $2, CURRENT_TIMESTAMP)
		ON CONFLICT (session_id) DO UPDATE SET history = $2, updated_at = CURRENT_TIMESTAMP`, 
		sessionID, data,
	)
	return err
}

func LoadHistory(ctx context.Context, db DBTX, sessionID string) ([]responses.ResponseInputItemUnionParam, error) {
	var data []byte
	err := db.QueryRowContext(ctx, `SELECT history FROM agent_sessions WHERE session_id = $1`, sessionID).Scan(&data)
	if err != nil {
		return nil, err
	}
	var items []responses.ResponseInputItemUnionParam
	if err := json.Unmarshal(data, &items); err != nil {
		return nil, err
	}
	return items, nil
}
```

---

## SQLite Concurrency (WAL Mode)

When building embedded Go utilities with SQLite (using cgo-free `modernc.org/sqlite`), writes must be serialized because SQLite is single-writer.
1. Enable WAL mode: `PRAGMA journal_mode=WAL`
2. Set a busy timeout: `PRAGMA busy_timeout=5000`
3. Serialize writes using application-level mutexes or single-writer queues.

---

## Precision Money Handling

Do not represent currency using `float64` (to avoid rounding errors) or `int64` (which limits flexibility for varying decimal scales in double-entry bookkeeping).

1. **Go Representation**: Use the `github.com/cockroachdb/apd` package to handle arbitrary precision decimals.
2. **SQLite Representation**: Store money values as `TEXT` in SQLite with `STRICT` tables and explicit `CHECK` constraints to ensure data sanitization.

### Struct Tags and Schema Mapping
When using `apd.Decimal` inside tool parameter structs, write custom JSON marshallers/unmarshallers or map them explicitly in schema reflection:

```go
import "github.com/cockroachdb/apd"

type Transaction struct {
	// Store as string in JSON for precision compatibility
	Amount string `json:"amount" jsonschema:"type=string" jsonschema_description:"Transaction amount (e.g. '12.50')"`
}

// Convert within handler
func handlePayment(rawAmount string) error {
	dec, _, err := apd.NewFromString(rawAmount)
	if err != nil {
		return fmt.Errorf("invalid decimal: %w", err)
	}
	// Execute double-entry accounting updates...
	return nil
}
```

### SQLite Strict Table Schema Example:
```sql
CREATE TABLE ledger_entries (
    entry_id TEXT PRIMARY KEY,
    account_id TEXT NOT NULL,
    amount TEXT NOT NULL CHECK (amount GLOB '*[0-9]*'), -- Basic numeric constraint
    created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
) STRICT;
```
This guarantees that money values are handled correctly, safely, and with infinite precision throughout your AI agent's execution cycle.
