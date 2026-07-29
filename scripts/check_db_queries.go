//go:build ignore

package main

import (
	"context"
	"fmt"
	"os"

	"business_data_view/internal/config"
	"github.com/jackc/pgx/v5/pgxpool"
)

func main() {
	config.LoadEnv()
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, os.Getenv("DATABASE_URL"))
	if err != nil {
		fmt.Printf("db error: %v\n", err)
		return
	}
	defer pool.Close()

	var compID string
	_ = pool.QueryRow(ctx, "SELECT company_id FROM tally.companies LIMIT 1").Scan(&compID)
	fmt.Printf("Testing with Company ID: %s\n\n", compID)

	// 1. Check reports.trial_balance
	var tbCount int
	_ = pool.QueryRow(ctx, "SELECT COUNT(*) FROM reports.trial_balance WHERE company_id = $1", compID).Scan(&tbCount)
	fmt.Printf("reports.trial_balance row count for company: %d\n", tbCount)

	// 2. Check reports.pnl
	var pnlCount int
	_ = pool.QueryRow(ctx, "SELECT COUNT(*) FROM reports.pnl WHERE company_id = $1", pnlCount).Scan(&pnlCount)
	fmt.Printf("reports.pnl row count for company: %d\n", pnlCount)

	// 3. Check tally.vouchers
	var vchCount int
	_ = pool.QueryRow(ctx, "SELECT COUNT(*) FROM tally.vouchers WHERE company_id = $1", compID).Scan(&vchCount)
	fmt.Printf("tally.vouchers row count for company: %d\n", vchCount)

	// 4. Check tally.ledger_entries
	var leCount int
	_ = pool.QueryRow(ctx, "SELECT COUNT(*) FROM tally.ledger_entries").Scan(&leCount)
	fmt.Printf("tally.ledger_entries total count: %d\n", leCount)

	// 5. Check tally.ledgers
	var lCount int
	_ = pool.QueryRow(ctx, "SELECT COUNT(*) FROM tally.ledgers WHERE company_id = $1", compID).Scan(&lCount)
	fmt.Printf("tally.ledgers count for company: %d\n", lCount)

	// 6. Check views definition or refresh status if trial_balance / pnl are views!
	var viewType string
	err = pool.QueryRow(ctx, "SELECT table_type FROM information_schema.tables WHERE table_schema = 'reports' AND table_name = 'trial_balance'").Scan(&viewType)
	fmt.Printf("reports.trial_balance table_type: %s (err: %v)\n", viewType, err)
}
