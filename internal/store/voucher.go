// workflow: voucher-ingestion, tombstone-sweep
package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"business_data_view/internal/tallywire"
	"github.com/cockroachdb/apd/v3"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

type voucherSnapshot struct {
	AlterID     int64
	VchDate     time.Time
	Amount      string
	PartyLedger *string
}

// ResolveUUID parses a string identifier as UUID, or derives a deterministic UUIDv5 for non-UUID external IDs (e.g. Stripe/Shopify IDs)
func ResolveUUID(dataSource, rawID string) uuid.UUID {
	parsed, err := uuid.Parse(rawID)
	if err == nil {
		return parsed
	}
	ns := uuid.MustParse("6ba7b810-9dad-11d1-80b4-00c04fd430c8")
	return uuid.NewSHA1(ns, []byte(dataSource+":"+rawID))
}

func IngestVoucher(ctx context.Context, db DBTX, companyID uuid.UUID, v tallywire.VoucherEntry) (string, error) {
	dataSource := v.DataSource
	if dataSource == "" {
		dataSource = "tally"
	}

	rawID := v.TallyGUID
	if rawID == "" {
		rawID = v.ExternalID
	}
	if rawID == "" {
		return "", fmt.Errorf("missing voucher identifier (TallyGUID or ExternalID)")
	}
	voucherGUID := ResolveUUID(dataSource, rawID)

	var partyLedgerGUID *uuid.UUID
	if v.PartyLedgerGUID != "" {
		g := ResolveUUID(dataSource, v.PartyLedgerGUID)
		partyLedgerGUID = &g
	}

	var prev voucherSnapshot
	err := db.QueryRow(ctx, `
		SELECT alter_id, vch_date, amount::TEXT, party_ledger
		FROM tally.vouchers WHERE company_id = $1 AND voucher_guid = $2
	`, companyID, voucherGUID).Scan(&prev.AlterID, &prev.VchDate, &prev.Amount, &prev.PartyLedger)

	hadPrev := true
	if errors.Is(err, pgx.ErrNoRows) {
		hadPrev = false
	} else if err != nil {
		return "", fmt.Errorf("failed to query existing voucher: %w", err)
	}

	var metaBytes []byte
	if len(v.Metadata) > 0 {
		metaBytes, _ = json.Marshal(v.Metadata)
	}

	cmdTag, err := db.Exec(ctx, `
		INSERT INTO tally.vouchers (
			company_id, voucher_guid, data_source, metadata, alter_id, fiscal_year, voucher_number,
			voucher_type, vch_date, party_ledger, party_ledger_guid, amount, narration, is_optional, is_postdated, is_cancelled
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16)
		ON CONFLICT (company_id, voucher_guid) DO UPDATE
		SET data_source = EXCLUDED.data_source, metadata = EXCLUDED.metadata, alter_id = EXCLUDED.alter_id, fiscal_year = EXCLUDED.fiscal_year,
			voucher_number = EXCLUDED.voucher_number, voucher_type = EXCLUDED.voucher_type,
			vch_date = EXCLUDED.vch_date, party_ledger = EXCLUDED.party_ledger,
			party_ledger_guid = EXCLUDED.party_ledger_guid,
			amount = EXCLUDED.amount, narration = EXCLUDED.narration,
			is_optional = EXCLUDED.is_optional, is_postdated = EXCLUDED.is_postdated, is_cancelled = EXCLUDED.is_cancelled,
			pulled_at = now()
		WHERE (EXCLUDED.data_source = 'tally' AND EXCLUDED.alter_id > tally.vouchers.alter_id)
		   OR (EXCLUDED.data_source != 'tally')
	`, companyID, voucherGUID, dataSource, metaBytes, v.AlterID, v.FiscalYear, v.VoucherNumber,
		v.VoucherType, v.VchDate, v.PartyLedger, partyLedgerGUID, v.Amount, v.Narration, v.IsOptional, v.IsPostdated, v.IsCancelled)
	if err != nil {
		return "", fmt.Errorf("failed to upsert voucher: %w", err)
	}

	if cmdTag.RowsAffected() == 0 {
		return "skipped", nil
	}

	if hadPrev {
		prevD, condPrev, errPrev := apd.NewFromString(prev.Amount)
		newD, condNew, errNew := apd.NewFromString(v.Amount)
		if errPrev == nil && !condPrev.Any() && errNew == nil && !condNew.Any() {
			if prevD.Cmp(newD) != 0 {
				if err := logAlteration(ctx, db, companyID, voucherGUID, prev.AlterID, v.AlterID, "amount", prev.Amount, v.Amount); err != nil {
					return "", fmt.Errorf("failed to log voucher alteration: %w", err)
				}
			}
		} else if prev.Amount != v.Amount {
			if err := logAlteration(ctx, db, companyID, voucherGUID, prev.AlterID, v.AlterID, "amount", prev.Amount, v.Amount); err != nil {
				return "", fmt.Errorf("failed to log voucher alteration: %w", err)
			}
		}
	}

	if _, err := db.Exec(ctx, `DELETE FROM tally.voucher_lines WHERE company_id = $1 AND voucher_guid = $2`, companyID, voucherGUID); err != nil {
		return "", fmt.Errorf("failed to delete existing voucher lines: %w", err)
	}
	if _, err := db.Exec(ctx, `DELETE FROM tally.voucher_inventory_lines WHERE company_id = $1 AND voucher_guid = $2`, companyID, voucherGUID); err != nil {
		return "", fmt.Errorf("failed to delete existing inventory lines: %w", err)
	}

	// Ensure double-entry balancing for non-cancelled vouchers prior to DB line insertion
	if !v.IsCancelled {
		if err := ValidateDoubleEntry(v.Lines); err != nil {
			return "", err
		}
	}

	lineRows := make([][]any, len(v.Lines))
	for i, line := range v.Lines {
		var lGUID uuid.UUID
		rawLineID := strings.TrimSpace(line.LedgerGUID)
		lineLedgerName := strings.TrimSpace(line.LedgerName)

		if rawLineID != "" {
			lGUID = ResolveUUID(dataSource, rawLineID)
		} else if lineLedgerName != "" {
			var existingGUID uuid.UUID
			err := db.QueryRow(ctx, `SELECT ledger_guid FROM tally.ledgers WHERE company_id = $1 AND lower(name) = lower($2) LIMIT 1`, companyID, lineLedgerName).Scan(&existingGUID)
			if err == nil {
				lGUID = existingGUID
			} else {
				lGUID = ResolveUUID(dataSource, lineLedgerName)
			}
		} else {
			lGUID = ResolveUUID(dataSource, fmt.Sprintf("line-%d", i+1))
		}

		if lineLedgerName != "" {
			if _, err := db.Exec(ctx, `
				INSERT INTO tally.ledgers (company_id, ledger_guid, data_source, name, parent_group)
				VALUES ($1, $2, $3, $4, 'Suspense Accounts')
				ON CONFLICT (company_id, ledger_guid) DO NOTHING
			`, companyID, lGUID, dataSource, lineLedgerName); err != nil {
				return "", fmt.Errorf("failed to auto-create ledger %q: %w", lineLedgerName, err)
			}
		}

		dAmt, cond, parseErr := apd.NewFromString(line.Amount)
		if parseErr != nil || cond.Any() {
			return "", fmt.Errorf("invalid decimal amount %q (cond: %v) on line %d: %w", line.Amount, cond, i, parseErr)
		}

		lineRows[i] = []any{
			companyID, voucherGUID, i + 1, lGUID, line.LedgerName,
			dAmt.String(), line.IsDeemedPositive, line.Side, line.Narration,
		}
	}

	if len(lineRows) > 0 {
		// CRITICAL: All lines for a voucher MUST be inserted in a single multi-row INSERT statement.
		// PostgreSQL triggers on tally.voucher_lines are AFTER STATEMENT (not DEFERRED).
		// Splitting this into per-row Exec calls will trigger spurious "unbalanced voucher" exceptions.
		var sb strings.Builder
		sb.WriteString(`INSERT INTO tally.voucher_lines (company_id, voucher_guid, line_order, ledger_guid, ledger_name, amount, is_deemed_positive, side, narration) VALUES `)
		args := make([]any, 0, len(lineRows)*9)
		for i, row := range lineRows {
			if i > 0 {
				sb.WriteString(", ")
			}
			base := i * 9
			fmt.Fprintf(&sb, "($%d, $%d, $%d, $%d, $%d, $%d, $%d, $%d, $%d)", base+1, base+2, base+3, base+4, base+5, base+6, base+7, base+8, base+9)
			args = append(args, row...)
		}
		if _, err := db.Exec(ctx, sb.String(), args...); err != nil {
			return "", fmt.Errorf("failed to insert voucher line: %w", err)
		}
	}

	var billRows [][]any
	var ccRows [][]any
	for i, line := range v.Lines {
		lineOrder := i + 1
		for allocIdx, bill := range line.BillAllocations {
			bAmt, cond, parseErr := apd.NewFromString(bill.Amount)
			if parseErr != nil || cond.Any() {
				return "", fmt.Errorf("invalid decimal amount on bill allocation: %w", parseErr)
			}
			billRows = append(billRows, []any{
				companyID, voucherGUID, lineOrder, allocIdx + 1, bill.BillName, bill.BillType, bAmt.String(), bill.CreditPeriod,
			})
		}
		for _, cc := range line.CostCenters {
			ccAmt, cond, parseErr := apd.NewFromString(cc.Amount)
			if parseErr != nil || cond.Any() {
				return "", fmt.Errorf("invalid decimal amount on cost center: %w", parseErr)
			}
			ccRows = append(ccRows, []any{
				companyID, voucherGUID, lineOrder, cc.Name, cc.Category, ccAmt.String(),
			})
		}
	}

	if len(billRows) > 0 {
		for _, row := range billRows {
			_, err = db.Exec(ctx, `
				INSERT INTO tally.voucher_bill_allocations (
					company_id, voucher_guid, line_order, alloc_order, bill_name, bill_type, amount, credit_period
				) VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
			`, row...)
			if err != nil {
				return "", fmt.Errorf("failed to insert bill allocation: %w", err)
			}
		}
	}

	if len(ccRows) > 0 {
		for _, row := range ccRows {
			_, err = db.Exec(ctx, `
				INSERT INTO tally.voucher_cost_centers (
					company_id, voucher_guid, line_order, cc_name, cc_category, amount
				) VALUES ($1, $2, $3, $4, $5, $6)
			`, row...)
			if err != nil {
				return "", fmt.Errorf("failed to insert cost center: %w", err)
			}
		}
	}

	var invRows [][]any
	var batchRows [][]any
	for invIdx, item := range v.InventoryLines {
		invOrder := invIdx + 1
		itemGUID := ResolveUUID(dataSource, item.ItemGUID)
		bQty, condB, err := apd.NewFromString(item.BilledQty)
		if err != nil || condB.Any() {
			return "", fmt.Errorf("invalid billed_qty %q on inventory line %d: %w", item.BilledQty, invIdx, err)
		}
		aQty, condA, err := apd.NewFromString(item.ActualQty)
		if err != nil || condA.Any() {
			return "", fmt.Errorf("invalid actual_qty %q on inventory line %d: %w", item.ActualQty, invIdx, err)
		}
		amt, condAmt, err := apd.NewFromString(item.Amount)
		if err != nil || condAmt.Any() {
			return "", fmt.Errorf("invalid amount %q on inventory line %d: %w", item.Amount, invIdx, err)
		}

		var rateAmtVal *string
		if item.RateAmount != nil && strings.TrimSpace(*item.RateAmount) != "" {
			rateAmt, condRate, errRate := apd.NewFromString(*item.RateAmount)
			if errRate != nil || condRate.Any() {
				return "", fmt.Errorf("invalid rate_amount %q on inventory line %d: cond=%v err=%w", *item.RateAmount, invIdx, condRate, errRate)
			}
			s := rateAmt.String()
			rateAmtVal = &s
		}

		invRows = append(invRows, []any{
			companyID, voucherGUID, invOrder, itemGUID, item.StockItemName, bQty.String(), aQty.String(), rateAmtVal, item.RateUnit, amt.String(), item.IsDeemedPositive,
		})

		for batchIdx, batch := range item.BatchAllocations {
			batBQty, condBB, err := apd.NewFromString(batch.BilledQty)
			if err != nil || condBB.Any() {
				return "", fmt.Errorf("invalid billed_qty %q on batch allocation %d of inventory line %d: %w", batch.BilledQty, batchIdx, invIdx, err)
			}
			batAQty, condBA, err := apd.NewFromString(batch.ActualQty)
			if err != nil || condBA.Any() {
				return "", fmt.Errorf("invalid actual_qty %q on batch allocation %d of inventory line %d: %w", batch.ActualQty, batchIdx, invIdx, err)
			}
			batAmt, condBAmt, err := apd.NewFromString(batch.Amount)
			if err != nil || condBAmt.Any() {
				return "", fmt.Errorf("invalid amount %q on batch allocation %d of inventory line %d: %w", batch.Amount, batchIdx, invIdx, err)
			}
			batchRows = append(batchRows, []any{
				companyID, voucherGUID, invOrder, batch.BatchName, batch.MfgDate, batch.ExpiryDate, batAQty.String(), batBQty.String(), batAmt.String(), batch.GodownName,
			})
		}
	}

	if len(invRows) > 0 {
		for _, row := range invRows {
			_, err = db.Exec(ctx, `
				INSERT INTO tally.voucher_inventory_lines (
					company_id, voucher_guid, inventory_order, item_guid, stock_item_name, billed_qty, actual_qty, rate_amount, rate_unit, amount, is_deemed_positive
				) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)
			`, row...)
			if err != nil {
				return "", fmt.Errorf("failed to insert inventory line: %w", err)
			}
		}
	}

	if len(batchRows) > 0 {
		for _, row := range batchRows {
			_, err = db.Exec(ctx, `
				INSERT INTO tally.voucher_batch_allocations (
					company_id, voucher_guid, inventory_order, batch_name, mfg_date, expiry_date, actual_qty, billed_qty, amount, godown_name
				) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
			`, row...)
			if err != nil {
				return "", fmt.Errorf("failed to insert batch allocation: %w", err)
			}
		}
	}

	if !hadPrev {
		return "inserted", nil
	}
	return "updated", nil
}

func logAlteration(ctx context.Context, db DBTX, companyID uuid.UUID, voucherGUID uuid.UUID, alterBefore, alterAfter int64, field, oldVal, newVal string) error {
	_, err := db.Exec(ctx, `
		INSERT INTO tally.voucher_alteration_log (company_id, voucher_guid, alter_id_before, alter_id_after, field_changed, old_value, new_value)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
	`, companyID, voucherGUID, alterBefore, alterAfter, field, oldVal, newVal)
	return err
}

func ReconcileTombstones(ctx context.Context, db DBTX, companyID uuid.UUID, recordType string, fiscalYear string, liveGUIDs map[uuid.UUID]struct{}, runID int64) (int, error) {
	if recordType != "voucher" {
		fiscalYear = ""
	}
	if db == nil {
		return 0, nil
	}
	var selectQuery string
	switch recordType {
	case "voucher":
		selectQuery = `SELECT voucher_guid FROM tally.vouchers WHERE company_id = $1 AND fiscal_year = $2 AND NOT is_deleted`
	case "ledger":
		selectQuery = `SELECT ledger_guid FROM tally.ledgers WHERE company_id = $1 AND NOT is_deleted`
	case "stock_item":
		selectQuery = `SELECT item_guid FROM tally.stock_items WHERE company_id = $1 AND NOT is_deleted`
	case "group":
		selectQuery = `SELECT group_guid FROM tally.groups WHERE company_id = $1 AND NOT is_deleted`
	case "godown":
		selectQuery = `SELECT godown_guid FROM tally.godowns WHERE company_id = $1 AND NOT is_deleted`
	default:
		return 0, fmt.Errorf("unsupported record_type for tombstone reconciliation: %s", recordType)
	}

	var rows pgx.Rows
	var err error
	if recordType == "voucher" {
		rows, err = db.Query(ctx, selectQuery, companyID, fiscalYear)
	} else {
		rows, err = db.Query(ctx, selectQuery, companyID)
	}
	if err != nil {
		return 0, fmt.Errorf("failed to list active local %s records: %w", recordType, err)
	}
	defer rows.Close()

	var toTombstone []uuid.UUID
	for rows.Next() {
		var g uuid.UUID
		if err := rows.Scan(&g); err != nil {
			return 0, err
		}
		if _, exists := liveGUIDs[g]; !exists {
			toTombstone = append(toTombstone, g)
		}
	}
	if err := rows.Err(); err != nil {
		return 0, err
	}

	if len(toTombstone) == 0 {
		return 0, nil
	}

	var updateSQL string
	switch recordType {
	case "voucher":
		updateSQL = `UPDATE tally.vouchers SET is_deleted = true, pulled_at = now() WHERE company_id = $1 AND voucher_guid = ANY($2)`
	case "ledger":
		updateSQL = `UPDATE tally.ledgers SET is_deleted = true, deleted_at = now() WHERE company_id = $1 AND ledger_guid = ANY($2)`
	case "stock_item":
		updateSQL = `UPDATE tally.stock_items SET is_deleted = true, deleted_at = now() WHERE company_id = $1 AND item_guid = ANY($2)`
	case "group":
		updateSQL = `UPDATE tally.groups SET is_deleted = true, deleted_at = now() WHERE company_id = $1 AND group_guid = ANY($2)`
	case "godown":
		updateSQL = `UPDATE tally.godowns SET is_deleted = true, deleted_at = now() WHERE company_id = $1 AND godown_guid = ANY($2)`
	}

	if _, err := db.Exec(ctx, updateSQL, companyID, toTombstone); err != nil {
		return 0, fmt.Errorf("failed to bulk update tombstoned %s records: %w", recordType, err)
	}

	if runID <= 0 {
		var newRunID int64
		runToken := uuid.New().String()
		err := db.QueryRow(ctx, `
			INSERT INTO tally.sync_runs (run_token, company_id, run_type, started_at, finished_at, status)
			VALUES ($1, $2, 'tombstone', now(), now(), 'committed')
			RETURNING id
		`, runToken, companyID).Scan(&newRunID)
		if err == nil {
			runID = newRunID
		}
	}

	if recordType == "voucher" || recordType == "ledger" || recordType == "group" || recordType == "stock_item" {
		for _, g := range toTombstone {
			_, err = db.Exec(ctx, `
				INSERT INTO tally.tombstone_log (company_id, fiscal_year, record_type, record_guid, sync_run_id)
				VALUES ($1, $2, $3, $4, $5)
			`, companyID, fiscalYear, recordType, g, runID)
			if err != nil {
				return 0, fmt.Errorf("failed to insert tombstone log: %w", err)
			}
		}
	}

	return len(toTombstone), nil
}
