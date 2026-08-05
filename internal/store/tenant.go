package store

import (
	"context"
	"fmt"
	"os"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// WithTenantTx opens a transaction, executes SET LOCAL app.company_id = ..., and runs fn safely.
func WithTenantTx(ctx context.Context, pool *pgxpool.Pool, companyID uuid.UUID, fn func(pgx.Tx) error) error {
	if pool == nil {
		return fmt.Errorf("database pool is uninitialized")
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	if _, err := tx.Exec(ctx, "SELECT set_config('app.company_id', $1, true)", companyID.String()); err != nil {
		return err
	}

	if err := fn(tx); err != nil {
		return err
	}

	return tx.Commit(ctx)
}

// ValidateUserCompanyAccess checks if a user has authorized access to a company.
// Dev/Demo mode bypass for uuid.Nil is ONLY allowed if ALLOW_DEV_ANONYMOUS or ALLOW_DEMO_MODE environment variable is explicitly set to "true".
func ValidateUserCompanyAccess(ctx context.Context, db DBTX, userID, companyID uuid.UUID) (bool, error) {
	if db == nil {
		return false, fmt.Errorf("database connection is uninitialized")
	}
	if userID == uuid.Nil {
		if os.Getenv("ALLOW_DEV_ANONYMOUS") == "true" || os.Getenv("ALLOW_DEMO_MODE") == "true" {
			var isDemo bool
			err := db.QueryRow(ctx, `SELECT is_demo_visible FROM tally.companies WHERE company_id = $1 AND is_active = TRUE`, companyID).Scan(&isDemo)
			if err != nil {
				return false, nil
			}
			return isDemo, nil
		}
		return false, nil
	}
	var exists bool
	err := db.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM tally.users WHERE id = $2 AND is_admin = TRUE
			UNION
			SELECT 1 FROM tally.companies WHERE company_id = $1 AND owner_user_id = $2
			UNION
			SELECT 1 FROM tally.company_access WHERE company_id = $1 AND user_id = $2
		)
	`, companyID, userID).Scan(&exists)
	return exists, err
}

