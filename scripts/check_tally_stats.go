//go:build ignore

package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"text/tabwriter"

	"business_data_view/internal/config"
	"github.com/cockroachdb/apd/v3"
	"github.com/jackc/pgx/v5/pgxpool"
)

func main() {
	if err := config.LoadEnv(); err != nil {
		log.Printf("Warning: error loading .env: %v", err)
	}

	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		log.Fatalf("DATABASE_URL is not set")
	}

	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		log.Fatalf("Unable to connect to database: %v", err)
	}
	defer pool.Close()

	fmt.Println("================================================================================")
	fmt.Println("                   TALLY DATA STATISTICS REPORT (POSTGRES)")
	fmt.Println("================================================================================")

	// 1. Companies Overview
	var compCount int
	_ = pool.QueryRow(ctx, "SELECT COUNT(*) FROM tally.companies").Scan(&compCount)
	fmt.Printf("\n--- 1. Companies Overview (Total: %d) ---\n", compCount)

	rows, err := pool.Query(ctx, `
		SELECT company_id, display_name, tally_guid, COALESCE(gstin, 'N/A'), currently_open, is_active
		FROM tally.companies
		ORDER BY display_name
	`)
	if err == nil {
		w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
		fmt.Fprintln(w, "Company ID\tDisplay Name\tTally GUID\tGSTIN\tOpen?\tActive?")
		for rows.Next() {
			var id, name, guid, gstin string
			var open, active bool
			rows.Scan(&id, &name, &guid, &gstin, &open, &active)
			fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%v\t%v\n", id, name, guid, gstin, open, active)
		}
		rows.Close()
		w.Flush()
	}

	// Iterate over each company for detailed statistics
	compRows, err := pool.Query(ctx, "SELECT company_id, display_name FROM tally.companies WHERE is_active = TRUE")
	if err != nil {
		log.Fatalf("Failed to fetch companies: %v", err)
	}
	defer compRows.Close()

	for compRows.Next() {
		var companyID, companyName string
		compRows.Scan(&companyID, &companyName)

		fmt.Println("\n--------------------------------------------------------------------------------")
		fmt.Printf(" Company: %s (ID: %s)\n", companyName, companyID)
		fmt.Println("--------------------------------------------------------------------------------")

		// 2. Master Entity Breakdown
		var groupCount, ledgerCount, stockCount, godownCount int
		_ = pool.QueryRow(ctx, "SELECT COUNT(*) FROM tally.groups WHERE company_id = $1 AND NOT is_deleted", companyID).Scan(&groupCount)
		_ = pool.QueryRow(ctx, "SELECT COUNT(*) FROM tally.ledgers WHERE company_id = $1 AND NOT is_deleted", companyID).Scan(&ledgerCount)
		_ = pool.QueryRow(ctx, "SELECT COUNT(*) FROM tally.stock_items WHERE company_id = $1 AND NOT is_deleted", companyID).Scan(&stockCount)
		_ = pool.QueryRow(ctx, "SELECT COUNT(*) FROM tally.godowns WHERE company_id = $1 AND NOT is_deleted", companyID).Scan(&godownCount)

		fmt.Println("\n--- 2. Master Entities ---")
		fmt.Printf("  • Groups:      %d\n", groupCount)
		fmt.Printf("  • Ledgers:     %d\n", ledgerCount)
		fmt.Printf("  • Stock Items: %d\n", stockCount)
		fmt.Printf("  • Godowns:     %d\n", godownCount)

		// 3. Vouchers Breakdown
		var totalVouchers, activeVouchers, deletedVouchers, cancelledVouchers int
		_ = pool.QueryRow(ctx, "SELECT COUNT(*) FROM tally.vouchers WHERE company_id = $1", companyID).Scan(&totalVouchers)
		_ = pool.QueryRow(ctx, "SELECT COUNT(*) FROM tally.vouchers WHERE company_id = $1 AND NOT is_deleted AND NOT is_cancelled", companyID).Scan(&activeVouchers)
		_ = pool.QueryRow(ctx, "SELECT COUNT(*) FROM tally.vouchers WHERE company_id = $1 AND is_deleted = TRUE", companyID).Scan(&deletedVouchers)
		_ = pool.QueryRow(ctx, "SELECT COUNT(*) FROM tally.vouchers WHERE company_id = $1 AND is_cancelled = TRUE", companyID).Scan(&cancelledVouchers)

		var minDate, maxDate string
		_ = pool.QueryRow(ctx, "SELECT COALESCE(MIN(vch_date)::text, 'N/A'), COALESCE(MAX(vch_date)::text, 'N/A') FROM tally.vouchers WHERE company_id = $1", companyID).Scan(&minDate, &maxDate)

		fmt.Println("\n--- 3. Vouchers Summary ---")
		fmt.Printf("  • Total Vouchers:    %d\n", totalVouchers)
		fmt.Printf("  • Active Vouchers:   %d\n", activeVouchers)
		fmt.Printf("  • Deleted Vouchers:  %d\n", deletedVouchers)
		fmt.Printf("  • Cancelled Vchrs:   %d\n", cancelledVouchers)
		fmt.Printf("  • Date Range:        %s to %s\n", minDate, maxDate)

		// Vouchers by Type
		vTypeRows, err := pool.Query(ctx, `
			SELECT voucher_type, COUNT(*) 
			FROM tally.vouchers 
			WHERE company_id = $1 AND NOT is_deleted 
			GROUP BY voucher_type 
			ORDER BY COUNT(*) DESC
		`, companyID)
		if err == nil {
			fmt.Println("\n  Voucher Breakdown by Type:")
			w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
			for vTypeRows.Next() {
				var vType string
				var cnt int
				vTypeRows.Scan(&vType, &cnt)
				fmt.Fprintf(w, "    - %-20s\t: %d\n", vType, cnt)
			}
			vTypeRows.Close()
			w.Flush()
		}

		// 4. Voucher Lines & Financial Invariant Check
		var totalLines int
		var totalDebitStr, totalCreditStr string
		_ = pool.QueryRow(ctx, "SELECT COUNT(*) FROM tally.voucher_lines WHERE company_id = $1", companyID).Scan(&totalLines)
		_ = pool.QueryRow(ctx, "SELECT COALESCE(SUM(CASE WHEN side = 'debit' THEN amount ELSE 0 END)::text, '0') FROM tally.voucher_lines WHERE company_id = $1", companyID).Scan(&totalDebitStr)
		_ = pool.QueryRow(ctx, "SELECT COALESCE(SUM(CASE WHEN side = 'credit' THEN amount ELSE 0 END)::text, '0') FROM tally.voucher_lines WHERE company_id = $1", companyID).Scan(&totalCreditStr)

		debDec, _, _ := apd.NewFromString(totalDebitStr)
		credDec, _, _ := apd.NewFromString(totalCreditStr)
		diffDec := apd.New(0, 0)
		_, _ = apd.BaseContext.WithPrecision(34).Sub(diffDec, debDec, credDec)

		fmt.Println("\n--- 4. Double-Entry Voucher Lines & Invariants ---")
		fmt.Printf("  • Total Line Postings: %d\n", totalLines)
		fmt.Printf("  • Total Debits Sum:    ₹ %s\n", debDec.Text('f'))
		fmt.Printf("  • Total Credits Sum:   ₹ %s\n", credDec.Text('f'))
		fmt.Printf("  • Balance Difference:  ₹ %s (Debit - Credit)\n", diffDec.Text('f'))
		if diffDec.IsZero() {
			fmt.Println("  • Financial Status:    BALANCED (Perfect Double-Entry Compliance)")
		} else {
			fmt.Println("  • Financial Status:    IMBALANCED")
		}

		// 5. Reporting & Analytics Views Output
		var tbRows, pnlRows, bsRows int
		_ = pool.QueryRow(ctx, "SELECT COUNT(*) FROM reports.trial_balance WHERE company_id = $1", companyID).Scan(&tbRows)
		_ = pool.QueryRow(ctx, "SELECT COUNT(*) FROM reports.pnl WHERE company_id = $1", companyID).Scan(&pnlRows)
		_ = pool.QueryRow(ctx, "SELECT COUNT(*) FROM reports.balance_sheet WHERE company_id = $1", companyID).Scan(&bsRows)

		var gstMismatches, cashViolations, tdsViolations, structPay, relatedParty, sameDayRev, benford int
		_ = pool.QueryRow(ctx, "SELECT COUNT(*) FROM analytics.gst_tax_mismatch WHERE company_id = $1", companyID).Scan(&gstMismatches)
		_ = pool.QueryRow(ctx, "SELECT COUNT(*) FROM analytics.cash_threshold_violations WHERE company_id = $1", companyID).Scan(&cashViolations)
		_ = pool.QueryRow(ctx, "SELECT COUNT(*) FROM analytics.tds_no_pan_violations WHERE company_id = $1", companyID).Scan(&tdsViolations)
		_ = pool.QueryRow(ctx, "SELECT COUNT(*) FROM analytics.structured_payments WHERE company_id = $1", companyID).Scan(&structPay)
		_ = pool.QueryRow(ctx, "SELECT COUNT(*) FROM analytics.related_party_proxies WHERE company_id = $1", companyID).Scan(&relatedParty)
		_ = pool.QueryRow(ctx, "SELECT COUNT(*) FROM analytics.same_day_reversals WHERE company_id = $1", companyID).Scan(&sameDayRev)
		_ = pool.QueryRow(ctx, "SELECT COUNT(*) FROM analytics.benfords_law_check WHERE company_id = $1 AND (first_digit = 1 AND occurrence_percentage < 15.0 OR first_digit = 9 AND occurrence_percentage > 20.0)", companyID).Scan(&benford)

		totalAnomalies := gstMismatches + cashViolations + tdsViolations + structPay + relatedParty + sameDayRev + benford

		fmt.Println("\n--- 5. Reports & Compliance Analytics Views ---")
		fmt.Printf("  • Trial Balance Rows:  %d ledgers\n", tbRows)
		fmt.Printf("  • P&L Statement Rows:   %d ledgers\n", pnlRows)
		fmt.Printf("  • Balance Sheet Rows: %d ledgers\n", bsRows)
		fmt.Printf("  • Total Compliance Flags: %d anomalies detected\n", totalAnomalies)
		fmt.Printf("     - GST Tax Mismatches:      %d\n", gstMismatches)
		fmt.Printf("     - Cash Threshold (>₹10k):   %d\n", cashViolations)
		fmt.Printf("     - TDS No-PAN Rate Flags:   %d\n", tdsViolations)
		fmt.Printf("     - Structured Split Cash:    %d\n", structPay)
		fmt.Printf("     - Related Party Proxies:    %d\n", relatedParty)
		fmt.Printf("     - Same-Day Reversals:       %d\n", sameDayRev)
		fmt.Printf("     - Benford's Law Deviations: %d\n", benford)

		// 6. Sync Cursors & Recent Sync Runs
		fmt.Println("\n--- 6. Sync Cursors (Watermarks) ---")
		curRows, err := pool.Query(ctx, "SELECT record_type, last_alter_id, updated_at::text FROM tally.sync_cursors WHERE company_id = $1", companyID)
		if err == nil {
			w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
			fmt.Fprintln(w, "  Record Type\tLast Alter ID\tLast Updated")
			for curRows.Next() {
				var rType, upAt string
				var altID int64
				curRows.Scan(&rType, &altID, &upAt)
				fmt.Fprintf(w, "  %-12s\t%d\t%s\n", rType, altID, upAt)
			}
			curRows.Close()
			w.Flush()
		}

		fmt.Println("\n--- 7. Recent Sync Executions (tally.sync_runs) ---")
		runRows, err := pool.Query(ctx, `
			SELECT run_token, run_type, status, COALESCE(rows_upserted, 0), COALESCE(rows_skipped, 0), started_at::text
			FROM tally.sync_runs
			WHERE company_id = $1
			ORDER BY started_at DESC
			LIMIT 5
		`, companyID)
		if err == nil {
			w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
			fmt.Fprintln(w, "  Run Token\tType\tStatus\tUpserted\tSkipped\tStarted At")
			for runRows.Next() {
				var token, rType, status, startAt string
				var upserted, skipped int64
				runRows.Scan(&token, &rType, &status, &upserted, &skipped, &startAt)
				if len(token) > 8 {
					token = token[:8] + "..."
				}
				fmt.Fprintf(w, "  %s\t%s\t%s\t%d\t%d\t%s\n", token, rType, status, upserted, skipped, startAt)
			}
			runRows.Close()
			w.Flush()
		}
	}

	fmt.Println("\n================================================================================")
	fmt.Println("                       END OF STATISTICS REPORT")
	fmt.Println("================================================================================")
}
