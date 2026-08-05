//go:build integration
// +build integration

package store_test

import (
	"context"
	"strings"
	"testing"

	"business_data_view/internal/store"
	"business_data_view/internal/tallywire"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

func TestAnalytics_CashThresholdViolations(t *testing.T) {
	ctx := context.Background()
	pool, cleanup := setupTestDB(ctx, t)
	defer cleanup()

	companyID := uuid.New()
	_ = seedCompany(ctx, pool, companyID)

	_ = store.WithTenantTx(ctx, pool, companyID, func(tx pgx.Tx) error {
		return store.IngestLedger(ctx, tx, companyID, tallywire.LedgerEntry{
			TallyGUID: uuid.New().String(), Name: "Cash", ParentGroup: "Cash-in-hand", AlterID: 1,
		})
	})

	vch := tallywire.VoucherEntry{
		TallyGUID:     uuid.New().String(),
		VoucherNumber: "CS-PAY-001",
		VoucherType:   "Payment",
		VchDate:       "2026-04-15",
		FiscalYear:    "FY2027",
		AlterID:       3001,
		Amount:        "15000.00",
		PartyLedger:   "Vendor ABC",
		Lines: []tallywire.LedgerLine{
			{LedgerName: "Vendor ABC", Amount: "15000.00", Side: "debit", IsDeemedPositive: true},
			{LedgerName: "Cash", Amount: "15000.00", Side: "credit", IsDeemedPositive: false},
		},
	}

	err := store.WithTenantTx(ctx, pool, companyID, func(tx pgx.Tx) error {
		_, err := store.IngestVoucher(ctx, tx, companyID, vch)
		return err
	})
	if err != nil {
		t.Fatalf("failed to ingest payment voucher: %v", err)
	}

	err = store.WithTenantTx(ctx, pool, companyID, func(tx pgx.Tx) error {
		var partyName, totalAmt string
		err := tx.QueryRow(ctx, `
			SELECT party_name, total_cash_paid_today::text 
			FROM analytics.cash_threshold_violations 
			WHERE company_id = $1
		`, companyID).Scan(&partyName, &totalAmt)
		if err != nil {
			t.Fatalf("failed to query cash threshold violations view: %v", err)
		}
		if partyName != "Vendor ABC" || !strings.HasPrefix(totalAmt, "15000.00") {
			t.Errorf("unexpected violation record: party=%s, amt=%s", partyName, totalAmt)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("cash threshold verification query failed: %v", err)
	}
}
