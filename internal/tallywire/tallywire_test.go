package tallywire_test

import (
	"encoding/json"
	"testing"

	"business_data_view/internal/tallywire"
)

func TestVoucherEntry_JSONSerialization(t *testing.T) {
	rateAmt := "500.00"
	vch := tallywire.VoucherEntry{
		TallyGUID:     "guid-vch-001",
		ExternalID:    "ext-001",
		DataSource:    "tally",
		VoucherNumber: "INV-2026-001",
		VoucherType:   "Sales",
		VchDate:       "2026-04-15",
		FiscalYear:    "FY2027",
		PartyLedger:   "Acme Corp",
		Amount:        "11800.00",
		Narration:     "Test Voucher Serialization",
		Lines: []tallywire.LedgerLine{
			{
				LedgerName:       "Acme Corp",
				Amount:           "11800.00",
				IsDeemedPositive: true,
				Side:             "debit",
				BillAllocations: []tallywire.BillAlloc{
					{BillName: "INV-2026-001", BillType: "New Ref", Amount: "11800.00"},
				},
				CostCenters: []tallywire.CostCenter{
					{Name: "Sales Region North", Amount: "11800.00"},
				},
			},
			{
				LedgerName:       "Sales Revenue",
				Amount:           "10000.00",
				IsDeemedPositive: false,
				Side:             "credit",
			},
		},
		InventoryLines: []tallywire.InventoryLine{
			{
				StockItemName:    "Widget A",
				BilledQty:        "20 Pcs",
				ActualQty:        "20 Pcs",
				RateAmount:       &rateAmt,
				RateUnit:         "Pcs",
				Amount:           "10000.00",
				IsDeemedPositive: false,
				BatchAllocations: []tallywire.BatchAlloc{
					{BatchName: "BATCH-101", ActualQty: "20 Pcs", BilledQty: "20 Pcs", Amount: "10000.00", GodownName: "Main Location"},
				},
			},
		},
	}

	data, err := json.Marshal(vch)
	if err != nil {
		t.Fatalf("failed to marshal VoucherEntry: %v", err)
	}

	var decoded tallywire.VoucherEntry
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("failed to unmarshal VoucherEntry: %v", err)
	}

	if decoded.TallyGUID != vch.TallyGUID || decoded.VoucherNumber != vch.VoucherNumber {
		t.Errorf("decoded VoucherEntry header mismatch: %+v", decoded)
	}

	if len(decoded.Lines) != 2 {
		t.Fatalf("expected 2 ledger lines, got %d", len(decoded.Lines))
	}
	if decoded.Lines[0].BillAllocations[0].BillName != "INV-2026-001" {
		t.Errorf("bill allocation mismatch: %+v", decoded.Lines[0].BillAllocations)
	}
	if len(decoded.InventoryLines) != 1 || decoded.InventoryLines[0].StockItemName != "Widget A" {
		t.Errorf("inventory line mismatch: %+v", decoded.InventoryLines)
	}
}

func TestMasterEntries_JSONSerialization(t *testing.T) {
	t.Run("LedgerEntry", func(t *testing.T) {
		l := tallywire.LedgerEntry{
			TallyGUID:      "ledger-guid-001",
			Name:           "Sundry Debtor A",
			ParentGroup:    "Sundry Debtors",
			OpeningBalance: "-5000.00",
			IsBillwise:     true,
			GSTIN:          "27AAAAA0000A1Z5",
			PAN:            "AAAAA0000A",
		}
		data, err := json.Marshal(l)
		if err != nil {
			t.Fatalf("failed to marshal LedgerEntry: %v", err)
		}
		var decoded tallywire.LedgerEntry
		if err := json.Unmarshal(data, &decoded); err != nil || decoded.Name != l.Name {
			t.Errorf("LedgerEntry unmarshal mismatch: %+v", decoded)
		}
	})

	t.Run("StockItemEntry", func(t *testing.T) {
		s := tallywire.StockItemEntry{
			TallyGUID:      "stock-guid-001",
			Name:           "Finished Item X",
			ParentGroup:    "Finished Goods",
			BaseUnits:      "Box",
			OpeningBalance: "50 Box",
			OpeningValue:   "-25000.00",
		}
		data, err := json.Marshal(s)
		if err != nil {
			t.Fatalf("failed to marshal StockItemEntry: %v", err)
		}
		var decoded tallywire.StockItemEntry
		if err := json.Unmarshal(data, &decoded); err != nil || decoded.BaseUnits != "Box" {
			t.Errorf("StockItemEntry unmarshal mismatch: %+v", decoded)
		}
	})

	t.Run("GroupEntry and GodownEntry", func(t *testing.T) {
		g := tallywire.GroupEntry{
			TallyGUID:    "grp-guid-001",
			Name:         "Custom Assets",
			Parent:       "Assets",
			PrimaryGroup: "Assets",
			IsRevenue:    false,
		}
		data, err := json.Marshal(g)
		if err != nil {
			t.Fatalf("failed to marshal GroupEntry: %v", err)
		}
		var decodedGroup tallywire.GroupEntry
		if err := json.Unmarshal(data, &decodedGroup); err != nil || decodedGroup.Name != g.Name {
			t.Errorf("GroupEntry unmarshal mismatch: %+v", decodedGroup)
		}

		gd := tallywire.GodownEntry{
			TallyGUID: "godown-guid-001",
			Name:      "North Warehouse",
			Parent:    "Main Location",
		}
		gdData, err := json.Marshal(gd)
		if err != nil {
			t.Fatalf("failed to marshal GodownEntry: %v", err)
		}
		var decodedGodown tallywire.GodownEntry
		if err := json.Unmarshal(gdData, &decodedGodown); err != nil || decodedGodown.Name != gd.Name {
			t.Errorf("GodownEntry unmarshal mismatch: %+v", decodedGodown)
		}
	})
}

func TestCompanyEntry_JSONSerialization(t *testing.T) {
	comp := tallywire.CompanyEntry{
		TallyGUID:     "comp-guid-001",
		DisplayName:   "Enterprise Pvt Ltd",
		CompanyNumber: "10001",
		GSTIN:         "27AAAAA0000A1Z5",
		PAN:           "AAAAA0000A",
		CurrentlyOpen: true,
	}

	data, err := json.Marshal(comp)
	if err != nil {
		t.Fatalf("failed to marshal CompanyEntry: %v", err)
	}

	var decoded tallywire.CompanyEntry
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("failed to unmarshal CompanyEntry: %v", err)
	}

	if !decoded.CurrentlyOpen || decoded.DisplayName != comp.DisplayName {
		t.Errorf("decoded CompanyEntry mismatch: %+v", decoded)
	}
}
