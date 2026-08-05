// workflow: master-sync
package store

import (
	"context"
	"fmt"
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
		rawID = l.Name
	}
	ledgerGUID := ResolveUUID(dataSource, rawID)

	partyType := l.PartyType
	if partyType == "" && (l.ParentGroup == "Sundry Debtors" || l.ParentGroup == "Sundry Creditors") {
		partyType = "Regular"
	}

	opBal := l.OpeningBalance
	if opBal != "" {
		parsed, err := tallyxml.ParseTallyOpeningOrClosingBalance(opBal)
		if err != nil {
			return fmt.Errorf("ledger %q (guid %s): failed to parse opening balance %q: %w", l.Name, l.TallyGUID, l.OpeningBalance, err)
		}
		opBal = parsed
	} else {
		opBal = "0.00"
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
		rawID = s.Name
	}
	if rawID == "" {
		return fmt.Errorf("missing stock item identifier (TallyGUID or Name)")
	}
	itemGUID := ResolveUUID(dataSource, rawID)

	opBal := strings.TrimSpace(s.OpeningBalance)
	if opBal == "" {
		opBal = "0"
	} else {
		parts := strings.Fields(opBal)
		if len(parts) > 0 {
			dec, cond, err := apd.NewFromString(parts[0])
			if err != nil || cond.Any() {
				return fmt.Errorf("failed to parse opening balance '%s' (cond: %v) for item %s: %w", s.OpeningBalance, cond, s.Name, err)
			}
			opBal = dec.String()
		}
	}

	opVal := strings.TrimSpace(s.OpeningValue)
	if opVal == "" {
		opVal = "0.00"
	} else {
		dec, cond, err := apd.NewFromString(opVal)
		if err != nil || cond.Any() {
			parsed, parseErr := tallyxml.ParseTallyOpeningOrClosingBalance(opVal)
			if parseErr != nil {
				return fmt.Errorf("failed to parse opening value %q for item %s: %w", s.OpeningValue, s.Name, parseErr)
			}
			dec, cond, err = apd.NewFromString(parsed)
			if err != nil || cond.Any() {
				return fmt.Errorf("failed to convert parsed opening value %q for item %s: %w", parsed, s.Name, err)
			}
		}
		dec.Abs(dec)
		opVal = dec.String()
	}

	closeBal := strings.TrimSpace(s.ClosingBalance)
	if closeBal == "" {
		closeBal = "0"
	} else {
		parts := strings.Fields(closeBal)
		if len(parts) > 0 {
			dec, cond, err := apd.NewFromString(parts[0])
			if err != nil || cond.Any() {
				return fmt.Errorf("failed to parse closing balance '%s' (cond: %v) for item %s: %w", s.ClosingBalance, cond, s.Name, err)
			}
			closeBal = dec.String()
		}
	}

	closeVal := strings.TrimSpace(s.ClosingValue)
	if closeVal == "" {
		closeVal = "0.00"
	} else {
		dec, cond, err := apd.NewFromString(closeVal)
		if err != nil || cond.Any() {
			parsed, parseErr := tallyxml.ParseTallyOpeningOrClosingBalance(closeVal)
			if parseErr != nil {
				return fmt.Errorf("failed to parse closing value %q for item %s: %w", s.ClosingValue, s.Name, parseErr)
			}
			dec, cond, err = apd.NewFromString(parsed)
			if err != nil || cond.Any() {
				return fmt.Errorf("failed to convert parsed closing value %q for item %s: %w", parsed, s.Name, err)
			}
		}
		dec.Abs(dec)
		closeVal = dec.String()
	}

	_, err := db.Exec(ctx, `
		INSERT INTO tally.stock_items (
			company_id, item_guid, alter_id, name, parent_group, base_units, opening_balance, opening_value, closing_balance, closing_value
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
		ON CONFLICT (company_id, item_guid) DO UPDATE
		SET name = EXCLUDED.name, parent_group = EXCLUDED.parent_group,
			base_units = EXCLUDED.base_units, alter_id = EXCLUDED.alter_id,
			opening_balance = EXCLUDED.opening_balance, opening_value = EXCLUDED.opening_value,
			closing_balance = EXCLUDED.closing_balance, closing_value = EXCLUDED.closing_value,
			is_deleted = FALSE, deleted_at = NULL
		WHERE (EXCLUDED.alter_id > tally.stock_items.alter_id) OR ($11 != 'tally')
	`, companyID, itemGUID, s.AlterID, s.Name, s.ParentGroup, s.BaseUnits, opBal, opVal, closeBal, closeVal, dataSource)
	return err
}

func IngestGroup(ctx context.Context, db DBTX, companyID uuid.UUID, g tallywire.GroupEntry) error {
	dataSource := g.DataSource
	if dataSource == "" {
		dataSource = "tally"
	}
	rawID := g.TallyGUID
	if rawID == "" {
		rawID = g.Name
	}
	if rawID == "" {
		return fmt.Errorf("missing group identifier (TallyGUID or Name)")
	}
	groupGUID := ResolveUUID(dataSource, rawID)
	_, err := db.Exec(ctx, `
		INSERT INTO tally.groups (
			company_id, group_guid, alter_id, name, parent, primary_group, is_revenue
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		ON CONFLICT (company_id, group_guid) DO UPDATE
		SET name = EXCLUDED.name, parent = EXCLUDED.parent, primary_group = EXCLUDED.primary_group,
			is_revenue = EXCLUDED.is_revenue, alter_id = EXCLUDED.alter_id,
			is_deleted = FALSE, deleted_at = NULL
		WHERE (EXCLUDED.alter_id > tally.groups.alter_id) OR ($8 != 'tally')
	`, companyID, groupGUID, g.AlterID, g.Name, g.Parent, g.PrimaryGroup, g.IsRevenue, dataSource)
	return err
}

func IngestGodown(ctx context.Context, db DBTX, companyID uuid.UUID, godown tallywire.GodownEntry) error {
	dataSource := godown.DataSource
	if dataSource == "" {
		dataSource = "tally"
	}
	rawID := godown.TallyGUID
	if rawID == "" {
		rawID = godown.Name
	}
	if rawID == "" {
		return fmt.Errorf("missing godown identifier (TallyGUID or Name)")
	}
	godownGUID := ResolveUUID(dataSource, rawID)
	_, err := db.Exec(ctx, `
		INSERT INTO tally.godowns (
			company_id, godown_guid, alter_id, name, parent
		)
		VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (company_id, godown_guid) DO UPDATE
		SET name = EXCLUDED.name, parent = EXCLUDED.parent, alter_id = EXCLUDED.alter_id,
			is_deleted = FALSE, deleted_at = NULL
		WHERE (EXCLUDED.alter_id > tally.godowns.alter_id) OR ($6 != 'tally')
	`, companyID, godownGUID, godown.AlterID, godown.Name, godown.Parent, dataSource)
	return err
}
