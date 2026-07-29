package repl_test

import (
	"testing"

	"business_data_view/internal/repl"
)

func TestNew(t *testing.T) {
	validUUID := "a1b2c3d4-e5f6-4a5b-8c7d-9e8f7a6b5c4d"
	sh, err := repl.New(nil, validUUID)
	if err != nil {
		t.Fatalf("unexpected error initializing shell: %v", err)
	}
	if sh == nil {
		t.Fatal("expected non-nil shell")
	}

	invalidUUID := "not-a-uuid"
	_, err = repl.New(nil, invalidUUID)
	if err == nil {
		t.Error("expected error for invalid UUID, got nil")
	}
}

func TestIsQueryAllowed(t *testing.T) {
	tests := []struct {
		name    string
		sql     string
		allowed bool
	}{
		{"Basic SELECT", "SELECT * FROM tally.vouchers", true},
		{"Lowercase select", "select ledger_name from reports.trial_balance", true},
		{"WITH CTE statement", "WITH summary AS (SELECT * FROM tally.companies) SELECT * FROM summary", true},
		{"Leading whitespace SELECT", "   SELECT 1", true},
		{"DELETE statement", "DELETE FROM tally.vouchers WHERE alter_id > 100", false},
		{"UPDATE statement", "UPDATE tally.vouchers SET is_deleted = true", false},
		{"INSERT statement", "INSERT INTO tally.companies (display_name) VALUES ('Test')", false},
		{"DROP TABLE statement", "DROP TABLE tally.vouchers", false},
		{"ALTER TABLE statement", "ALTER TABLE tally.vouchers DROP COLUMN amount", false},
		{"Multiline SELECT statement", "SELECT *\nFROM tally.vouchers\nWHERE 1=1;", true},
		{"Semicolon inside string literal", "SELECT * FROM tally.ledgers WHERE ledger_name = 'ABC; Corp'", true},
		{"Stacked query attempt", "SELECT 1; DROP TABLE tally.vouchers", false},
		{"Tab-separated mutation keyword bypass attempt", "SELECT\tSET\t1", false},
		{"Comment-separated mutation keyword bypass attempt", "SELECT/**/DROP/**/TABLE", false},
		{"Empty query", "", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := repl.IsQueryAllowed(tt.sql)
			if got != tt.allowed {
				t.Errorf("IsQueryAllowed(%q) = %v, want %v", tt.sql, got, tt.allowed)
			}
		})
	}
}

