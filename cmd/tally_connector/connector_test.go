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

