# Phase 5: REPL Development Interface

During the development, testing, and data verification phases, the application uses a command-line **REPL (Read-Eval-Print Loop)** shell. This allows engineers to trigger sync operations, execute PostgreSQL queries, print financial statements, and verify accounting rules directly from a terminal before the Svelte web frontend is built.

---

## 1. REPL Engine Architecture

The REPL runs inside the monorepo. It can be built and run on either the developer's machine or the server. It imports the server's `store` package. To prevent accidental data mutation or deletion during ad-hoc queries, the REPL maintains a dedicated read-only connection pool via `*pgxpool.Pool`.

### 1.1 REPL Core Interface (Go / Native pgx/v5)
Create `/internal/repl/repl.go`:

```go
package repl

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"strings"

	"business_data_view/internal/store"
	"github.com/cockroachdb/apd"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Shell struct {
	pool      *pgxpool.Pool // Connected using restricted read-only credentials
	companyID uuid.UUID     // Validated company UUID context for the session
}

func New(pool *pgxpool.Pool, rawCompanyID string) (*Shell, error) {
	parsedID, err := uuid.Parse(rawCompanyID)
	if err != nil {
		return nil, fmt.Errorf("invalid company UUID %q: %w", rawCompanyID, err)
	}
	return &Shell{
		pool:      pool,
		companyID: parsedID,
	}, nil
}

func (s *Shell) Run() {
	reader := bufio.NewReader(os.Stdin)
	fmt.Println("=== Tally Mirror REPL Development Shell ===")
	fmt.Printf("Active Company Context: %s\n", s.companyID)
	fmt.Println("Type 'help' for a list of commands, or 'exit' to quit.")

	for {
		fmt.Print("tally-mirror> ")
		input, err := reader.ReadString('\n')
		if err != nil {
			fmt.Fprintln(os.Stderr, "Error reading input:", err)
			return
		}

		cmd := strings.TrimSpace(input)
		if cmd == "" {
			continue
		}

		if cmd == "exit" || cmd == "quit" {
			fmt.Println("Exiting REPL.")
			break
		}

		s.executeCommand(cmd)
	}
}
```

---

## 2. REPL Commands Specification & Read-Only Role

### 2.1 Ad-Hoc Read-Only Database Role (PostgreSQL)
To ensure safety when executing free-form SQL from the REPL command line, ad-hoc queries run under a dedicated read-only PostgreSQL role:

```sql
CREATE ROLE tally_repl_readonly LOGIN PASSWORD 'repl_readonly_password';
GRANT USAGE ON SCHEMA tally, reports, analytics TO tally_repl_readonly;
GRANT SELECT ON ALL TABLES IN SCHEMA tally, reports, analytics TO tally_repl_readonly;
```

### 2.2 Command Router & Safe Query Execution (Native pgx/v5)
```go
func (s *Shell) executeCommand(input string) {
	parts := strings.Fields(input)
	cmd := parts[0]
	args := parts[1:]

	ctx := context.Background()

	switch cmd {
	case "help":
		s.printHelp()
	case "company":
		if len(args) > 0 && args[0] == "list" {
			s.cmdCompanyList(ctx)
		} else if len(args) > 0 && args[0] == "discover" {
			s.cmdCompanyDiscover(ctx)
		} else {
			fmt.Println("Usage: company [list|discover]")
		}
	case "sync":
		if len(args) > 1 && args[0] == "backfill" {
			s.cmdSyncBackfill(ctx, args[1])
		} else if len(args) > 0 && args[0] == "run" {
			s.cmdSyncRun(ctx, args[1:])
		} else {
			fmt.Println("Usage: sync [backfill <id>|run <id>|run all]")
		}
	case "trial-balance":
		s.cmdTrialBalance(ctx)
	case "outliers":
		s.cmdOutliers(ctx)
	case "query":
		s.cmdAdhocQuery(ctx, strings.Join(args, " "))
	default:
		fmt.Printf("Unknown command '%s'. Type 'help' for options.\n", cmd)
	}
}

func (s *Shell) cmdAdhocQuery(ctx context.Context, sqlQuery string) {
	trimmed := strings.TrimSpace(strings.ToUpper(sqlQuery))
	if !strings.HasPrefix(trimmed, "SELECT") && !strings.HasPrefix(trimmed, "WITH") {
		fmt.Println("Error: Only SELECT and WITH query statements are permitted in the REPL shell.")
		return
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		fmt.Printf("Transaction error: %v\n", err)
		return
	}
	defer tx.Rollback(ctx)

	// Populate app.company_id session GUC for Row-Level Security (RLS) policies
	if _, err := tx.Exec(ctx, "SET LOCAL app.company_id = $1", s.companyID.String()); err != nil {
		fmt.Printf("Failed to set RLS context: %v\n", err)
		return
	}

	rows, err := tx.Query(ctx, sqlQuery)
	if err != nil {
		fmt.Printf("Query error: %v\n", err)
		return
	}
	defer rows.Close()

	// Output query results ...
}

func (s *Shell) printHelp() {
	fmt.Println("Available commands:")
	fmt.Println("  company list       List all registered companies and their sync state")
	fmt.Println("  company discover   Discover companies open in Tally + auto-onboard new ones")
	fmt.Println("  sync backfill <id> Full backfill for a company from books start")
	fmt.Println("  sync run <id>      Incremental sync for one company")
	fmt.Println("  sync run all       Incremental sync for all active companies")
	fmt.Println("  trial-balance      Print the current trial balance table using PostgreSQL")
	fmt.Println("  outliers           List statistical amount outliers detected in vouchers")
	fmt.Println("  query <SQL>        Execute raw read-only SQL query directly on the tenant database")
	fmt.Println("  exit               Quit shell")
}
```

### 2.3 Print Trial Balance Command (PostgreSQL / Native pgx/v5 Integration)
This command demonstrates querying the Trial Balance view with transaction-scoped RLS session state, formatting the output to the terminal:

```go
func (s *Shell) cmdTrialBalance(ctx context.Context) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		fmt.Printf("Transaction error: %v\n", err)
		return
	}
	defer tx.Rollback(ctx)

	// Set RLS tenant context prior to querying reporting views
	if _, err := tx.Exec(ctx, "SET LOCAL app.company_id = $1", s.companyID.String()); err != nil {
		fmt.Printf("Failed to set RLS context: %v\n", err)
		return
	}

	// Query the Trial Balance view created in Phase 4
	rows, err := tx.Query(ctx, `
		SELECT ledger_name, parent_group, opening_balance, total_debit, total_credit, closing_balance 
		FROM reports.trial_balance
		WHERE company_id = $1
		ORDER BY parent_group, ledger_name
	`, s.companyID)
	if err != nil {
		fmt.Printf("Query error: %v\n", err)
		return
	}
	defer rows.Close()

	// Format print output
	fmt.Printf("%-30s | %-20s | %-12s | %-12s | %-12s | %-12s\n", "Ledger Name", "Parent Group", "Opening", "Debits", "Credits", "Closing")
	fmt.Println(strings.Repeat("-", 110))

	for rows.Next() {
		var name, group string
		var openStr, debStr, credStr, closeBalStr string
		if err := rows.Scan(&name, &group, &openStr, &debStr, &credStr, &closeBalStr); err != nil {
			fmt.Printf("Row scan error: %v\n", err)
			return
		}

		open, _, _ := apd.NewFromString(openStr)
		deb, _, _ := apd.NewFromString(debStr)
		cred, _, _ := apd.NewFromString(credStr)
		closeBal, _, _ := apd.NewFromString(closeBalStr)

		fmt.Printf("%-30.30s | %-20.20s | %12s | %12s | %12s | %12s\n", 
			name, group, open.Text('f'), deb.Text('f'), cred.Text('f'), closeBal.Text('f'))
	}
}
```

---

## 3. Verification & Testing via REPL

During integration testing, engineers can use the REPL to run verification scripts:

1. **Verify Balance Sheet Net-Zero Invariant:**
   ```bash
   tally-mirror> query SELECT SUM(closing_balance) FROM reports.trial_balance WHERE company_id = 'some-uuid'
   # Expecting: 0.00 (balanced double-entry)
   ```
2. **Execute Raw SQL Experiments:**
   If an auditor requests a custom query, developers can test the PostgreSQL syntax in the REPL safely:
   ```bash
   tally-mirror> query SELECT voucher_type, COUNT(*) FROM tally.vouchers GROUP BY voucher_type
   ```
3. **Mutation Rejection Test:**
   Verify that mutating queries are blocked:
   ```bash
   tally-mirror> query DELETE FROM tally.vouchers
   # Output: Error: Only SELECT and WITH query statements are permitted in the REPL shell.
   ```

---

## 4. Verification Plan

1. **REPL Command Parsing Test:** Execute the REPL, enter an empty line, space characters, and check that it does not crash. Type `invalidcmd` and verify the output error message.
2. **Read-Only Safety Verification:** Attempt a `DELETE` or `DROP` statement via the `query` command, verifying that it is rejected both by Go code validation and by database role permissions.
3. **Session Cleanup Verification:** Execute a query in the REPL. Check Postgres connections (`SELECT count(*) FROM pg_stat_activity`) before, during, and after the command. Verify that the SQL connections are cleanly released back to the connection pool.
