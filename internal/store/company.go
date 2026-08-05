// workflow: company-discovery
package store

import (
	"context"
	"fmt"

	"github.com/google/uuid"
)

type Company struct {
	CompanyID   uuid.UUID
	DisplayName string
	TallyGUID   string
	OwnerUserID uuid.UUID
}

func IngestCompany(ctx context.Context, db DBTX, c Company) (uuid.UUID, error) {
	var companyID uuid.UUID
	err := db.QueryRow(ctx, `
		INSERT INTO tally.companies (display_name, tally_guid, owner_user_id, currently_open, last_seen_in_tally)
		VALUES ($1, $2, $3, TRUE, now())
		ON CONFLICT (tally_guid) DO UPDATE
		SET display_name = EXCLUDED.display_name, currently_open = TRUE, last_seen_in_tally = now()
		RETURNING company_id
	`, c.DisplayName, c.TallyGUID, c.OwnerUserID).Scan(&companyID)
	if err != nil {
		return uuid.Nil, fmt.Errorf("failed to upsert company: %w", err)
	}
	return companyID, nil
}

type DiscoveredCompanyParams struct {
	TallyGUID     string
	DisplayName   string
	CompanyNumber string
	GSTIN         string
	PAN           string
	OwnerUserID   uuid.UUID
}

func IngestDiscoveredCompany(ctx context.Context, db DBTX, c DiscoveredCompanyParams) (uuid.UUID, error) {
	var companyID uuid.UUID
	err := db.QueryRow(ctx, `
		INSERT INTO tally.companies (
			display_name, tally_guid, gstin, pan, tally_company_number, owner_user_id, currently_open, last_seen_in_tally
		)
		VALUES ($1, $2, NULLIF($3, ''), NULLIF($4, ''), NULLIF($5, ''), $6, TRUE, now())
		ON CONFLICT (tally_guid) DO UPDATE
		SET display_name = EXCLUDED.display_name,
		    gstin = COALESCE(NULLIF(EXCLUDED.gstin, ''), tally.companies.gstin),
		    pan = COALESCE(NULLIF(EXCLUDED.pan, ''), tally.companies.pan),
		    tally_company_number = COALESCE(NULLIF(EXCLUDED.tally_company_number, ''), tally.companies.tally_company_number),
		    currently_open = TRUE,
		    last_seen_in_tally = now()
		RETURNING company_id
	`, c.DisplayName, c.TallyGUID, c.GSTIN, c.PAN, c.CompanyNumber, c.OwnerUserID).Scan(&companyID)
	if err != nil {
		return uuid.Nil, fmt.Errorf("failed to upsert discovered company: %w", err)
	}
	return companyID, nil
}

func ReconcileCompanyOpenStatus(ctx context.Context, db DBTX, ownerUserID uuid.UUID, openGUIDs []string) error {
	if len(openGUIDs) == 0 {
		_, err := db.Exec(ctx, `UPDATE tally.companies SET currently_open = FALSE WHERE owner_user_id = $1`, ownerUserID)
		return err
	}
	_, err := db.Exec(ctx, `
		UPDATE tally.companies
		SET currently_open = (tally_guid = ANY($1))
		WHERE owner_user_id = $2
	`, openGUIDs, ownerUserID)
	return err
}

