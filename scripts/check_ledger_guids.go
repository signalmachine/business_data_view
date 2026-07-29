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
		fmt.Printf("db pool error: %v\n", err)
		return
	}
	defer pool.Close()

	var compID string
	_ = pool.QueryRow(ctx, "SELECT company_id FROM tally.companies LIMIT 1").Scan(&compID)

	// Check if ledger_guid 79e70641-04c0-5d3d-b943-f426c9197156 exists in tally.ledgers
	var count int
	var lname string
	_ = pool.QueryRow(ctx, "SELECT COUNT(*), COALESCE(MAX(name), '') FROM tally.ledgers WHERE company_id = $1 AND ledger_guid = '79e70641-04c0-5d3d-b943-f426c9197156'", compID).Scan(&count, &lname)
	fmt.Printf("Ledger 79e70641-04c0-5d3d-b943-f426c9197156 count in tally.ledgers: %d (name: %q)\n", count, lname)

	// Check distinct ledger_guids in tally.voucher_lines vs tally.ledgers
	var vlDistinct int
	_ = pool.QueryRow(ctx, "SELECT COUNT(DISTINCT ledger_guid) FROM tally.voucher_lines WHERE company_id = $1", compID).Scan(&vlDistinct)
	fmt.Printf("Distinct ledger_guids in tally.voucher_lines: %d\n", vlDistinct)

	var lDistinct int
	_ = pool.QueryRow(ctx, "SELECT COUNT(DISTINCT ledger_guid) FROM tally.ledgers WHERE company_id = $1", compID).Scan(&lDistinct)
	fmt.Printf("Distinct ledger_guids in tally.ledgers: %d\n", lDistinct)

	// Sample 5 ledgers from tally.ledgers with their name and ledger_guid
	lRows, _ := pool.Query(ctx, "SELECT ledger_guid, name, parent_group FROM tally.ledgers WHERE company_id = $1 LIMIT 5", compID)
	fmt.Println("\nSample Ledgers from tally.ledgers:")
	for lRows.Next() {
		var guid, name, parent string
		lRows.Scan(&guid, &name, &parent)
		fmt.Printf("Ledger Name: %-30s | GUID: %s | Parent: %s\n", name, guid, parent)
	}
	lRows.Close()
}
