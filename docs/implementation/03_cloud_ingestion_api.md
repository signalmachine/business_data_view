# Phase 3: Cloud Ingestion API & Upsert Store

This phase establishes the cloud ingestion boundaries. The Cloud Application exposes HTTP endpoints to receive synchronized batches from authenticated connectors, validate their integrity, and commit them to PostgreSQL using native `pgx/v5` transactional boundaries.

---

## 1. Authentication & Security Middleware

The Ingestion API must **never** trust the `company_id` in incoming request payloads. The API key determines which tenant database boundary the connector has write-access to.

### 1.1 Ingestion Auth Middleware (Go / Native pgx/v5)
Create `/internal/auth/connector_auth.go` inside the server codebase:

```go
package auth

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type contextKey string
const companyIDKey contextKey = "company_id"

type KeyResolver interface {
	ResolveAPIKey(ctx context.Context, hash string) (uuid.UUID, error) // Returns company_id
}

func ConnectorAuthMiddleware(pool *pgxpool.Pool) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			apiKey := r.Header.Get("X-Connector-API-Key")
			if apiKey == "" {
				http.Error(w, "Unauthorized: missing API key", http.StatusUnauthorized)
				return
			}

			// Hash the input key to match stored hash (never store plain keys)
			hasher := sha256.New()
			hasher.Write([]byte(apiKey))
			hashedKey := hex.EncodeToString(hasher.Sum(nil))

			var companyID uuid.UUID
			err := pool.QueryRow(r.Context(), `
				SELECT company_id FROM tally.connector_credentials 
				WHERE hashed_key = $1 AND is_active = TRUE
			`, hashedKey).Scan(&companyID)

			if errors.Is(err, pgx.ErrNoRows) {
				http.Error(w, "Unauthorized: invalid API key", http.StatusUnauthorized)
				return
			} else if err != nil {
				http.Error(w, "Database error", http.StatusInternalServerError)
				return
			}

			// Inject companyID into request context using a type-safe key
			ctx := context.WithValue(r.Context(), companyIDKey, companyID)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}
```

---

## 2. Ingestion Handler & Validations

The server validates structural and double-entry invariants before executing any database writes.

### 2.1 Double-Entry Balance Check (Go APD)
Vouchers must balance to zero. We use `github.com/cockroachdb/apd` to prevent rounding errors.

```go
package store

import (
	"fmt"
	"strings"

	"business_data_view/internal/tallywire"
	"github.com/cockroachdb/apd"
)

// ValidateDoubleEntry checks that the sum of debits minus credits equals zero.
func ValidateDoubleEntry(entries []tallywire.LedgerLine) error {
	sum := apd.New(0, 0)
	ctx := apd.BaseContext.WithPrecision(34)

	for _, entry := range entries {
		amt, _, err := apd.NewFromString(entry.Amount)
		if err != nil {
			return fmt.Errorf("invalid decimal amount %s: %w", entry.Amount, err)
		}
		
		side := strings.ToLower(strings.TrimSpace(entry.Side))
		if side == "credit" {
			ctx.Sub(sum, sum, amt) // Subtract credits
		} else {
			ctx.Add(sum, sum, amt) // Add debits
		}
	}

	zero := apd.New(0, 0)
	if sum.Cmp(zero) != 0 {
		return fmt.Errorf("double-entry imbalance: ledger entries sum to %s, must balance to zero", sum.String())
	}
	return nil
}
```

### 2.2 Batch Voucher Ingestion HTTP Handler (Go / Native pgx/v5)
The HTTP handler receives JSON voucher batches, extracts `company_id` from context (injected by `ConnectorAuthMiddleware`), opens a transaction, sets RLS session state, validates double-entry balance, and calls `IngestVoucher`.

```go
func HandlePostVouchers(pool *pgxpool.Pool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		companyID, ok := ctx.Value(companyIDKey).(uuid.UUID)
		if !ok {
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}

		// Enforce request body size limit to prevent memory exhaustion
		r.Body = http.MaxBytesReader(w, r.Body, 32<<20) // 32MB max limit

		var payload struct {
			Vouchers []tallywire.VoucherEntry `json:"vouchers"`
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			http.Error(w, "Invalid JSON payload or limit exceeded", http.StatusBadRequest)
			return
		}

		tx, err := pool.Begin(ctx)
		if err != nil {
			http.Error(w, "Failed to start transaction", http.StatusInternalServerError)
			return
		}
		defer tx.Rollback(ctx)

		// Set PostgreSQL Row-Level Security (RLS) session variable safely within transaction block
		if _, err := tx.Exec(ctx, "SET LOCAL app.company_id = $1", companyID.String()); err != nil {
			http.Error(w, "Failed to set RLS context", http.StatusInternalServerError)
			return
		}

		// Initialize persistent sync_run record for observability
		var syncRunID int64
		runToken := uuid.New().String()
		err = tx.QueryRow(ctx, `
			INSERT INTO tally.sync_runs (run_token, company_id, run_type, started_at, status)
			VALUES ($1, $2, 'incremental', now(), 'running')
			RETURNING id
		`, runToken, companyID).Scan(&syncRunID)
		if err != nil {
			http.Error(w, "Failed to initialize sync run log", http.StatusInternalServerError)
			return
		}

		type rejectedItem struct {
			GUID   string `json:"guid"`
			Reason string `json:"reason"`
		}
		var rejected []rejectedItem
		results := make(map[string]int)
		var maxAlterID int64

		for i, v := range payload.Vouchers {
			identifier := v.TallyGUID
			if identifier == "" {
				identifier = v.ExternalID
			}

			if err := ValidateDoubleEntry(v.Lines); err != nil {
				rejected = append(rejected, rejectedItem{
					GUID:   identifier,
					Reason: fmt.Sprintf("double-entry imbalance: %v", err),
				})
				results["rejected"]++
				continue
			}

			// Execute each voucher inside an isolated pgx/v5 nested transaction (savepoint) to protect parent transaction state
			spTx, err := tx.Begin(ctx)
			if err != nil {
				http.Error(w, "Failed to create savepoint transaction", http.StatusInternalServerError)
				return
			}

			status, err := IngestVoucher(ctx, spTx, companyID, v)
			if err != nil {
				_ = spTx.Rollback(ctx)
				rejected = append(rejected, rejectedItem{
					GUID:   identifier,
					Reason: fmt.Sprintf("ingestion failure: %v", err),
				})
				results["rejected"]++
				continue
			}
			if err := spTx.Commit(ctx); err != nil {
				rejected = append(rejected, rejectedItem{
					GUID:   identifier,
					Reason: fmt.Sprintf("savepoint commit failure: %v", err),
				})
				results["rejected"]++
				continue
			}

			results[status]++
			if v.AlterID > maxAlterID {
				maxAlterID = v.AlterID
			}
		}

		// Advance high-water mark sync cursor if any Tally vouchers were processed in this batch
		if maxAlterID > 0 {
			if err := store.SetCursor(ctx, tx, companyID, "voucher", maxAlterID); err != nil {
				http.Error(w, fmt.Sprintf("Failed to update sync cursor: %v", err), http.StatusInternalServerError)
				return
			}
		}

		// Update sync_runs metadata prior to commit
		totalUpserted := results["inserted"] + results["updated"]
		totalSkipped := results["skipped"]
		_, err = tx.Exec(ctx, `
			UPDATE tally.sync_runs
			SET finished_at = now(), status = 'committed', rows_upserted = $1, rows_skipped = $2, alter_id_after = $3
			WHERE id = $4
		`, totalUpserted, totalSkipped, maxAlterID, syncRunID)
		if err != nil {
			http.Error(w, "Failed to update sync run status", http.StatusInternalServerError)
			return
		}

		if err := tx.Commit(ctx); err != nil {
			http.Error(w, "Failed to commit transaction", http.StatusInternalServerError)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{
			"status":   "success",
			"run_id":   syncRunID,
			"counts":   results,
			"rejected": rejected,
			"cursor":   maxAlterID,
		})
	}
}
```

---

## 3. PostgreSQL Transactional Upserts

To avoid check-then-act race conditions during concurrent sync cycles, voucher writes use single atomic `ON CONFLICT` upserts guarded by `AlterID`, followed by high-throughput `pgx.CopyFrom` bulk line writes.

### 3.1 Idempotent Voucher Store Implementation (Native pgx/v5)
Create `/internal/store/voucher.go` in the server codebase:

```go
package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"business_data_view/internal/tallywire"
	"github.com/cockroachdb/apd"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

type voucherSnapshot struct {
	AlterID     int64
	VchDate     time.Time
	Amount      string
	PartyLedger *string
}

// resolveUUID parses a string identifier as UUID, or derives a deterministic UUIDv5 for non-UUID external IDs (e.g. Stripe/Shopify IDs)
func resolveUUID(dataSource, rawID string) uuid.UUID {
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
	voucherGUID := resolveUUID(dataSource, rawID)

	var partyLedgerGUID *uuid.UUID
	if v.PartyLedgerGUID != "" {
		g := resolveUUID(dataSource, v.PartyLedgerGUID)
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

	// Atomic Multi-Source Upsert: ON CONFLICT prevents races and allows non-cursor (Stripe/Shopify) updates
	cmdTag, err := db.Exec(ctx, `
		INSERT INTO tally.vouchers (
			company_id, voucher_guid, data_source, alter_id, fiscal_year, voucher_number,
			voucher_type, vch_date, party_ledger, party_ledger_guid, amount, narration, is_optional, is_postdated, is_cancelled
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15)
		ON CONFLICT (company_id, voucher_guid) DO UPDATE
		SET data_source = EXCLUDED.data_source, alter_id = EXCLUDED.alter_id, fiscal_year = EXCLUDED.fiscal_year,
			voucher_number = EXCLUDED.voucher_number, voucher_type = EXCLUDED.voucher_type,
			vch_date = EXCLUDED.vch_date, party_ledger = EXCLUDED.party_ledger,
			party_ledger_guid = EXCLUDED.party_ledger_guid,
			amount = EXCLUDED.amount, narration = EXCLUDED.narration,
			is_optional = EXCLUDED.is_optional, is_postdated = EXCLUDED.is_postdated, is_cancelled = EXCLUDED.is_cancelled,
			pulled_at = now()
		WHERE (EXCLUDED.data_source = 'tally' AND EXCLUDED.alter_id > tally.vouchers.alter_id)
		   OR (EXCLUDED.data_source != 'tally')
	`, companyID, voucherGUID, dataSource, v.AlterID, v.FiscalYear, v.VoucherNumber,
		v.VoucherType, v.VchDate, v.PartyLedger, partyLedgerGUID, v.Amount, v.Narration, v.IsOptional, v.IsPostdated, v.IsCancelled)
	if err != nil {
		return "", fmt.Errorf("failed to upsert voucher: %w", err)
	}

	if cmdTag.RowsAffected() == 0 {
		return "skipped", nil // AlterID is not newer than currently stored
	}

	if hadPrev && prev.Amount != v.Amount {
		if err := logAlteration(ctx, db, companyID, voucherGUID, prev.AlterID, v.AlterID, "amount", prev.Amount, v.Amount); err != nil {
			return "", fmt.Errorf("failed to log voucher alteration: %w", err)
		}
	}

	// Delete existing lines and child allocations with strict error checking
	if _, err := db.Exec(ctx, `DELETE FROM tally.voucher_lines WHERE company_id = $1 AND voucher_guid = $2`, companyID, voucherGUID); err != nil {
		return "", fmt.Errorf("failed to delete existing voucher lines: %w", err)
	}
	if _, err := db.Exec(ctx, `DELETE FROM tally.voucher_inventory_lines WHERE company_id = $1 AND voucher_guid = $2`, companyID, voucherGUID); err != nil {
		return "", fmt.Errorf("failed to delete existing inventory lines: %w", err)
	}

	// 1. Ingest main ledger lines via CopyFrom
	lineRows := make([][]any, len(v.Lines))
	for i, line := range v.Lines {
		lGUID := resolveUUID(dataSource, line.LedgerGUID)
		dAmt, _, parseErr := apd.NewFromString(line.Amount)
		if parseErr != nil {
			return "", fmt.Errorf("invalid decimal amount %q on line %d: %w", line.Amount, i, parseErr)
		}

		lineRows[i] = []any{
			companyID, voucherGUID, i + 1, lGUID, line.LedgerName,
			dAmt, line.IsDeemedPositive, line.Side, line.Narration,
		}
	}

	_, err = db.CopyFrom(
		ctx,
		pgx.Identifier{"tally", "voucher_lines"},
		[]string{"company_id", "voucher_guid", "line_order", "ledger_guid", "ledger_name", "amount", "is_deemed_positive", "side", "narration"},
		pgx.CopyFromRows(lineRows),
	)
	if err != nil {
		return "", fmt.Errorf("failed to copy voucher lines: %w", err)
	}

	// 2. Ingest child bill allocations and cost centers via high-throughput CopyFrom bulk streams
	var billRows [][]any
	var ccRows [][]any
	for i, line := range v.Lines {
		lineOrder := i + 1
		for allocIdx, bill := range line.BillAllocations {
			bAmt, _, parseErr := apd.NewFromString(bill.Amount)
			if parseErr != nil {
				return "", fmt.Errorf("invalid decimal amount on bill allocation: %w", parseErr)
			}
			billRows = append(billRows, []any{
				companyID, voucherGUID, lineOrder, allocIdx + 1, bill.BillName, bill.BillType, bAmt, bill.CreditPeriod,
			})
		}
		for _, cc := range line.CostCenters {
			ccAmt, _, parseErr := apd.NewFromString(cc.Amount)
			if parseErr != nil {
				return "", fmt.Errorf("invalid decimal amount on cost center: %w", parseErr)
			}
			ccRows = append(ccRows, []any{
				companyID, voucherGUID, lineOrder, cc.Name, cc.Category, ccAmt,
			})
		}
	}

	if len(billRows) > 0 {
		_, err = db.CopyFrom(
			ctx,
			pgx.Identifier{"tally", "voucher_bill_allocations"},
			[]string{"company_id", "voucher_guid", "line_order", "alloc_order", "bill_name", "bill_type", "amount", "credit_period"},
			pgx.CopyFromRows(billRows),
		)
		if err != nil {
			return "", fmt.Errorf("failed to copy bill allocations: %w", err)
		}
	}

	if len(ccRows) > 0 {
		_, err = db.CopyFrom(
			ctx,
			pgx.Identifier{"tally", "voucher_cost_centers"},
			[]string{"company_id", "voucher_guid", "line_order", "cc_name", "cc_category", "amount"},
			pgx.CopyFromRows(ccRows),
		)
		if err != nil {
			return "", fmt.Errorf("failed to copy cost centers: %w", err)
		}
	}

	// 3. Ingest inventory lines & batch allocations via bulk streams
	var invRows [][]any
	var batchRows [][]any
	for invIdx, item := range v.InventoryLines {
		invOrder := invIdx + 1
		itemGUID := resolveUUID(dataSource, item.ItemGUID)
		bQty, _, _ := apd.NewFromString(item.BilledQty)
		aQty, _, _ := apd.NewFromString(item.ActualQty)
		amt, _, _ := apd.NewFromString(item.Amount)

		invRows = append(invRows, []any{
			companyID, voucherGUID, invOrder, itemGUID, item.StockItemName, bQty, aQty, item.RateAmount, item.RateUnit, amt, item.IsDeemedPositive,
		})

		for _, batch := range item.BatchAllocations {
			batBQty, _, _ := apd.NewFromString(batch.BilledQty)
			batAQty, _, _ := apd.NewFromString(batch.ActualQty)
			batAmt, _, _ := apd.NewFromString(batch.Amount)
			batchRows = append(batchRows, []any{
				companyID, voucherGUID, invOrder, batch.BatchName, batch.MfgDate, batch.ExpiryDate, batAQty, batBQty, batAmt, batch.GodownName,
			})
		}
	}

	if len(invRows) > 0 {
		_, err = db.CopyFrom(
			ctx,
			pgx.Identifier{"tally", "voucher_inventory_lines"},
			[]string{"company_id", "voucher_guid", "inventory_order", "item_guid", "stock_item_name", "billed_qty", "actual_qty", "rate_amount", "rate_unit", "amount", "is_deemed_positive"},
			pgx.CopyFromRows(invRows),
		)
		if err != nil {
			return "", fmt.Errorf("failed to copy inventory lines: %w", err)
		}
	}

	if len(batchRows) > 0 {
		_, err = db.CopyFrom(
			ctx,
			pgx.Identifier{"tally", "voucher_batch_allocations"},
			[]string{"company_id", "voucher_guid", "inventory_order", "batch_name", "mfg_date", "expiry_date", "actual_qty", "billed_qty", "amount", "godown_name"},
			pgx.CopyFromRows(batchRows),
		)
		if err != nil {
			return "", fmt.Errorf("failed to copy batch allocations: %w", err)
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
```

### 3.2 Master Data & Company Store Implementation (Native pgx/v5)
Master records (Ledgers, Stock Items, Companies) maintain independent `alter_id` cursors and are ingested atomically using `ON CONFLICT` guards.

Create `/internal/store/ledger.go`:
```go
package store

import (
	"context"
	"fmt"

	"business_data_view/internal/tallywire"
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
	ledgerGUID := resolveUUID(dataSource, rawID)

	_, err := db.Exec(ctx, `
		INSERT INTO tally.ledgers (
			company_id, ledger_guid, data_source, alter_id, name, parent_group,
			tax_subtype, opening_balance, is_billwise, gstin, pan, state, address, phone
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14)
		ON CONFLICT (company_id, ledger_guid) DO UPDATE
		SET data_source = EXCLUDED.data_source, name = EXCLUDED.name, parent_group = EXCLUDED.parent_group,
			tax_subtype = EXCLUDED.tax_subtype, alter_id = EXCLUDED.alter_id,
			opening_balance = EXCLUDED.opening_balance, is_billwise = EXCLUDED.is_billwise,
			gstin = EXCLUDED.gstin, pan = EXCLUDED.pan, state = EXCLUDED.state,
			address = EXCLUDED.address, phone = EXCLUDED.phone,
			is_deleted = FALSE, deleted_at = NULL
		WHERE (EXCLUDED.data_source = 'tally' AND EXCLUDED.alter_id > tally.ledgers.alter_id)
		   OR (EXCLUDED.data_source != 'tally')
	`, companyID, ledgerGUID, dataSource, l.AlterID, l.Name, l.ParentGroup,
		l.TaxSubtype, l.OpeningBalance, l.IsBillwise, l.GSTIN, l.PAN, l.State, l.Address, l.Phone)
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
	itemGUID := resolveUUID(dataSource, rawID)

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
		WHERE (EXCLUDED.data_source = 'tally' AND EXCLUDED.alter_id > tally.stock_items.alter_id)
		   OR (EXCLUDED.data_source != 'tally')
	`, companyID, itemGUID, s.AlterID, s.Name, s.ParentGroup, s.BaseUnits, s.OpeningBalance, s.OpeningValue)
	return err
}
```

Create `/internal/store/company.go`:
```go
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
		INSERT INTO tally.companies (display_name, tally_guid, owner_user_id, last_seen_in_tally)
		VALUES ($1, $2, $3, now())
		ON CONFLICT (tally_guid) DO UPDATE
		SET display_name = EXCLUDED.display_name, last_seen_in_tally = now()
		RETURNING company_id
	`, c.DisplayName, c.TallyGUID, c.OwnerUserID).Scan(&companyID)
	if err != nil {
		return uuid.Nil, fmt.Errorf("failed to upsert company: %w", err)
	}
	return companyID, nil
}
```

---

## 4. Tombstone Deletion Reconciliation

Because incremental AlterID sweeps only pull modified/new vouchers, deleted records in Tally Prime will not appear in incremental streams. The server provides a full-sweep tombstone reconciliation pass run per fiscal year:

```go
func ReconcileTombstones(ctx context.Context, db DBTX, companyID uuid.UUID, recordType string, fiscalYear string,
	liveGUIDs map[uuid.UUID]struct{}, runID int64) (int, error) {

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
	}

	if _, err := db.Exec(ctx, updateSQL, companyID, toTombstone); err != nil {
		return 0, fmt.Errorf("failed to bulk update tombstoned %s records: %w", recordType, err)
	}

	logRows := make([][]any, len(toTombstone))
	for i, g := range toTombstone {
		logRows[i] = []any{companyID, fiscalYear, recordType, g, runID}
	}

	_, err = db.CopyFrom(
		ctx,
		pgx.Identifier{"tally", "tombstone_log"},
		[]string{"company_id", "fiscal_year", "record_type", "record_guid", "sync_run_id"},
		pgx.CopyFromRows(logRows),
	)
	if err != nil {
		return 0, fmt.Errorf("failed to bulk insert tombstone logs: %w", err)
	}

	return len(toTombstone), nil
}
```

---

### 4.1 Tenant-Scoped Transaction Helper (Go / Native pgx/v5)
Create `/internal/store/tenant.go`:
```go
package store

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// WithTenantTx opens a transaction, executes SET LOCAL app.company_id = ..., and runs fn safely.
func WithTenantTx(ctx context.Context, pool *pgxpool.Pool, companyID uuid.UUID, fn func(pgx.Tx) error) error {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	if _, err := tx.Exec(ctx, "SET LOCAL app.company_id = $1", companyID.String()); err != nil {
		return err
	}

	if err := fn(tx); err != nil {
		return err
	}

	return tx.Commit(ctx)
}
```

---

## 5. Sync Status Handshake Endpoint

Exposes a fast query to feed the connector the local cursors (`last_alter_id`) per record type stored in Postgres, enabling incremental extraction. Wraps execution in `WithTenantTx` so RLS is correctly enforced under `app_user`.

```go
func HandleGetSyncStatus(pool *pgxpool.Pool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		companyID := r.Context().Value(companyIDKey).(uuid.UUID)
		recordType := r.URL.Query().Get("record_type")
		if recordType == "" {
			recordType = "voucher"
		}

		var lastAlterID int64
		err := store.WithTenantTx(r.Context(), pool, companyID, func(tx pgx.Tx) error {
			err := tx.QueryRow(r.Context(), `
				SELECT last_alter_id 
				FROM tally.sync_cursors 
				WHERE company_id = $1 AND record_type = $2
			`, companyID, recordType).Scan(&lastAlterID)

			if errors.Is(err, pgx.ErrNoRows) {
				lastAlterID = 0
				return nil
			}
			return err
		})

		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{
			"company_id":    companyID,
			"record_type":   recordType,
			"last_alter_id": lastAlterID,
		})
	}
}
```

---

## 6. Verification Plan

1. **Auth Rejection Test:** Submit a dummy voucher payload with an invalid `X-Connector-API-Key`. Verify that the endpoint returns `401 Unauthorized` and does not query database tables.
2. **Double-Entry Constraint Test:** POST a voucher batch where one voucher has unbalanced debits/credits (e.g., total = +5.00). Verify that the server returns `200 OK` but includes this specific voucher in the `rejected` array list with `reason: "double-entry imbalance"`.
3. **Multi-Tenant Separation Test:** Insert two separate companies (Company A and Company B). Authenticate using Company A's key but POST a voucher containing Company B's UUID. Verify that the server routes and writes the voucher to Company A's namespace.
4. **Tombstone Reconciliation Test:** Insert 10 vouchers for FY2025. Run `ReconcileTombstones` passing only 8 GUIDs in `liveGUIDs`. Verify that the 2 missing vouchers are marked `is_deleted = true` and 2 entries are written to `tally.tombstone_log`.
