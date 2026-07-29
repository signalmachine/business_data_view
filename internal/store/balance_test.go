package store_test

import (
	"testing"

	"business_data_view/internal/store"
	"business_data_view/internal/tallywire"
)

func TestValidateDoubleEntry(t *testing.T) {
	tests := []struct {
		name    string
		entries []tallywire.LedgerLine
		wantErr bool
	}{
		{
			name: "Balanced Voucher (Single Debit & Single Credit)",
			entries: []tallywire.LedgerLine{
				{Amount: "1000.50", Side: "debit"},
				{Amount: "1000.50", Side: "credit"},
			},
			wantErr: false,
		},
		{
			name: "Balanced Split Voucher (Multiple Lines)",
			entries: []tallywire.LedgerLine{
				{Amount: "1180.00", Side: "debit"},
				{Amount: "1000.00", Side: "credit"},
				{Amount: "180.00", Side: "credit"},
			},
			wantErr: false,
		},
		{
			name: "Imbalanced Voucher (1 Paisa Off)",
			entries: []tallywire.LedgerLine{
				{Amount: "1000.50", Side: "debit"},
				{Amount: "1000.49", Side: "credit"},
			},
			wantErr: true,
		},
		{
			name: "High Precision Decimal Balance (6 decimal places)",
			entries: []tallywire.LedgerLine{
				{Amount: "100.123456", Side: "debit"},
				{Amount: "100.123456", Side: "credit"},
			},
			wantErr: false,
		},
		{
			name:    "Empty Voucher (0 Lines)",
			entries: []tallywire.LedgerLine{},
			wantErr: true,
		},
		{
			name: "Single Line Voucher (1 Line)",
			entries: []tallywire.LedgerLine{
				{Amount: "1000.00", Side: "debit"},
			},
			wantErr: true,
		},
		{
			name: "Invalid Debit Decimal String",
			entries: []tallywire.LedgerLine{
				{Amount: "invalid_debit", Side: "debit"},
				{Amount: "1000.00", Side: "credit"},
			},
			wantErr: true,
		},
		{
			name: "Invalid Credit Decimal String",
			entries: []tallywire.LedgerLine{
				{Amount: "1000.00", Side: "debit"},
				{Amount: "invalid_credit", Side: "credit"},
			},
			wantErr: true,
		},
		{
			name: "Zero Amount Balanced Voucher",
			entries: []tallywire.LedgerLine{
				{Amount: "0.00", Side: "debit"},
				{Amount: "0.00", Side: "credit"},
			},
			wantErr: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := store.ValidateDoubleEntry(tt.entries)
			if (err != nil) != tt.wantErr {
				t.Errorf("ValidateDoubleEntry() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}
