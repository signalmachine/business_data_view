//go:build integration
// +build integration

package service_test

import (
	"context"
	"os"
	"strings"
	"testing"

	"business_data_view/internal/service"
	"business_data_view/internal/store"
	"business_data_view/internal/tallywire"
	"business_data_view/migrations"

	"github.com/golang-migrate/migrate/v4"
	_ "github.com/golang-migrate/migrate/v4/database/pgx/v5"
	"github.com/golang-migrate/migrate/v4/source/iofs"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestReconcileMonth_Integration(t *testing.T) {
	connStr := os.Getenv("TEST_DATABASE_URL")
	if connStr == "" {
		t.Skip("Skipping ReconcileMonth integration test: TEST_DATABASE_URL environment variable is not set.")
	}

	mDSN := connStr
	if strings.HasPrefix(mDSN, "postgres://") {
		mDSN = "pgx5://" + strings.TrimPrefix(mDSN, "postgres://")
	} else if strings.HasPrefix(mDSN, "postgresql://") {
		mDSN = "pgx5://" + strings.TrimPrefix(mDSN, "postgresql://")
	}

	if d, err := iofs.New(migrations.FS, "."); err == nil {
		if m, err := migrate.NewWithSourceInstance("iofs", d, mDSN); err == nil {
			_ = m.Up()
			m.Close()
		}
	}

	ctx := context.Background()
	pool, err := pgxpool.New(ctx, connStr)
	if err != nil {
		t.Fatalf("failed to connect to test database: %v", err)
	}
	defer pool.Close()

	if err := pool.Ping(ctx); err != nil {
		t.Fatalf("test database ping failed: %v", err)
	}

	userID := uuid.New()
	companyID := uuid.New()
	_, err = pool.Exec(ctx, `INSERT INTO tally.users (id, email, password_hash, full_name, is_admin) VALUES ($1, $2, 'hash', 'Test', false) ON CONFLICT (id) DO NOTHING`, userID, userID.String()+"@example.com")
	if err != nil {
		t.Fatalf("failed to seed test user: %v", err)
	}
	_, err = pool.Exec(ctx, `INSERT INTO tally.companies (company_id, owner_user_id, tally_guid, display_name, is_active) VALUES ($1, $2, $3, 'Test', true) ON CONFLICT (company_id) DO NOTHING`, companyID, userID, companyID.String())
	if err != nil {
		t.Fatalf("failed to seed test company: %v", err)
	}
	vchGUID := uuid.New().String()

	v := tallywire.VoucherEntry{
		TallyGUID:     vchGUID,
		VoucherNumber: "REC-001",
		VoucherType:   "Sales",
		VchDate:       "2026-04-15",
		FiscalYear:    "FY2027",
		AlterID:       8001,
		Amount:        "10000.00",
		Lines: []tallywire.LedgerLine{
			{LedgerName: "Debtor R", Amount: "10000.00", Side: "debit", IsDeemedPositive: true},
			{LedgerName: "Sales R", Amount: "10000.00", Side: "credit", IsDeemedPositive: false},
		},
	}

	err = store.WithTenantTx(ctx, pool, companyID, func(tx pgx.Tx) error {
		_, err := store.IngestVoucher(ctx, tx, companyID, v)
		return err
	})
	if err != nil {
		t.Fatalf("failed to ingest voucher for reconcile test: %v", err)
	}

	// 1. Test Matching Totals
	matchingClient := &mockTallyClient{
		monthlyTotals: &tallywire.MonthlyTotals{
			DebitTotal:  "10000.00",
			CreditTotal: "10000.00",
		},
	}
	svcMatching := service.NewReconcileService(pool, matchingClient)
	resMatching, err := svcMatching.ReconcileMonth(ctx, companyID, "2026-04")
	if err != nil {
		t.Fatalf("ReconcileMonth matching failed: %v", err)
	}
	if resMatching.HasMismatch {
		t.Errorf("expected no mismatch for identical totals, got HasMismatch=true")
	}
	if resMatching.LocalDebit != "10000.00" || resMatching.LocalCredit != "10000.00" {
		t.Errorf("unexpected local totals: debit=%s, credit=%s", resMatching.LocalDebit, resMatching.LocalCredit)
	}

	// 2. Test Mismatch Detection
	mismatchClient := &mockTallyClient{
		monthlyTotals: &tallywire.MonthlyTotals{
			DebitTotal:  "12000.00",
			CreditTotal: "10000.00",
		},
	}
	svcMismatch := service.NewReconcileService(pool, mismatchClient)
	resMismatch, err := svcMismatch.ReconcileMonth(ctx, companyID, "2026-04")
	if err != nil {
		t.Fatalf("ReconcileMonth mismatch test failed: %v", err)
	}
	if !resMismatch.HasMismatch {
		t.Errorf("expected mismatch when Tally debit differs, got HasMismatch=false")
	}
}
