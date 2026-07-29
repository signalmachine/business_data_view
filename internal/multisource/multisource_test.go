package multisource_test

import (
	"testing"

	"business_data_view/internal/multisource"
	"business_data_view/internal/store"
	"github.com/google/uuid"
)

func TestResolveMultiSourceUUID(t *testing.T) {
	tests := []struct {
		name       string
		source     string
		externalID string
	}{
		{"Stripe Charge ID", "stripe", "ch_3Mv123"},
		{"Shopify Order ID", "shopify", "order_1001"},
		{"Bank Feed Tx ID", "bank_feed", "tx_789"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			u1 := store.ResolveUUID(tt.source, tt.externalID)
			if u1 == uuid.Nil {
				t.Fatalf("expected non-nil UUID for source %s, externalID %s", tt.source, tt.externalID)
			}

			// Deterministic check
			u2 := store.ResolveUUID(tt.source, tt.externalID)
			if u1 != u2 {
				t.Errorf("expected deterministic match, got %s vs %s", u1, u2)
			}

			// Namespace isolation check across sources with same externalID
			uOther := store.ResolveUUID("other_source", tt.externalID)
			if u1 == uOther {
				t.Errorf("expected different UUID across different sources, got identical %s", u1)
			}
		})
	}
}

func TestBuildStripeChargeVoucher(t *testing.T) {
	tests := []struct {
		name         string
		chargeID     string
		chargeDate   string
		grossAmtStr  string
		customerName string
		wantErr      bool
		wantType     string
		wantLines    int
	}{
		{
			name:         "Valid Stripe Charge",
			chargeID:     "ch_3Mv123",
			chargeDate:   "2026-04-15",
			grossAmtStr:  "100.00",
			customerName: "Acme Corp",
			wantErr:      false,
			wantType:     "Sales",
			wantLines:    2,
		},
		{
			name:         "Invalid Amount String",
			chargeID:     "ch_invalid",
			chargeDate:   "2026-04-15",
			grossAmtStr:  "invalid_amount",
			customerName: "Acme Corp",
			wantErr:      true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			v, err := multisource.BuildStripeChargeVoucher(tt.chargeID, tt.chargeDate, tt.grossAmtStr, tt.customerName)
			if (err != nil) != tt.wantErr {
				t.Fatalf("BuildStripeChargeVoucher() error = %v, wantErr %v", err, tt.wantErr)
			}

			if !tt.wantErr {
				if v.VoucherType != tt.wantType {
					t.Errorf("expected voucher type %s, got %s", tt.wantType, v.VoucherType)
				}
				if len(v.Lines) != tt.wantLines {
					t.Errorf("expected %d lines, got %d", tt.wantLines, len(v.Lines))
				}
				if err := store.ValidateDoubleEntry(v.Lines); err != nil {
					t.Errorf("ValidateDoubleEntry failed: %v", err)
				}
			}
		})
	}
}

func TestBuildShopifyOrderVoucher(t *testing.T) {
	tests := []struct {
		name           string
		orderID        string
		orderDate      string
		grossAmtStr    string
		shippingAmtStr string
		taxAmtStr      string
		wantErr        bool
		wantTotalAmt   string
		wantLines      int
	}{
		{
			name:           "Standard Shopify Order",
			orderID:        "order_1001",
			orderDate:      "2026-04-15",
			grossAmtStr:    "500.00",
			shippingAmtStr: "25.00",
			taxAmtStr:      "42.00",
			wantErr:        false,
			wantTotalAmt:   "567.00",
			wantLines:      4,
		},
		{
			name:           "Shopify Order Zero Shipping and Zero Tax",
			orderID:        "order_1002",
			orderDate:      "2026-04-15",
			grossAmtStr:    "200.00",
			shippingAmtStr: "0.00",
			taxAmtStr:      "0.00",
			wantErr:        false,
			wantTotalAmt:   "200.00",
			wantLines:      2,
		},
		{
			name:           "Invalid Gross Amount",
			orderID:        "order_err",
			orderDate:      "2026-04-15",
			grossAmtStr:    "abc",
			shippingAmtStr: "0.00",
			taxAmtStr:      "0.00",
			wantErr:        true,
		},
		{
			name:           "Invalid Shipping Amount",
			orderID:        "order_err2",
			orderDate:      "2026-04-15",
			grossAmtStr:    "100.00",
			shippingAmtStr: "invalid_shipping",
			taxAmtStr:      "0.00",
			wantErr:        true,
		},
		{
			name:           "Invalid Tax Amount",
			orderID:        "order_err3",
			orderDate:      "2026-04-15",
			grossAmtStr:    "100.00",
			shippingAmtStr: "0.00",
			taxAmtStr:      "invalid_tax",
			wantErr:        true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			v, err := multisource.BuildShopifyOrderVoucher(tt.orderID, tt.orderDate, tt.grossAmtStr, tt.shippingAmtStr, tt.taxAmtStr)
			if (err != nil) != tt.wantErr {
				t.Fatalf("BuildShopifyOrderVoucher() error = %v, wantErr %v", err, tt.wantErr)
			}

			if !tt.wantErr {
				if v.Amount != tt.wantTotalAmt {
					t.Errorf("expected total amount %s, got %s", tt.wantTotalAmt, v.Amount)
				}
				if len(v.Lines) != tt.wantLines {
					t.Errorf("expected %d lines, got %d", tt.wantLines, len(v.Lines))
				}
				if err := store.ValidateDoubleEntry(v.Lines); err != nil {
					t.Errorf("ValidateDoubleEntry failed: %v", err)
				}
			}
		})
	}
}

func TestBuildBankFeedVoucher(t *testing.T) {
	tests := []struct {
		name        string
		txID        string
		txDate      string
		amtStr      string
		side        string
		bankLedger  string
		partyLedger string
		wantErr     bool
		wantType    string
	}{
		{
			name:        "Inflow Receipt Voucher",
			txID:        "tx_789",
			txDate:      "2026-04-15",
			amtStr:      "1500.00",
			side:        "inflow",
			bankLedger:  "HDFC Checking",
			partyLedger: "Customer Payment",
			wantErr:     false,
			wantType:    "Receipt",
		},
		{
			name:        "Outflow Payment Voucher",
			txID:        "tx_790",
			txDate:      "2026-04-15",
			amtStr:      "500.00",
			side:        "outflow",
			bankLedger:  "HDFC Checking",
			partyLedger: "Vendor Payment",
			wantErr:     false,
			wantType:    "Payment",
		},
		{
			name:        "Empty Party Ledger Defaulting",
			txID:        "tx_791",
			txDate:      "2026-04-15",
			amtStr:      "250.00",
			side:        "inflow",
			bankLedger:  "HDFC Checking",
			partyLedger: "",
			wantErr:     false,
			wantType:    "Receipt",
		},
		{
			name:        "Invalid Amount String",
			txID:        "tx_err",
			txDate:      "2026-04-15",
			amtStr:      "invalid",
			side:        "inflow",
			bankLedger:  "HDFC Checking",
			partyLedger: "Test Party",
			wantErr:     true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			v, err := multisource.BuildBankFeedVoucher(tt.txID, tt.txDate, tt.amtStr, tt.side, tt.bankLedger, tt.partyLedger)
			if (err != nil) != tt.wantErr {
				t.Fatalf("BuildBankFeedVoucher() error = %v, wantErr %v", err, tt.wantErr)
			}

			if !tt.wantErr {
				if v.VoucherType != tt.wantType {
					t.Errorf("expected voucher type %s, got %s", tt.wantType, v.VoucherType)
				}
				if err := store.ValidateDoubleEntry(v.Lines); err != nil {
					t.Errorf("ValidateDoubleEntry failed: %v", err)
				}
			}
		})
	}
}
