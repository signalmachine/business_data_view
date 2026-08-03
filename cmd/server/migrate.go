package main

import (
	"fmt"
	"log"
	"strings"

	"business_data_view/migrations"

	"github.com/golang-migrate/migrate/v4"
	_ "github.com/golang-migrate/migrate/v4/database/pgx/v5"
	"github.com/golang-migrate/migrate/v4/source/iofs"
)

func RunMigrations(migratorDSN string) error {
	mDSN := migratorDSN
	if strings.HasPrefix(mDSN, "postgres://") {
		mDSN = "pgx5://" + strings.TrimPrefix(mDSN, "postgres://")
	} else if strings.HasPrefix(mDSN, "postgresql://") {
		mDSN = "pgx5://" + strings.TrimPrefix(mDSN, "postgresql://")
	}
	d, err := iofs.New(migrations.FS, ".")
	if err != nil {
		return fmt.Errorf("failed to create iofs migration source: %w", err)
	}
	m, err := migrate.NewWithSourceInstance("iofs", d, mDSN)
	if err != nil {
		return fmt.Errorf("failed to create migrator instance: %w", err)
	}
	defer m.Close()

	if err := m.Up(); err != nil && err != migrate.ErrNoChange {
		return fmt.Errorf("failed to run database up migrations: %w", err)
	}
	log.Println("[Migrations]: Schema up-to-date.")
	return nil
}
