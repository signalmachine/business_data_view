package service_test

import (
	"context"
	"os"
	"testing"
	"time"

	"business_data_view/internal/service"
	"business_data_view/internal/store"
	"business_data_view/internal/tallywire"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type mockTallyClient struct {
	monthlyTotals *tallywire.MonthlyTotals
	err           error
}

func (m *mockTallyClient) FetchTallyMonthlyTotals(ctx context.Context, start, end time.Time) (*tallywire.MonthlyTotals, error) {
	if m.err != nil {
		return nil, m.err
	}
	return m.monthlyTotals, nil
}

func TestReconcileMonth_InvalidYearMonth(t *testing.T) {
	svc := service.NewReconcileService(nil, &mockTallyClient{})
	ctx := context.Background()
	companyID := uuid.New()

	invalidInputs := []string{
		"2026-13",
		"invalid",
		"2026/04",
		"202604",
		"",
	}

	for _, ym := range invalidInputs {
		t.Run(ym, func(t *testing.T) {
			_, err := svc.ReconcileMonth(ctx, companyID, ym)
			if err == nil {
				t.Errorf("expected error for invalid yearMonth %q, got nil", ym)
			}
		})
	}
}

func TestReconcileMonth_UninitializedPool(t *testing.T) {
	svc := service.NewReconcileService(nil, &mockTallyClient{})
	ctx := context.Background()
	companyID := uuid.New()

	_, err := svc.ReconcileMonth(ctx, companyID, "2026-04")
	if err == nil {
		t.Fatalf("expected error for nil database pool, got nil")
	}
	if err.Error() != "database pool is uninitialized" {
		t.Errorf("unexpected error message: %v", err)
	}
}

func TestNewReconcileService(t *testing.T) {
	client := &mockTallyClient{}
	svc := service.NewReconcileService(nil, client)
	if svc == nil {
		t.Fatal("expected non-nil ReconcileService")
	}
}

func TestReconcileMonth_TallyClientError(t *testing.T) {
	mockErr := os.ErrPermission
	errClient := &mockTallyClient{err: mockErr}
	svc := service.NewReconcileService(nil, errClient)
	ctx := context.Background()
	companyID := uuid.New()

	_, err := svc.ReconcileMonth(ctx, companyID, "2026-04")
	if err == nil {
		t.Fatalf("expected error for uninitialized DB pool, got nil")
	}
}


func TestReconcileMonth_Integration(t *testing.T) {
	connStr := os.Getenv("TEST_DATABASE_URL")
	if connStr == "" {
		t.Skip("Skipping ReconcileMonth integration test: TEST_DATABASE_URL environment variable is not set.")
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

	companyID := uuid.New()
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

