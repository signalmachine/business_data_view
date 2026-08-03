package repl

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"regexp"
	"strings"

	"business_data_view/internal/store"
	"github.com/cockroachdb/apd/v3"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Shell struct {
	pool      *pgxpool.Pool
	companyID uuid.UUID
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
	fmt.Println("=== Business Data View REPL Development Shell ===")
	fmt.Printf("Active Company Context: %s\n", s.companyID)
	fmt.Println("Type 'help' for a list of commands, or 'exit' to quit.")

	for {
		fmt.Print("tally-repl> ")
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
		} else {
			fmt.Println("Usage: company list")
		}
	case "trial-balance":
		s.cmdTrialBalance(ctx)
	case "outliers":
		s.cmdOutliers(ctx)
	case "connector-health":
		s.cmdConnectorHealth(ctx)
	case "query":
		s.cmdAdhocQuery(ctx, strings.Join(args, " "))
	default:
		fmt.Printf("Unknown command '%s'. Type 'help' for options.\n", cmd)
	}
}

func (s *Shell) cmdCompanyList(ctx context.Context) {
	if s.companyID == uuid.Nil {
		fmt.Println("No active company context set. Use 'use <company_id>' to select a company context first.")
		return
	}
	rows, err := s.pool.Query(ctx, `
		SELECT company_id, display_name, tally_guid 
		FROM tally.companies 
		WHERE owner_user_id = (SELECT owner_user_id FROM tally.companies WHERE company_id = $1)
	`, s.companyID)
	if err != nil {
		fmt.Printf("Error listing companies: %v\n", err)
		return
	}
	defer rows.Close()

	fmt.Printf("%-36s | %-30s | %-20s\n", "Company ID", "Display Name", "Tally GUID")
	fmt.Println(strings.Repeat("-", 90))

	for rows.Next() {
		var id uuid.UUID
		var name, guid string
		if err := rows.Scan(&id, &name, &guid); err != nil {
			fmt.Printf("Scan error: %v\n", err)
			return
		}
		fmt.Printf("%-36s | %-30.30s | %-20s\n", id, name, guid)
	}
}

func (s *Shell) cmdTrialBalance(ctx context.Context) {
	err := store.WithTenantTx(ctx, s.pool, s.companyID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			SELECT ledger_name, parent_group, opening_balance::text, total_debit::text, total_credit::text, closing_balance::text 
			FROM reports.trial_balance
			WHERE company_id = $1
			ORDER BY parent_group, ledger_name
		`, s.companyID)
		if err != nil {
			return err
		}
		defer rows.Close()

		fmt.Printf("%-30s | %-20s | %-12s | %-12s | %-12s | %-12s\n", "Ledger Name", "Parent Group", "Opening", "Debits", "Credits", "Closing")
		fmt.Println(strings.Repeat("-", 110))

		for rows.Next() {
			var name, group, openStr, debStr, credStr, closeBalStr string
			if err := rows.Scan(&name, &group, &openStr, &debStr, &credStr, &closeBalStr); err != nil {
				return err
			}

			open, condOpen, errOpen := apd.NewFromString(openStr)
			deb, condDeb, errDeb := apd.NewFromString(debStr)
			cred, condCred, errCred := apd.NewFromString(credStr)
			closeBal, condClose, errClose := apd.NewFromString(closeBalStr)

			openVal := openStr
			if errOpen == nil && !condOpen.Any() {
				openVal = open.String()
			}
			debVal := debStr
			if errDeb == nil && !condDeb.Any() {
				debVal = deb.String()
			}
			credVal := credStr
			if errCred == nil && !condCred.Any() {
				credVal = cred.String()
			}
			closeVal := closeBalStr
			if errClose == nil && !condClose.Any() {
				closeVal = closeBal.String()
			}

			fmt.Printf("%-30.30s | %-20.20s | %12s | %12s | %12s | %12s\n", 
				name, group, openVal, debVal, credVal, closeVal)
		}
		return rows.Err()
	})
	if err != nil {
		fmt.Printf("Trial balance error: %v\n", err)
	}
}

func (s *Shell) cmdOutliers(ctx context.Context) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		fmt.Printf("Transaction error: %v\n", err)
		return
	}
	defer tx.Rollback(ctx)

	if _, err := tx.Exec(ctx, "SET LOCAL app.company_id = $1", s.companyID.String()); err != nil {
		fmt.Printf("Failed to set RLS context: %v\n", err)
		return
	}

	rows, err := tx.Query(ctx, `
		SELECT vch_date::text, party_name, total_cash_paid_today::text 
		FROM analytics.cash_threshold_violations
		WHERE company_id = $1
	`, s.companyID)
	if err != nil {
		fmt.Printf("Query error: %v\n", err)
		return
	}
	defer rows.Close()

	fmt.Println("=== Cash Threshold Violations (> ₹10,000) ===")
	for rows.Next() {
		var dateStr, partyStr, amtStr string
		if err := rows.Scan(&dateStr, &partyStr, &amtStr); err != nil {
			fmt.Printf("Scan error: %v\n", err)
			return
		}
		fmt.Printf("Date: %s | Party: %-25s | Total Paid: ₹%s\n", dateStr, partyStr, amtStr)
	}
}

var (
	commentRegex       = regexp.MustCompile(`(?s)/\*.*?\*/|--[^\r\n]*`)
	forbiddenWordRegex = regexp.MustCompile(`(?i)\b(DROP|ALTER|TRUNCATE|INSERT|UPDATE|DELETE|GRANT|REVOKE|SET)\b`)
)

// IsQueryAllowed checks whether an adhoc SQL query string is restricted to a single read-only SELECT or WITH statement.
func IsQueryAllowed(sqlQuery string) bool {
	// Strip SQL comments before pattern matching and checking query type
	stripped := commentRegex.ReplaceAllString(sqlQuery, " ")
	trimmed := strings.TrimSpace(stripped)
	if trimmed == "" {
		return false
	}
	upper := strings.ToUpper(trimmed)
	if !strings.HasPrefix(upper, "SELECT") && !strings.HasPrefix(upper, "WITH") {
		return false
	}
	// Prohibit multi-statement execution via semicolons outside string literals
	inString := false
	for i := 0; i < len(trimmed); i++ {
		ch := trimmed[i]
		if ch == '\'' {
			inString = !inString
		} else if ch == ';' && !inString {
			// Trailing semicolon at the very end of string is allowed if no extra statement follows
			rest := strings.TrimSpace(trimmed[i+1:])
			if rest != "" {
				return false
			}
		}
	}
	// Prohibit DDL/DML mutation keywords via word boundary regex
	if forbiddenWordRegex.MatchString(trimmed) {
		return false
	}
	return true
}


func (s *Shell) cmdAdhocQuery(ctx context.Context, sqlQuery string) {
	if !IsQueryAllowed(sqlQuery) {
		fmt.Println("Error: Only SELECT and WITH query statements are permitted in the REPL shell.")
		return
	}


	tx, err := s.pool.Begin(ctx)
	if err != nil {
		fmt.Printf("Transaction error: %v\n", err)
		return
	}
	defer tx.Rollback(ctx)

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

	fieldDescs := rows.FieldDescriptions()
	headers := make([]string, len(fieldDescs))
	for i, fd := range fieldDescs {
		headers[i] = fd.Name
	}
	fmt.Println(strings.Join(headers, " | "))
	fmt.Println(strings.Repeat("-", 80))

	for rows.Next() {
		vals, err := rows.Values()
		if err != nil {
			fmt.Printf("Row error: %v\n", err)
			return
		}
		strVals := make([]string, len(vals))
		for i, v := range vals {
			strVals[i] = fmt.Sprintf("%v", v)
		}
		fmt.Println(strings.Join(strVals, " | "))
	}
}

func (s *Shell) cmdConnectorHealth(ctx context.Context) {
	if s.companyID == uuid.Nil {
		fmt.Println("No active company context set.")
		return
	}
	err := store.WithTenantTx(ctx, s.pool, s.companyID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			SELECT 
				COALESCE(display_name, 'Pending Discovery'), 
				COALESCE(connector_label, 'Unlabeled'), 
				health_status, 
				COALESCE(last_synced_at::text, 'Never')
			FROM analytics.connector_health
		`)
		if err != nil {
			return err
		}
		defer rows.Close()

		fmt.Printf("%-30s | %-20s | %-18s | %-20s\n", "Company Name", "Connector Label", "Health Status", "Last Synced At")
		fmt.Println(strings.Repeat("-", 95))

		for rows.Next() {
			var compName, label, status, lastSynced string
			if err := rows.Scan(&compName, &label, &status, &lastSynced); err != nil {
				return err
			}
			fmt.Printf("%-30.30s | %-20.20s | %-18s | %-20s\n", compName, label, status, lastSynced)
		}
		return rows.Err()
	})
	if err != nil {
		fmt.Printf("Connector health query error: %v\n", err)
	}
}

func (s *Shell) printHelp() {
	fmt.Println("Available commands:")
	fmt.Println("  company list      List registered companies")
	fmt.Println("  trial-balance     Print the current trial balance")
	fmt.Println("  outliers          List cash threshold warnings")
	fmt.Println("  connector-health  Display multi-connector sync health status")
	fmt.Println("  query <SQL>       Execute raw read-only SELECT or WITH SQL query")
	fmt.Println("  exit              Quit shell")
}
