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

	var vlCount int
	_ = pool.QueryRow(ctx, "SELECT COUNT(*) FROM tally.voucher_lines WHERE company_id = $1", compID).Scan(&vlCount)
	fmt.Printf("tally.voucher_lines count for company: %d\n", vlCount)

	// Check sample vouchers
	vRows, _ := pool.Query(ctx, "SELECT voucher_guid, voucher_type, voucher_number, party_ledger, amount FROM tally.vouchers WHERE company_id = $1 LIMIT 5", compID)
	fmt.Println("\nSample Vouchers:")
	for vRows.Next() {
		var guid, vType, vNo, party string
		var amount float64
		vRows.Scan(&guid, &vType, &vNo, &party, &amount)
		fmt.Printf("Voucher GUID: %s | Type: %s | No: %s | Party: %s | Amount: %.2f\n", guid, vType, vNo, party, amount)
	}
	vRows.Close()

	// Check sample voucher_lines
	vlRows, _ := pool.Query(ctx, "SELECT voucher_guid, line_order, ledger_guid, ledger_name, amount, side FROM tally.voucher_lines WHERE company_id = $1 LIMIT 5", compID)
	fmt.Println("\nSample Voucher Lines:")
	for vlRows.Next() {
		var vguid, lguid, lname, side string
		var order int
		var amount float64
		vlRows.Scan(&vguid, &order, &lguid, &lname, &amount, &side)
		fmt.Printf("VLine VGuid: %s | Order: %d | LedgerGuid: %s | LedgerName: %s | Amount: %.2f | Side: %s\n", vguid, order, lguid, lname, amount, side)
	}
	vlRows.Close()
}
