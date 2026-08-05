package tallyxml_test

import (
	"errors"
	"io"
	"strings"
	"testing"

	"business_data_view/internal/tallywire"
	"business_data_view/internal/tallyxml"
)

func TestStreamParseVouchers(t *testing.T) {
	xmlData := `
	<ENVELOPE>
		<BODY>
			<DATA>
				<COLLECTION>
					<VOUCHER>
						<GUID>vch-guid-12345</GUID>
						<VOUCHERNUMBER>INV-2026-001</VOUCHERNUMBER>
						<VOUCHERTYPENAME>Sales</VOUCHERTYPENAME>
						<DATE>20260415</DATE>
						<ALTERID>10052</ALTERID>
						<PARTYLEDGERNAME>Acme Corp</PARTYLEDGERNAME>
						<NARRATION>Test sales voucher</NARRATION>
						<ALLLEDGERENTRIES.LIST>
							<LEDGERNAME>Acme Corp</LEDGERNAME>
							<ISDEEMEDPOSITIVE>Yes</ISDEEMEDPOSITIVE>
							<AMOUNT>-11800.00</AMOUNT>
							<BILLALLOCATIONS.LIST>
								<NAME>INV-2026-001</NAME>
								<BILLTYPE>New Ref</BILLTYPE>
								<AMOUNT>-11800.00</AMOUNT>
							</BILLALLOCATIONS.LIST>
						</ALLLEDGERENTRIES.LIST>
						<ALLLEDGERENTRIES.LIST>
							<LEDGERNAME>Sales Revenue</LEDGERNAME>
							<ISDEEMEDPOSITIVE>No</ISDEEMEDPOSITIVE>
							<AMOUNT>10000.00</AMOUNT>
						</ALLLEDGERENTRIES.LIST>
					</VOUCHER>
				</COLLECTION>
			</DATA>
		</BODY>
	</ENVELOPE>`

	var parsed []tallywire.VoucherEntry
	err := tallyxml.StreamParseVouchers(strings.NewReader(xmlData), func(v tallywire.VoucherEntry) error {
		parsed = append(parsed, v)
		return nil
	})

	if err != nil {
		t.Fatalf("StreamParseVouchers failed: %v", err)
	}

	if len(parsed) != 1 {
		t.Fatalf("expected 1 parsed voucher, got %d", len(parsed))
	}

	v := parsed[0]
	if v.TallyGUID != "vch-guid-12345" {
		t.Errorf("expected GUID 'vch-guid-12345', got %s", v.TallyGUID)
	}
	if v.VchDate != "2026-04-15" {
		t.Errorf("expected date '2026-04-15', got %s", v.VchDate)
	}
	if v.FiscalYear != "FY2027" {
		t.Errorf("expected fiscal year 'FY2027', got %s", v.FiscalYear)
	}
	if v.AlterID != 10052 {
		t.Errorf("expected AlterID 10052, got %d", v.AlterID)
	}
	if v.Amount != "11800.00" {
		t.Errorf("expected voucher amount '11800.00', got %s", v.Amount)
	}
	if len(v.Lines) != 2 {
		t.Fatalf("expected 2 ledger lines, got %d", len(v.Lines))
	}
	if v.Lines[0].LedgerName != "Acme Corp" || v.Lines[0].Side != "debit" || v.Lines[0].Amount != "11800.00" {
		t.Errorf("unexpected first line: %+v", v.Lines[0])
	}
	if len(v.Lines[0].BillAllocations) != 1 || v.Lines[0].BillAllocations[0].BillName != "INV-2026-001" {
		t.Errorf("unexpected bill allocations: %+v", v.Lines[0].BillAllocations)
	}
}

func TestStreamParseVouchers_SplitDebitAmountAccumulation(t *testing.T) {
	xmlData := `
	<ENVELOPE>
		<BODY>
			<DATA>
				<COLLECTION>
					<VOUCHER>
						<GUID>vch-split-001</GUID>
						<VOUCHERNUMBER>RC-001</VOUCHERNUMBER>
						<VOUCHERTYPENAME>Receipt</VOUCHERTYPENAME>
						<DATE>20260416</DATE>
						<ALTERID>10053</ALTERID>
						<ALLLEDGERENTRIES.LIST>
							<LEDGERNAME>HDFC Bank</LEDGERNAME>
							<ISDEEMEDPOSITIVE>Yes</ISDEEMEDPOSITIVE>
							<AMOUNT>-5000.00</AMOUNT>
						</ALLLEDGERENTRIES.LIST>
						<ALLLEDGERENTRIES.LIST>
							<LEDGERNAME>Petty Cash</LEDGERNAME>
							<ISDEEMEDPOSITIVE>Yes</ISDEEMEDPOSITIVE>
							<AMOUNT>-3000.00</AMOUNT>
						</ALLLEDGERENTRIES.LIST>
						<ALLLEDGERENTRIES.LIST>
							<LEDGERNAME>Client Accounts</LEDGERNAME>
							<ISDEEMEDPOSITIVE>No</ISDEEMEDPOSITIVE>
							<AMOUNT>8000.00</AMOUNT>
						</ALLLEDGERENTRIES.LIST>
					</VOUCHER>
				</COLLECTION>
			</DATA>
		</BODY>
	</ENVELOPE>`

	var parsed []tallywire.VoucherEntry
	err := tallyxml.StreamParseVouchers(strings.NewReader(xmlData), func(v tallywire.VoucherEntry) error {
		parsed = append(parsed, v)
		return nil
	})

	if err != nil {
		t.Fatalf("StreamParseVouchers failed: %v", err)
	}
	if len(parsed) != 1 {
		t.Fatalf("expected 1 parsed voucher, got %d", len(parsed))
	}
	if parsed[0].Amount != "8000.00" {
		t.Errorf("expected total voucher amount '8000.00' matching split debit/credit lines, got %s", parsed[0].Amount)
	}
}

func TestStreamParseVouchers_InventoryAndCategoryCostCenters(t *testing.T) {
	xmlData := `
	<ENVELOPE>
		<BODY>
			<DATA>
				<COLLECTION>
					<VOUCHER>
						<GUID>vch-inv-999</GUID>
						<VOUCHERNUMBER>INV-999</VOUCHERNUMBER>
						<VOUCHERTYPENAME>Sales</VOUCHERTYPENAME>
						<DATE>20260420</DATE>
						<ALTERID>10099</ALTERID>
						<ALLLEDGERENTRIES.LIST>
							<LEDGERNAME>Sales Revenue</LEDGERNAME>
							<ISDEEMEDPOSITIVE>No</ISDEEMEDPOSITIVE>
							<AMOUNT>5000.00</AMOUNT>
							<CATEGORYALLOCATIONS.LIST>
								<COSTCENTREALLOCATIONS.LIST>
									<NAME>North Region</NAME>
									<CATEGORY>Sales Dept</CATEGORY>
									<AMOUNT>5000.00</AMOUNT>
								</COSTCENTREALLOCATIONS.LIST>
							</CATEGORYALLOCATIONS.LIST>
						</ALLLEDGERENTRIES.LIST>
						<ALLINVENTORYENTRIES.LIST>
							<STOCKITEMNAME>Widget A</STOCKITEMNAME>
							<ISDEEMEDPOSITIVE>No</ISDEEMEDPOSITIVE>
							<BILLEDQTY>10 Pcs</BILLEDQTY>
							<ACTUALQTY>10 Pcs</ACTUALQTY>
							<RATE>500.00/Pcs</RATE>
							<AMOUNT>5000.00</AMOUNT>
							<ACCOUNTINGALLOCATIONS.LIST>
								<LEDGERNAME>Sales Revenue Item</LEDGERNAME>
								<ISDEEMEDPOSITIVE>No</ISDEEMEDPOSITIVE>
								<AMOUNT>5000.00</AMOUNT>
							</ACCOUNTINGALLOCATIONS.LIST>
							<BATCHALLOCATIONS.LIST>
								<BATCHNAME>BATCH-2026-A</BATCHNAME>
								<GODOWNNAME>Main Warehouse</GODOWNNAME>
								<BILLEDQTY>10 Pcs</BILLEDQTY>
								<ACTUALQTY>10 Pcs</ACTUALQTY>
								<AMOUNT>5000.00</AMOUNT>
							</BATCHALLOCATIONS.LIST>
						</ALLINVENTORYENTRIES.LIST>
					</VOUCHER>
				</COLLECTION>
			</DATA>
		</BODY>
	</ENVELOPE>`

	var parsed []tallywire.VoucherEntry
	err := tallyxml.StreamParseVouchers(strings.NewReader(xmlData), func(v tallywire.VoucherEntry) error {
		parsed = append(parsed, v)
		return nil
	})

	if err != nil {
		t.Fatalf("StreamParseVouchers failed: %v", err)
	}

	if len(parsed) != 1 {
		t.Fatalf("expected 1 parsed voucher, got %d", len(parsed))
	}

	v := parsed[0]
	if len(v.Lines) != 2 {
		t.Fatalf("expected 2 ledger lines (1 direct + 1 inventory accounting allocation), got %d", len(v.Lines))
	}
	if v.Lines[0].CostCenters[0].Name != "North Region" {
		t.Errorf("expected cost center 'North Region', got %s", v.Lines[0].CostCenters[0].Name)
	}
	if v.Lines[1].LedgerName != "Sales Revenue Item" {
		t.Errorf("expected inventory accounting ledger 'Sales Revenue Item', got %s", v.Lines[1].LedgerName)
	}

	if len(v.InventoryLines) != 1 {
		t.Fatalf("expected 1 inventory line, got %d", len(v.InventoryLines))
	}
	inv := v.InventoryLines[0]
	if inv.StockItemName != "Widget A" || inv.BilledQty != "10" {
		t.Errorf("unexpected inventory line: %+v", inv)
	}
	if inv.RateAmount == nil || *inv.RateAmount != "500.00" || inv.RateUnit != "Pcs" {
		t.Errorf("unexpected parsed rate: rateAmt=%v, unit=%s", inv.RateAmount, inv.RateUnit)
	}
}

func TestParseTallyOpeningOrClosingBalance(t *testing.T) {
	tests := []struct {
		input    string
		want     string
		wantErr  bool
	}{
		{"-9040.00", "9040.00", false},
		{"9040.00Dr", "9040.00", false},
		{"75330.00", "-75330.00", false},
		{"75330.00Cr", "-75330.00", false},
		{"0.00", "0.00", false},
	}

	for _, tt := range tests {
		got, err := tallyxml.ParseTallyOpeningOrClosingBalance(tt.input)
		if (err != nil) != tt.wantErr {
			t.Fatalf("ParseTallyOpeningOrClosingBalance(%q) error = %v, wantErr %v", tt.input, err, tt.wantErr)
		}
		if got != tt.want {
			t.Errorf("ParseTallyOpeningOrClosingBalance(%q) = %q, want %q", tt.input, got, tt.want)
		}
	}
}

func TestParseTallyRate(t *testing.T) {
	amt, unit := tallyxml.ParseTallyRate("120.00/Box")
	if amt != "120.00" || unit != "Box" {
		t.Errorf("ParseTallyRate(\"120.00/Box\") = (%q, %q), want (\"120.00\", \"Box\")", amt, unit)
	}

	amt2, unit2 := tallyxml.ParseTallyRate("500.00")
	if amt2 != "500.00" || unit2 != "" {
		t.Errorf("ParseTallyRate(\"500.00\") = (%q, %q), want (\"500.00\", \"\")", amt2, unit2)
	}
}

func TestBuildTDLEnvelope(t *testing.T) {
	env := tallyxml.BuildTDLEnvelope("Test Company", "Voucher", 500)
	if !strings.Contains(env, "<SVCURRENTCOMPANY>Test Company</SVCURRENTCOMPANY>") {
		t.Errorf("envelope missing company name: %s", env)
	}
	if !strings.Contains(env, "<SVEXPORTFORMAT>$$SysName:XML</SVEXPORTFORMAT>") {
		t.Errorf("envelope missing SVEXPORTFORMAT: %s", env)
	}
	if !strings.Contains(env, "<FETCH>AllLedgerEntries.LedgerName</FETCH>") {
		t.Errorf("envelope missing explicit FETCH tag for AllLedgerEntries: %s", env)
	}
}

func TestBuildAndParseVoucherKeys(t *testing.T) {
	exportStr, err := tallyxml.BuildVoucherKeysExport("Test Company", "20250401", "20260331")
	if err != nil {
		t.Fatalf("unexpected error building voucher keys export: %v", err)
	}

	if !strings.Contains(exportStr, "ProbeAllVoucherKeys") || !strings.Contains(exportStr, "<FETCH>Guid</FETCH>") {
		t.Errorf("unexpected voucher keys export: %s", exportStr)
	}

	rawXML := []byte(`
	<ENVELOPE>
		<HEADER><STATUS>1</STATUS></HEADER>
		<BODY>
			<DATA>
				<COLLECTION>
					<VOUCHER><GUID>key-guid-001</GUID></VOUCHER>
					<VOUCHER><GUID>key-guid-002</GUID></VOUCHER>
				</COLLECTION>
			</DATA>
		</BODY>
	</ENVELOPE>`)

	guids, err := tallyxml.ParseVoucherKeys(rawXML)
	if err != nil {
		t.Fatalf("unexpected parse error: %v", err)
	}

	if len(guids) != 2 || guids[0] != "key-guid-001" || guids[1] != "key-guid-002" {
		t.Errorf("unexpected parsed GUIDs: %+v", guids)
	}
}

func TestStreamParseVouchers_MalformedXML(t *testing.T) {
	malformedXML := `<ENVELOPE><BODY><DATA><COLLECTION><VOUCHER><GUID>123</GUID><UNCLOSED_TAG>`

	err := tallyxml.StreamParseVouchers(strings.NewReader(malformedXML), func(v tallywire.VoucherEntry) error {
		return nil
	})

	if err == nil {
		t.Fatalf("expected XML syntax error for malformed payload, got nil")
	}
}

func TestStreamParseVouchers_CallbackErrorPropagation(t *testing.T) {
	xmlData := `
	<ENVELOPE>
		<BODY>
			<DATA>
				<COLLECTION>
					<VOUCHER>
						<GUID>vch-err-01</GUID>
						<DATE>20260415</DATE>
					</VOUCHER>
				</COLLECTION>
			</DATA>
		</BODY>
	</ENVELOPE>`

	cbErr := errors.New("callback processing failed")
	err := tallyxml.StreamParseVouchers(strings.NewReader(xmlData), func(v tallywire.VoucherEntry) error {
		return cbErr
	})

	if err == nil || !strings.Contains(err.Error(), "callback processing failed") {
		t.Fatalf("expected callback error to be propagated, got %v", err)
	}
}

func TestStreamParseVouchers_CancelledVoucher(t *testing.T) {
	xmlData := `
	<ENVELOPE>
		<BODY>
			<DATA>
				<COLLECTION>
					<VOUCHER>
						<GUID>vch-cancelled-001</GUID>
						<VOUCHERNUMBER>INV-CAN-01</VOUCHERNUMBER>
						<VOUCHERTYPENAME>Sales</VOUCHERTYPENAME>
						<DATE>20260420</DATE>
						<ALTERID>10099</ALTERID>
						<ISCANCELLED>Yes</ISCANCELLED>
					</VOUCHER>
				</COLLECTION>
			</DATA>
		</BODY>
	</ENVELOPE>`

	var parsed []tallywire.VoucherEntry
	err := tallyxml.StreamParseVouchers(strings.NewReader(xmlData), func(v tallywire.VoucherEntry) error {
		parsed = append(parsed, v)
		return nil
	})

	if err != nil {
		t.Fatalf("StreamParseVouchers failed for cancelled voucher: %v", err)
	}

	if len(parsed) != 1 {
		t.Fatalf("expected 1 parsed voucher, got %d", len(parsed))
	}

	v := parsed[0]
	if !v.IsCancelled {
		t.Errorf("expected IsCancelled to be true, got false")
	}
	if v.TallyGUID != "vch-cancelled-001" {
		t.Errorf("expected GUID 'vch-cancelled-001', got %s", v.TallyGUID)
	}
}

func TestCleanTallyXMLEntities_LengthPreservation(t *testing.T) {
	input := []byte("<OPENINGBALANCE>&#4;</OPENINGBALANCE><OPENINGBALANCE>&#x04;</OPENINGBALANCE>")
	origLen := len(input)
	cleaned := tallyxml.CleanTallyXMLEntities(input)
	if len(cleaned) != origLen {
		t.Errorf("expected CleanTallyXMLEntities length %d to match original %d, got %d", origLen, origLen, len(cleaned))
	}
	if strings.Contains(string(cleaned), "&#4;") || strings.Contains(string(cleaned), "&#x04;") {
		t.Errorf("cleaned XML still contains control entities: %s", string(cleaned))
	}
}

func TestNewXMLSanitizingReader_ControlCharacters(t *testing.T) {
	rawInput := "Hello \x04 World \x0B Test \x1C String"
	reader := tallyxml.NewXMLSanitizingReader(strings.NewReader(rawInput))
	buf, err := io.ReadAll(reader)
	if err != nil {
		t.Fatalf("failed to read from sanitizing reader: %v", err)
	}
	out := string(buf)
	if strings.ContainsAny(out, "\x04\x0B\x1C") {
		t.Errorf("sanitizing reader output still contains raw control characters: %q", out)
	}
	if out != "Hello   World   Test   String" {
		t.Errorf("expected sanitized string 'Hello   World   Test   String', got %q", out)
	}
}

