//go:build integration
// +build integration

package store_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/golang-migrate/migrate/v4"
	_ "github.com/golang-migrate/migrate/v4/database/pgx/v5"
	_ "github.com/golang-migrate/migrate/v4/source/file"
	"github.com/jackc/pgx/v5"
)

func TestMigrations_UpAndDown(t *testing.T) {
	migratorDSN := os.Getenv("TEST_MIGRATION_DATABASE_URL")
	if migratorDSN == "" {
		migratorDSN = os.Getenv("TEST_DATABASE_URL")
	}
	if migratorDSN == "" {
		t.Skip("Skipping migration integration test: TEST_DATABASE_URL environment variable is not set.")
	}

	migrationsPath := filepath.ToSlash(filepath.Join("..", "..", "migrations"))
	if _, err := os.Stat(migrationsPath); err != nil {
		t.Skipf("Skipping migration integration test: migrations directory %s not found", migrationsPath)
	}

	mDSN := migratorDSN
	if strings.HasPrefix(mDSN, "postgres://") {
		mDSN = "pgx5://" + strings.TrimPrefix(mDSN, "postgres://")
	} else if strings.HasPrefix(mDSN, "postgresql://") {
		mDSN = "pgx5://" + strings.TrimPrefix(mDSN, "postgresql://")
	}

	// Clean existing schemas for reproducible migration up/down test
	if conn, err := pgx.Connect(context.Background(), migratorDSN); err == nil {
		_, _ = conn.Exec(context.Background(), "DROP SCHEMA IF EXISTS reports CASCADE; DROP SCHEMA IF EXISTS analytics CASCADE; DROP SCHEMA IF EXISTS tally CASCADE; DROP TABLE IF EXISTS schema_migrations CASCADE;")
		_ = conn.Close(context.Background())
	}

	m, err := migrate.New("file://"+migrationsPath, mDSN)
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
