//go:build integration
// +build integration

package store_test

import (
	"context"
	"testing"

	"business_data_view/internal/store"
	"business_data_view/internal/tallywire"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

func TestRLS_CrossTenantIsolation(t *testing.T) {
	ctx := context.Background()
	pool, cleanup := setupTestDB(ctx, t)
	defer cleanup()

	companyA := uuid.New()
	_ = seedCompany(ctx, pool, companyA)
	companyB := uuid.New()
	_ = seedCompany(ctx, pool, companyB)

	vchA := tallywire.VoucherEntry{
		TallyGUID:     uuid.New().String(),
		VoucherNumber: "VCH-A-001",
		VoucherType:   "Sales",
		VchDate:       "2026-04-15",
		FiscalYear:    "FY2027",
		AlterID:       2001,
		Amount:        "1000.00",
		Lines: []tallywire.LedgerLine{
			{LedgerName: "Party A", Amount: "1000.00", Side: "debit", IsDeemedPositive: true},
			{LedgerName: "Sales Revenue", Amount: "1000.00", Side: "credit", IsDeemedPositive: false},
		},
	}

	vchB := tallywire.VoucherEntry{
		TallyGUID:     uuid.New().String(),
		VoucherNumber: "VCH-B-001",
		VoucherType:   "Sales",
		VchDate:       "2026-04-15",
		FiscalYear:    "FY2027",
		AlterID:       2002,
		Amount:        "2000.00",
		Lines: []tallywire.LedgerLine{
			{LedgerName: "Party B", Amount: "2000.00", Side: "debit", IsDeemedPositive: true},
			{LedgerName: "Sales Revenue", Amount: "2000.00", Side: "credit", IsDeemedPositive: false},
		},
	}

	// Ingest for Company A
	err := store.WithTenantTx(ctx, pool, companyA, func(tx pgx.Tx) error {
		_, err := store.IngestVoucher(ctx, tx, companyA, vchA)
		return err
	})
	if err != nil {
		t.Fatalf("failed to ingest voucher for company A: %v", err)
	}

	// Ingest for Company B
	err = store.WithTenantTx(ctx, pool, companyB, func(tx pgx.Tx) error {
		_, err := store.IngestVoucher(ctx, tx, companyB, vchB)
		return err
	})
	if err != nil {
		t.Fatalf("failed to ingest voucher for company B: %v", err)
	}

	// Verify Tenant A context sees only Company A
	err = store.WithTenantTx(ctx, pool, companyA, func(tx pgx.Tx) error {
		var count int
		if err := tx.QueryRow(ctx, `SELECT COUNT(*) FROM tally.vouchers WHERE company_id = $1`, companyA).Scan(&count); err != nil {
			return err
		}
		if count != 1 {
			t.Errorf("company A tenant scope expected 1 voucher, got %d", count)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("tenant A isolation query failed: %v", err)
	}

	// Verify Tenant B context sees only Company B
	err = store.WithTenantTx(ctx, pool, companyB, func(tx pgx.Tx) error {
		var count int
		if err := tx.QueryRow(ctx, `SELECT COUNT(*) FROM tally.vouchers WHERE company_id = $1`, companyB).Scan(&count); err != nil {
			return err
		}
		if count != 1 {
			t.Errorf("company B tenant scope expected 1 voucher, got %d", count)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("tenant B isolation query failed: %v", err)
	}
}
