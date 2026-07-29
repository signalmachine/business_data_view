package tallyxml

import (
	"bytes"
	"testing"
)

func TestBuildCompanyDiscoveryExport(t *testing.T) {
	xmlBytes, err := BuildCompanyDiscoveryExport()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	str := string(xmlBytes)
	if !bytes.Contains(xmlBytes, []byte("<ID>List of Companies</ID>")) {
		t.Errorf("expected List of Companies in payload, got %s", str)
	}
	if !bytes.Contains(xmlBytes, []byte("<TYPE>Company</TYPE>")) {
		t.Errorf("expected TYPE Company in payload, got %s", str)
	}
	if !bytes.Contains(xmlBytes, []byte("<NATIVEMETHOD>Name</NATIVEMETHOD>")) {
		t.Errorf("expected NATIVEMETHOD Name in payload, got %s", str)
	}
	if !bytes.Contains(xmlBytes, []byte("<FETCH>GSTIENNO</FETCH>")) {
		t.Errorf("expected FETCH GSTIENNO in payload, got %s", str)
	}
}

func TestParseCompanyDiscovery(t *testing.T) {
	rawXML := []byte(`
<ENVELOPE>
	<HEADER><STATUS>1</STATUS></HEADER>
	<BODY>
		<DATA>
			<COLLECTION>
				<COMPANY NAME="Acme Trading Co.">
					<NAME>Acme Trading Co.</NAME>
					<GUID>5c82a10d-2b4a-4c4f-9e4a-9b1b510c5980</GUID>
					<COMPANYNUMBER>10001</COMPANYNUMBER>
					<GSTIENNO>27AAAAA0000A1Z5</GSTIENNO>
				</COMPANY>
				<COMPANY NAME="Beta Enterprises">
					<NAME>Beta Enterprises</NAME>
					<GUID>8f12a30b-1111-2222-3333-444455556666</GUID>
					<COMPANYNUMBER>10002</COMPANYNUMBER>
					<GSTIENNO></GSTIENNO>
				</COMPANY>
			</COLLECTION>
		</DATA>
	</BODY>
</ENVELOPE>
`)

	companies, err := ParseCompanyDiscovery(rawXML)
	if err != nil {
		t.Fatalf("unexpected parse error: %v", err)
	}

	if len(companies) != 2 {
		t.Fatalf("expected 2 companies, got %d", len(companies))
	}

	c1 := companies[0]
	if c1.Name != "Acme Trading Co." || c1.GUID != "5c82a10d-2b4a-4c4f-9e4a-9b1b510c5980" || c1.CompanyNumber != "10001" {
		t.Errorf("unexpected company 1 details: %+v", c1)
	}
	if c1.GSTIN != "27AAAAA0000A1Z5" || c1.PAN != "AAAAA0000A" {
		t.Errorf("unexpected GSTIN/PAN for company 1: GSTIN=%q, PAN=%q", c1.GSTIN, c1.PAN)
	}

	c2 := companies[1]
	if c2.Name != "Beta Enterprises" || c2.GUID != "8f12a30b-1111-2222-3333-444455556666" || c2.CompanyNumber != "10002" {
		t.Errorf("unexpected company 2 details: %+v", c2)
	}
	if c2.PAN != "" {
		t.Errorf("expected empty PAN for company 2, got %q", c2.PAN)
	}
}

func TestCheckTallyError(t *testing.T) {
	errXML := []byte(`
<ENVELOPE>
	<HEADER><STATUS>0</STATUS></HEADER>
	<BODY>
		<ERROR>Company is not open in Tally Prime</ERROR>
	</BODY>
</ENVELOPE>
`)
	err := CheckTallyError(errXML)
	if err == nil {
		t.Fatalf("expected error from Tally error XML, got nil")
	}
	if err.Error() != "tally gateway error: Company is not open in Tally Prime" {
		t.Errorf("unexpected error string: %v", err)
	}
}

func TestDerivePANFromGSTIN(t *testing.T) {
	tests := []struct {
		gstin    string
		expected string
	}{
		{"27AAAAA0000A1Z5", "AAAAA0000A"},
		{"07ABCDE1234F1Z0", "ABCDE1234F"},
		{"INVALID_GSTIN", ""},
		{"", ""},
	}

	for _, tt := range tests {
		got := DerivePANFromGSTIN(tt.gstin)
		if got != tt.expected {
			t.Errorf("DerivePANFromGSTIN(%q) = %q, want %q", tt.gstin, got, tt.expected)
		}
	}
}
