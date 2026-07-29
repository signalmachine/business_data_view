package store_test

import (
	"context"
	"testing"

	"business_data_view/internal/store"
	"business_data_view/internal/tallywire"
	"github.com/google/uuid"
)

func TestIngestVoucher_MissingIdentifier(t *testing.T) {
	ctx := context.Background()
	companyID := uuid.New()

	v := tallywire.VoucherEntry{
		TallyGUID:  "",
		ExternalID: "",
	}

	_, err := store.IngestVoucher(ctx, nil, companyID, v)
	if err == nil {
		t.Fatalf("expected error for missing voucher identifier, got nil")
	}
}

func TestReconcileTombstones_FiscalYearIgnoredForNonVouchers(t *testing.T) {
	ctx := context.Background()
	companyID := uuid.New()

	// Should not error out when fiscalYear is provided for master types (e.g. ledger)
	_, err := store.ReconcileTombstones(ctx, nil, companyID, "ledger", "FY2027", nil, 1)
	if err != nil {
		t.Fatalf("expected nil error when fiscalYear is provided for non-voucher type, got: %v", err)
	}
}
