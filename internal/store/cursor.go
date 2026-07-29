package store

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

func GetCursor(ctx context.Context, db DBTX, companyID uuid.UUID, recordType string) (int64, error) {
	var v int64
	err := db.QueryRow(ctx, `
		SELECT last_alter_id FROM tally.sync_cursors
		WHERE company_id = $1 AND record_type = $2
	`, companyID, recordType).Scan(&v)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil
	}
	return v, err
}

func SetCursor(ctx context.Context, db DBTX, companyID uuid.UUID, recordType string, alterID int64) error {
	_, err := db.Exec(ctx, `
		INSERT INTO tally.sync_cursors (company_id, record_type, last_alter_id, last_synced_at)
		VALUES ($1, $2, $3, now())
		ON CONFLICT (company_id, record_type) DO UPDATE
		SET last_alter_id = EXCLUDED.last_alter_id, last_synced_at = now()
		WHERE EXCLUDED.last_alter_id > tally.sync_cursors.last_alter_id
	`, companyID, recordType, alterID)
	return err
}
