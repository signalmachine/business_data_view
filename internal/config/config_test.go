package config_test

import (
	"os"
	"path/filepath"
	"testing"

	"business_data_view/internal/config"
)

func TestLoadEnv(t *testing.T) {
	// Setup temporary .env file
	tmpDir := t.TempDir()
	envPath := filepath.Join(tmpDir, ".env.test")

	envContent := `
# Sample configuration file comment
TEST_DB_URL="postgres://user:pass@localhost:5432/test_db?sslmode=disable"
PORT=9090
export JWT_SECRET='custom_secret_key'
EMPTY_VAL=
`
	if err := os.WriteFile(envPath, []byte(envContent), 0644); err != nil {
		t.Fatalf("failed to write temp env file: %v", err)
	}

	// Pre-set an environment variable to verify precedence
	_ = os.Setenv("PORT", "7070")
	defer func() {
		_ = os.Unsetenv("PORT")
		_ = os.Unsetenv("TEST_DB_URL")
		_ = os.Unsetenv("JWT_SECRET")
		_ = os.Unsetenv("EMPTY_VAL")
	}()

	if err := config.LoadEnv(envPath); err != nil {
		t.Fatalf("LoadEnv failed: %v", err)
	}

	tests := []struct {
		key  string
		want string
	}{
		{"TEST_DB_URL", "postgres://user:pass@localhost:5432/test_db?sslmode=disable"},
		{"PORT", "7070"}, // Pre-existing env var takes precedence
		{"JWT_SECRET", "custom_secret_key"},
		{"EMPTY_VAL", ""},
	}

	for _, tt := range tests {
		t.Run(tt.key, func(t *testing.T) {
			got := os.Getenv(tt.key)
			if got != tt.want {
				t.Errorf("os.Getenv(%q) = %q, want %q", tt.key, got, tt.want)
			}
		})
	}
}

func TestLoadEnvMissingFile(t *testing.T) {
	tmpDir := t.TempDir()
	nonExistentPath := filepath.Join(tmpDir, "does_not_exist.env")

	// Missing file should return nil error (optional .env)
	if err := config.LoadEnv(nonExistentPath); err != nil {
		t.Errorf("expected nil error for missing .env file, got: %v", err)
	}
}
