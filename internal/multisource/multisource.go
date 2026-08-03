package multisource

import (
	"fmt"
	"time"

	"business_data_view/internal/store"
	"business_data_view/internal/tallywire"
	"business_data_view/internal/tallyxml"
	"github.com/cockroachdb/apd/v3"
)

// BuildStripeChargeVoucher builds a balanced Sales voucher for a Stripe charge event.
// Contract: grossAmtStr MUST be a formatted decimal string (e.g. "10.50" or "100.00").
// Callers converting integer cents (e.g. 1050) MUST convert to string decimal via fmt.Sprintf("%d.%02d", cents/100, cents%100) before invoking this builder.
func BuildStripeChargeVoucher(chargeID, dateISO, grossAmtStr, customerName string) (tallywire.VoucherEntry, error) {
	grossAmt, cond, err := apd.NewFromString(grossAmtStr)
	if err != nil || cond.Any() {
		return tallywire.VoucherEntry{}, fmt.Errorf("invalid gross amount: %w", err)
	}

	fy, err := tallyxml.DeriveIndiaFiscalYear(dateISO)
	if err != nil {
		return tallywire.VoucherEntry{}, err
	}

	partyName := "Stripe Customer"
	if customerName != "" {
		partyName = "Stripe Customer - " + customerName
	}

	partyGUID := store.ResolveUUID("stripe", partyName).String()
	clearingGUID := store.ResolveUUID("stripe", "Stripe Clearing Account").String()
	salesGUID := store.ResolveUUID("stripe", "Sales - Stripe Online Revenue").String()

	v := tallywire.VoucherEntry{
		ExternalID:      chargeID,
		DataSource:      "stripe",
		VoucherNumber:   chargeID,
		VoucherType:     "Sales",
		VchDate:         dateISO,
		FiscalYear:      fy,
		PartyLedger:     partyName,
		PartyLedgerGUID: partyGUID,
		Amount:          grossAmt.String(),
		Narration:       fmt.Sprintf("Stripe charge %s for %s", chargeID, partyName),
		Metadata: map[string]any{
			"external_id":  chargeID,
			"source_event": "charge.succeeded",
			"gateway":      "stripe",
		},
		Lines: []tallywire.LedgerLine{
			{
				LedgerGUID:       clearingGUID,
				LedgerName:       "Stripe Clearing Account",
				Amount:           grossAmt.String(),
				Side:             "debit",
				IsDeemedPositive: true,
			},
			{
				LedgerGUID:       salesGUID,
				LedgerName:       "Sales - Stripe Online Revenue",
				Amount:           grossAmt.String(),
				Side:             "credit",
				IsDeemedPositive: false,
			},
		},
	}
	return v, nil
}

// BuildShopifyOrderVoucher builds a balanced Sales voucher for a Shopify order.
func BuildShopifyOrderVoucher(orderID, dateISO, productSubtotalStr, shippingStr, taxStr string) (tallywire.VoucherEntry, error) {
	pSub, condP, err := apd.NewFromString(productSubtotalStr)
	if err != nil || condP.Any() {
		return tallywire.VoucherEntry{}, fmt.Errorf("invalid product subtotal: %w", err)
	}
	if shippingStr == "" {
		shippingStr = "0"
	}
	ship, condS, err := apd.NewFromString(shippingStr)
	if err != nil || condS.Any() {
		return tallywire.VoucherEntry{}, fmt.Errorf("invalid shipping amount: %w", err)
	}
	if taxStr == "" {
		taxStr = "0"
	}
	tax, condT, err := apd.NewFromString(taxStr)
	if err != nil || condT.Any() {
		return tallywire.VoucherEntry{}, fmt.Errorf("invalid tax amount: %w", err)
	}

	ctx := apd.BaseContext.WithPrecision(34)
	total := apd.New(0, 0)
	ctx.Add(total, pSub, ship)
	ctx.Add(total, total, tax)

	fy, err := tallyxml.DeriveIndiaFiscalYear(dateISO)
	if err != nil {
		return tallywire.VoucherEntry{}, err
	}

	clearingGUID := store.ResolveUUID("shopify", "Shopify Payments Clearing").String()
	salesGUID := store.ResolveUUID("shopify", "Product Sales Revenue").String()

	lines := []tallywire.LedgerLine{
		{
			LedgerGUID:       clearingGUID,
			LedgerName:       "Shopify Payments Clearing",
			Amount:           total.String(),
			Side:             "debit",
			IsDeemedPositive: true,
		},
		{
			LedgerGUID:       salesGUID,
			LedgerName:       "Product Sales Revenue",
			Amount:           pSub.String(),
			Side:             "credit",
			IsDeemedPositive: false,
		},
	}

	zero := apd.New(0, 0)
	if ship.Cmp(zero) > 0 {
		shipGUID := store.ResolveUUID("shopify", "Shipping Income").String()
		lines = append(lines, tallywire.LedgerLine{
			LedgerGUID:       shipGUID,
			LedgerName:       "Shipping Income",
			Amount:           ship.String(),
			Side:             "credit",
			IsDeemedPositive: false,
		})
	}

	if tax.Cmp(zero) > 0 {
		taxGUID := store.ResolveUUID("shopify", "Sales Tax Payable").String()
		lines = append(lines, tallywire.LedgerLine{
			LedgerGUID:       taxGUID,
			LedgerName:       "Sales Tax Payable",
			Amount:           tax.String(),
			Side:             "credit",
			IsDeemedPositive: false,
		})
	}

	v := tallywire.VoucherEntry{
		ExternalID:    orderID,
		DataSource:    "shopify",
		VoucherNumber: orderID,
		VoucherType:   "Sales",
		VchDate:       dateISO,
		FiscalYear:    fy,
		Amount:        total.String(),
		Narration:     fmt.Sprintf("Shopify Order %s", orderID),
		Metadata: map[string]any{
			"external_id":  orderID,
			"source_event": "orders/create",
			"gateway":      "shopify",
		},
		Lines: lines,
	}
	return v, nil
}

// BuildBankFeedVoucher builds a balanced Receipt/Payment voucher for bank transactions.
func BuildBankFeedVoucher(txID, dateISO, amountStr, side, bankLedgerName, partyLedgerName string) (tallywire.VoucherEntry, error) {
	amt, cond, err := apd.NewFromString(amountStr)
	if err != nil || cond.Any() {
		return tallywire.VoucherEntry{}, fmt.Errorf("invalid bank amount: %w", err)
	}

	fy, err := tallyxml.DeriveIndiaFiscalYear(dateISO)
	if err != nil {
		return tallywire.VoucherEntry{}, err
	}

	vType := "Receipt"
	if side == "outflow" || side == "debit" {
		vType = "Payment"
	}

	bankGUID := store.ResolveUUID("bank_feed", bankLedgerName).String()
	if partyLedgerName == "" {
		partyLedgerName = "Suspense Account"
	}
	// Use canonical 'tally' domain namespace for platform fallback ledgers
	var partyGUID string
	if partyLedgerName == "Suspense Account" || partyLedgerName == "Party Account" {
		partyGUID = store.ResolveUUID("tally", partyLedgerName).String()
	} else {
		partyGUID = store.ResolveUUID("bank_feed", partyLedgerName).String()
	}

	var lines []tallywire.LedgerLine
	if vType == "Receipt" {
		lines = []tallywire.LedgerLine{
			{LedgerGUID: bankGUID, LedgerName: bankLedgerName, Amount: amt.String(), Side: "debit", IsDeemedPositive: true},
			{LedgerGUID: partyGUID, LedgerName: partyLedgerName, Amount: amt.String(), Side: "credit", IsDeemedPositive: false},
		}
	} else {
		lines = []tallywire.LedgerLine{
			{LedgerGUID: partyGUID, LedgerName: partyLedgerName, Amount: amt.String(), Side: "debit", IsDeemedPositive: true},
			{LedgerGUID: bankGUID, LedgerName: bankLedgerName, Amount: amt.String(), Side: "credit", IsDeemedPositive: false},
		}
	}

	v := tallywire.VoucherEntry{
		ExternalID:      txID,
		DataSource:      "bank_feed",
		VoucherNumber:   txID,
		VoucherType:     vType,
		VchDate:         dateISO,
		FiscalYear:      fy,
		PartyLedger:     partyLedgerName,
		PartyLedgerGUID: partyGUID,
		Amount:          amt.String(),
		Narration:       fmt.Sprintf("Bank feed transaction %s (%s)", txID, vType),
		Metadata: map[string]any{
			"external_id": txID,
			"gateway":     "bank_feed",
			"timestamp":   time.Now().Format(time.RFC3339),
		},
		Lines: lines,
	}
	return v, nil
}

// ConvertCentsToDecimalString converts integer minor units (cents/paisa) into exact decimal format (e.g. 1050 cents -> "10.50").
func ConvertCentsToDecimalString(cents int64) string {
	d := apd.New(cents, -2)
	return d.Text('f')
}
