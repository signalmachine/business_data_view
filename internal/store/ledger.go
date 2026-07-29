package store

import (
	"context"
	"log"
	"strings"

	"business_data_view/internal/tallywire"
	"business_data_view/internal/tallyxml"
	"github.com/cockroachdb/apd/v3"
	"github.com/google/uuid"
)

func IngestLedger(ctx context.Context, db DBTX, companyID uuid.UUID, l tallywire.LedgerEntry) error {
	dataSource := l.DataSource
	if dataSource == "" {
		dataSource = "tally"
	}
	rawID := l.TallyGUID
	if rawID == "" {
		rawID = l.ExternalID
	}
	if rawID == "" {
		rawID = l.Name
	}
	ledgerGUID := ResolveUUID(dataSource, rawID)

	partyType := l.PartyType
	if partyType == "" && (l.ParentGroup == "Sundry Debtors" || l.ParentGroup == "Sundry Creditors") {
		partyType = "Regular"
	}

	opBal := l.OpeningBalance
	if parsed, err := tallyxml.ParseTallyOpeningOrClosingBalance(opBal); err == nil {
		opBal = parsed
	}

	_, err := db.Exec(ctx, `
		INSERT INTO tally.ledgers (
			company_id, ledger_guid, data_source, alter_id, name, parent_group,
			tax_subtype, opening_balance, is_billwise, gstin, pan, party_type, state, address, phone
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15)
		ON CONFLICT (company_id, ledger_guid) DO UPDATE
		SET data_source = EXCLUDED.data_source, name = EXCLUDED.name, parent_group = EXCLUDED.parent_group,
			tax_subtype = EXCLUDED.tax_subtype, alter_id = EXCLUDED.alter_id,
			opening_balance = EXCLUDED.opening_balance, is_billwise = EXCLUDED.is_billwise,
			gstin = EXCLUDED.gstin, pan = EXCLUDED.pan, party_type = EXCLUDED.party_type, state = EXCLUDED.state,
			address = EXCLUDED.address, phone = EXCLUDED.phone,
			is_deleted = FALSE, deleted_at = NULL
		WHERE (EXCLUDED.data_source = 'tally' AND EXCLUDED.alter_id > tally.ledgers.alter_id)
		   OR (EXCLUDED.data_source != 'tally')
	`, companyID, ledgerGUID, dataSource, l.AlterID, l.Name, l.ParentGroup,
		l.TaxSubtype, opBal, l.IsBillwise, l.GSTIN, l.PAN, partyType, l.State, l.Address, l.Phone)
	return err
}

func IngestStockItem(ctx context.Context, db DBTX, companyID uuid.UUID, s tallywire.StockItemEntry) error {
	dataSource := s.DataSource
	if dataSource == "" {
		dataSource = "tally"
	}
	rawID := s.TallyGUID
	if rawID == "" {
		rawID = s.ExternalID
	}
	itemGUID := ResolveUUID(dataSource, rawID)

	opBal := strings.TrimSpace(s.OpeningBalance)
	if opBal == "" {
		opBal = "0"
	} else {
		parts := strings.Fields(opBal)
		if len(parts) > 0 {
			dec, cond, err := apd.NewFromString(parts[0])
			if err == nil && !cond.Any() {
				opBal = dec.String()
			} else {
				log.Printf("[Stock Item Warning] Failed to parse opening balance '%s' for item %s: %v", s.OpeningBalance, s.Name, err)
				opBal = parts[0]
			}
		}
	}

	opVal := strings.TrimSpace(s.OpeningValue)
	if opVal == "" {
		opVal = "0.00"
	} else {
		parts := strings.Fields(opVal)
		if len(parts) > 0 {
			dec, cond, err := apd.NewFromString(parts[0])
			if err == nil && !cond.Any() {
				opVal = dec.String()
			} else {
				log.Printf("[Stock Item Warning] Failed to parse opening value '%s' for item %s: %v", s.OpeningValue, s.Name, err)
				opVal = parts[0]
			}
		}
	}

	_, err := db.Exec(ctx, `
		INSERT INTO tally.stock_items (
			company_id, item_guid, alter_id, name, parent_group, base_units, opening_balance, opening_value
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		ON CONFLICT (company_id, item_guid) DO UPDATE
		SET name = EXCLUDED.name, parent_group = EXCLUDED.parent_group,
			base_units = EXCLUDED.base_units, alter_id = EXCLUDED.alter_id,
			opening_balance = EXCLUDED.opening_balance, opening_value = EXCLUDED.opening_value,
			is_deleted = FALSE, deleted_at = NULL
		WHERE EXCLUDED.alter_id > tally.stock_items.alter_id
	`, companyID, itemGUID, s.AlterID, s.Name, s.ParentGroup, s.BaseUnits, opBal, opVal)
	return err
}

func IngestGroup(ctx context.Context, db DBTX, companyID uuid.UUID, g tallywire.GroupEntry) error {
	dataSource := g.DataSource
	if dataSource == "" {
		dataSource = "tally"
	}
	groupGUID := ResolveUUID(dataSource, g.TallyGUID)
	_, err := db.Exec(ctx, `
		INSERT INTO tally.groups (
			company_id, group_guid, alter_id, name, parent, primary_group, is_revenue
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		ON CONFLICT (company_id, group_guid) DO UPDATE
		SET name = EXCLUDED.name, parent = EXCLUDED.parent, primary_group = EXCLUDED.primary_group,
			is_revenue = EXCLUDED.is_revenue, alter_id = EXCLUDED.alter_id,
			is_deleted = FALSE, deleted_at = NULL
		WHERE EXCLUDED.alter_id > tally.groups.alter_id
	`, companyID, groupGUID, g.AlterID, g.Name, g.Parent, g.PrimaryGroup, g.IsRevenue)
	return err
}

func IngestGodown(ctx context.Context, db DBTX, companyID uuid.UUID, godown tallywire.GodownEntry) error {
	dataSource := godown.DataSource
	if dataSource == "" {
		dataSource = "tally"
	}
	godownGUID := ResolveUUID(dataSource, godown.TallyGUID)
	_, err := db.Exec(ctx, `
		INSERT INTO tally.godowns (
			company_id, godown_guid, alter_id, name, parent
		)
		VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (company_id, godown_guid) DO UPDATE
		SET name = EXCLUDED.name, parent = EXCLUDED.parent, alter_id = EXCLUDED.alter_id,
			is_deleted = FALSE, deleted_at = NULL
		WHERE EXCLUDED.alter_id > tally.godowns.alter_id
	`, companyID, godownGUID, godown.AlterID, godown.Name, godown.Parent)
	return err
}
