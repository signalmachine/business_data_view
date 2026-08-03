package main

import (
	"os"
	"reflect"
	"testing"

	"business_data_view/internal/tallywire"
)

func TestGetTargetCompanyNames_EnvOverride(t *testing.T) {
	_ = os.Setenv("TALLY_COMPANY_NAME", "Custom Enterprise Pvt Ltd")
	defer func() {
		_ = os.Unsetenv("TALLY_COMPANY_NAME")
	}()

	discovered := []tallywire.CompanyEntry{
		{DisplayName: "Other Company", CurrentlyOpen: true},
	}

	names := getTargetCompanyNames(discovered)
	expected := []string{"Custom Enterprise Pvt Ltd"}
	if !reflect.DeepEqual(names, expected) {
		t.Errorf("getTargetCompanyNames() = %v, want %v", names, expected)
	}
}

func TestGetTargetCompanyNames_Discovered(t *testing.T) {
	_ = os.Unsetenv("TALLY_COMPANY_NAME")

	discovered := []tallywire.CompanyEntry{
		{DisplayName: "Open Company A", CurrentlyOpen: true},
		{DisplayName: "Closed Company B", CurrentlyOpen: false},
		{DisplayName: "Open Company C", CurrentlyOpen: true},
	}

	names := getTargetCompanyNames(discovered)
	expected := []string{"Open Company A", "Open Company C"}
	if !reflect.DeepEqual(names, expected) {
		t.Errorf("getTargetCompanyNames() = %v, want %v", names, expected)
	}
}

func TestGetTargetCompanyNames_FallbackDefault(t *testing.T) {
	_ = os.Unsetenv("TALLY_COMPANY_NAME")

	discovered := []tallywire.CompanyEntry{
		{DisplayName: "Closed Company", CurrentlyOpen: false},
	}

	names := getTargetCompanyNames(discovered)
	if len(names) != 0 {
		t.Errorf("getTargetCompanyNames() = %v, want empty slice", names)
	}
}

func TestGetTargetCompanyNames_EmptyDiscovered(t *testing.T) {
	_ = os.Unsetenv("TALLY_COMPANY_NAME")

	names := getTargetCompanyNames(nil)
	if len(names) != 0 {
		t.Errorf("expected empty slice for nil discovered companies, got %v", names)
	}
}

func TestParseMasterKeys_Ledger(t *testing.T) {
	xmlData := []byte(`
		<ENVELOPE>
			<BODY>
				<DATA>
					<COLLECTION>
						<LEDGER>
							<GUID>guid-ledger-1</GUID>
							<NAME>Sales Account</NAME>
						</LEDGER>
						<LEDGER>
							<GUID>guid-ledger-2</GUID>
							<NAME>Purchase Account</NAME>
						</LEDGER>
					</COLLECTION>
				</DATA>
			</BODY>
		</ENVELOPE>
	`)
	guids, err := parseMasterKeys(xmlData, "Ledger")
	if err != nil {
		t.Fatalf("parseMasterKeys failed: %v", err)
	}
	expected := []string{"guid-ledger-1", "guid-ledger-2"}
	if !reflect.DeepEqual(guids, expected) {
		t.Errorf("got %v, want %v", guids, expected)
	}
}

func TestParseMasterKeys_Godown(t *testing.T) {
	xmlData := []byte(`
		<ENVELOPE>
			<BODY>
				<DATA>
					<COLLECTION>
						<GODOWN>
							<GUID>guid-godown-main</GUID>
							<NAME>Main Location</NAME>
						</GODOWN>
					</COLLECTION>
				</DATA>
			</BODY>
		</ENVELOPE>
	`)
	guids, err := parseMasterKeys(xmlData, "Godown")
	if err != nil {
		t.Fatalf("parseMasterKeys failed: %v", err)
	}
	expected := []string{"guid-godown-main"}
	if !reflect.DeepEqual(guids, expected) {
		t.Errorf("got %v, want %v", guids, expected)
	}
}

