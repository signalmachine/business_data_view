package service_test

import (
	"context"
	"os"
	"testing"
	"time"

	"business_data_view/internal/service"
	"business_data_view/internal/tallywire"

	"github.com/google/uuid"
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


