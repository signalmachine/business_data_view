//go:build integration
// +build integration

package store_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/golang-migrate/migrate/v4"
	_ "github.com/golang-migrate/migrate/v4/database/pgx/v5"
	_ "github.com/golang-migrate/migrate/v4/source/file"
)

func TestMigrations_UpAndDown(t *testing.T) {
	migratorDSN := os.Getenv("TEST_MIGRATION_DATABASE_URL")
	if migratorDSN == "" {
		migratorDSN = os.Getenv("TEST_DATABASE_URL")
	}
	if migratorDSN == "" {
		t.Skip("Skipping migration integration test: TEST_DATABASE_URL environment variable is not set.")
	}

	migrationsPath := filepath.Join("..", "..", "migrations")
	if _, err := os.Stat(migrationsPath); err != nil {
		t.Skipf("Skipping migration integration test: migrations directory %s not found", migrationsPath)
	}

	m, err := migrate.New("file://"+migrationsPath, migratorDSN)
	if err != nil {
		t.Fatalf("failed to create migrator instance: %v", err)
	}
	defer m.Close()

	if err := m.Up(); err != nil && err != migrate.ErrNoChange {
		t.Fatalf("m.Up() failed: %v", err)
	}

	err = m.Up()
	if err != migrate.ErrNoChange {
		t.Errorf("expected migrate.ErrNoChange on idempotent Up(), got: %v", err)
	}

	if err := m.Down(); err != nil && err != migrate.ErrNoChange {
		t.Fatalf("m.Down() failed: %v", err)
	}

	if err := m.Up(); err != nil && err != migrate.ErrNoChange {
		t.Fatalf("m.Up() after m.Down() failed: %v", err)
	}
}
