// workflow: master-sync, voucher-ingestion, company-discovery, tombstone-sweep
package handler

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"time"

	"business_data_view/internal/auth"
	"business_data_view/internal/store"
	"business_data_view/internal/tallywire"
	"business_data_view/internal/tallyxml"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func PostVouchers(pool *pgxpool.Pool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		companyID, ok := ctx.Value(auth.CompanyIDKey).(uuid.UUID)
		if !ok {
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}

		r.Body = http.MaxBytesReader(w, r.Body, 32<<20)

		var payload struct {
			Vouchers []tallywire.VoucherEntry `json:"vouchers"`
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			http.Error(w, "Invalid payload", http.StatusBadRequest)
			return
		}

		if pool == nil {
			http.Error(w, "Internal server error", http.StatusInternalServerError)
			return
		}

		runToken := uuid.New().String()
		var syncRunID int64
		err := pool.QueryRow(ctx, `
			INSERT INTO tally.sync_runs (run_token, company_id, run_type, started_at, status)
			VALUES ($1, $2, 'incremental', now(), 'running')
			RETURNING id
		`, runToken, companyID).Scan(&syncRunID)
		if err != nil {
			log.Printf("[Sync Run Log Error]: %v", err)
			http.Error(w, "Failed to initialize sync run log", http.StatusInternalServerError)
			return
		}

		failSyncRun := func(errDetail string) {
			_, _ = pool.Exec(ctx, `UPDATE tally.sync_runs SET finished_at = now(), status = 'failed', error_detail = $1 WHERE id = $2`, errDetail, syncRunID)
		}

		tx, err := pool.Begin(ctx)
		if err != nil {
			log.Printf("[Post Vouchers Error]: %v", err)
			failSyncRun(err.Error())
			http.Error(w, "Internal server error", http.StatusInternalServerError)
			return
		}
		defer tx.Rollback(ctx)

		if _, err := tx.Exec(ctx, "SELECT set_config('app.company_id', $1, true)", companyID.String()); err != nil {
			log.Printf("[Tenant Tx Error]: %v", err)
			failSyncRun(err.Error())
			http.Error(w, "Internal server error", http.StatusInternalServerError)
			return
		}

		type rejectedItem struct {
			GUID   string `json:"guid"`
			Reason string `json:"reason"`
		}
		var rejected []rejectedItem
		results := make(map[string]int)
		var maxAlterID int64

		for _, v := range payload.Vouchers {
			identifier := v.TallyGUID
			if identifier == "" {
				identifier = v.ExternalID
			}

			if !v.IsCancelled {
				if err := store.ValidateDoubleEntry(v.Lines); err != nil {
					rejected = append(rejected, rejectedItem{
						GUID:   identifier,
						Reason: "double-entry imbalance",
					})
					results["rejected"]++
					continue
				}
			}

			spTx, err := tx.Begin(ctx)
			if err != nil {
				log.Printf("[Savepoint Error]: %v", err)
				failSyncRun(err.Error())
				http.Error(w, "Internal server error", http.StatusInternalServerError)
				return
			}

			status, err := store.IngestVoucher(ctx, spTx, companyID, v)
			if err != nil {
				_ = spTx.Rollback(ctx)
				log.Printf("[Voucher Ingest Error] GUID %s: %v", identifier, err)
				rejected = append(rejected, rejectedItem{
					GUID:   identifier,
					Reason: "ingestion failure",
				})
				results["rejected"]++
				continue
			}
			if err := spTx.Commit(ctx); err != nil {
				log.Printf("[Savepoint Commit Error] GUID %s: %v", identifier, err)
				rejected = append(rejected, rejectedItem{
					GUID:   identifier,
					Reason: "savepoint commit failure",
				})
				results["rejected"]++
				continue
			}

			results[status]++
			if v.AlterID > maxAlterID {
				maxAlterID = v.AlterID
			}
		}

		if maxAlterID > 0 {
			if err := store.SetCursor(ctx, tx, companyID, "voucher", maxAlterID); err != nil {
				log.Printf("[Set Cursor Error]: %v", err)
				failSyncRun(err.Error())
				http.Error(w, "Failed to update sync cursor", http.StatusInternalServerError)
				return
			}
		}

		totalUpserted := results["inserted"] + results["updated"]
		totalSkipped := results["skipped"]
		if err := tx.Commit(ctx); err != nil {
			log.Printf("[Tx Commit Error]: %v", err)
			failSyncRun(err.Error())
			http.Error(w, "Internal server error", http.StatusInternalServerError)
			return
		}

		_, err = pool.Exec(ctx, `
			UPDATE tally.sync_runs
			SET finished_at = now(), status = 'committed', rows_upserted = $1, rows_skipped = $2, alter_id_after = $3
			WHERE id = $4
		`, totalUpserted, totalSkipped, maxAlterID, syncRunID)
		if err != nil {
			log.Printf("[Sync Run Status Error]: %v", err)
		}

		updateCompanyLastSyncedAt(ctx, pool, companyID)

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{
			"status":   "success",
			"run_id":   syncRunID,
			"results":  results,
			"rejected": rejected,
			"cursor":   maxAlterID,
		})
	}
}

func PostLedgers(pool *pgxpool.Pool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		companyID, ok := ctx.Value(auth.CompanyIDKey).(uuid.UUID)
		if !ok {
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}

		r.Body = http.MaxBytesReader(w, r.Body, 8<<20)

		var payload struct {
			Ledgers []tallywire.LedgerEntry `json:"ledgers"`
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			http.Error(w, "Invalid payload", http.StatusBadRequest)
			return
		}

		if pool == nil {
			http.Error(w, "Internal server error", http.StatusInternalServerError)
			return
		}

		tx, err := pool.Begin(ctx)
		if err != nil {
			log.Printf("[Post Ledgers Error]: %v", err)
			http.Error(w, "Internal server error", http.StatusInternalServerError)
			return
		}
		defer tx.Rollback(ctx)

		if _, err := tx.Exec(ctx, "SELECT set_config('app.company_id', $1, true)", companyID.String()); err != nil {
			log.Printf("[Tenant Tx Error]: %v", err)
			http.Error(w, "Internal server error", http.StatusInternalServerError)
			return
		}

		type rejectedItem struct {
			Name   string `json:"name"`
			Reason string `json:"reason"`
		}
		var rejected []rejectedItem
		results := make(map[string]int)
		var maxAlterID int64

		for _, l := range payload.Ledgers {
			spTx, err := tx.Begin(ctx)
			if err != nil {
				log.Printf("[Savepoint Error]: %v", err)
				http.Error(w, "Internal server error", http.StatusInternalServerError)
				return
			}

			if err := store.IngestLedger(ctx, spTx, companyID, l); err != nil {
				_ = spTx.Rollback(ctx)
				log.Printf("[Ledger Ingest Error] %q: %v", l.Name, err)
				rejected = append(rejected, rejectedItem{Name: l.Name, Reason: err.Error()})
				results["rejected"]++
				continue
			}
			if err := spTx.Commit(ctx); err != nil {
				log.Printf("[Savepoint Commit Error] %q: %v", l.Name, err)
				rejected = append(rejected, rejectedItem{Name: l.Name, Reason: "savepoint commit failure"})
				results["rejected"]++
				continue
			}

			results["upserted"]++
			if l.AlterID > maxAlterID {
				maxAlterID = l.AlterID
			}
		}

		if maxAlterID > 0 {
			if err := store.SetCursor(ctx, tx, companyID, "ledger", maxAlterID); err != nil {
				log.Printf("[Set Cursor Error]: %v", err)
				http.Error(w, "Failed to update sync cursor", http.StatusInternalServerError)
				return
			}
		}

		if err := tx.Commit(ctx); err != nil {
			log.Printf("[Tx Commit Error]: %v", err)
			http.Error(w, "Internal server error", http.StatusInternalServerError)
			return
		}

		recordMasterSyncRun(ctx, pool, companyID, len(payload.Ledgers), maxAlterID)
		updateCompanyLastSyncedAt(ctx, pool, companyID)

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{
			"status":   "success",
			"results":  results,
			"rejected": rejected,
			"cursor":   maxAlterID,
		})
	}
}

func PostStockItems(pool *pgxpool.Pool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		companyID, ok := ctx.Value(auth.CompanyIDKey).(uuid.UUID)
		if !ok {
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}

		r.Body = http.MaxBytesReader(w, r.Body, 8<<20)

		var payload struct {
			StockItems []tallywire.StockItemEntry `json:"stock_items"`
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			http.Error(w, "Invalid payload", http.StatusBadRequest)
			return
		}

		if pool == nil {
			http.Error(w, "Internal server error", http.StatusInternalServerError)
			return
		}

		tx, err := pool.Begin(ctx)
		if err != nil {
			log.Printf("[Post Stock Items Error]: %v", err)
			http.Error(w, "Internal server error", http.StatusInternalServerError)
			return
		}
		defer tx.Rollback(ctx)

		if _, err := tx.Exec(ctx, "SELECT set_config('app.company_id', $1, true)", companyID.String()); err != nil {
			log.Printf("[Tenant Tx Error]: %v", err)
			http.Error(w, "Internal server error", http.StatusInternalServerError)
			return
		}

		type rejectedItem struct {
			Name   string `json:"name"`
			Reason string `json:"reason"`
		}
		var rejected []rejectedItem
		results := make(map[string]int)
		var maxAlterID int64

		for _, s := range payload.StockItems {
			spTx, err := tx.Begin(ctx)
			if err != nil {
				log.Printf("[Savepoint Error]: %v", err)
				http.Error(w, "Internal server error", http.StatusInternalServerError)
				return
			}

			if err := store.IngestStockItem(ctx, spTx, companyID, s); err != nil {
				_ = spTx.Rollback(ctx)
				log.Printf("[Stock Item Ingest Error] %q: %v", s.Name, err)
				rejected = append(rejected, rejectedItem{Name: s.Name, Reason: err.Error()})
				results["rejected"]++
				continue
			}
			if err := spTx.Commit(ctx); err != nil {
				log.Printf("[Savepoint Commit Error] %q: %v", s.Name, err)
				rejected = append(rejected, rejectedItem{Name: s.Name, Reason: "savepoint commit failure"})
				results["rejected"]++
				continue
			}

			results["upserted"]++
			if s.AlterID > maxAlterID {
				maxAlterID = s.AlterID
			}
		}

		if maxAlterID > 0 {
			if err := store.SetCursor(ctx, tx, companyID, "stock_item", maxAlterID); err != nil {
				log.Printf("[Set Cursor Error]: %v", err)
				http.Error(w, "Failed to update sync cursor", http.StatusInternalServerError)
				return
			}
		}

		if err := tx.Commit(ctx); err != nil {
			log.Printf("[Tx Commit Error]: %v", err)
			http.Error(w, "Internal server error", http.StatusInternalServerError)
			return
		}

		recordMasterSyncRun(ctx, pool, companyID, len(payload.StockItems), maxAlterID)
		updateCompanyLastSyncedAt(ctx, pool, companyID)

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{
			"status":   "success",
			"results":  results,
			"rejected": rejected,
			"cursor":   maxAlterID,
		})
	}
}

func PostGroups(pool *pgxpool.Pool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		companyID, ok := ctx.Value(auth.CompanyIDKey).(uuid.UUID)
		if !ok {
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}

		r.Body = http.MaxBytesReader(w, r.Body, 8<<20)

		var payload struct {
			Groups []tallywire.GroupEntry `json:"groups"`
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			http.Error(w, "Invalid payload", http.StatusBadRequest)
			return
		}

		if pool == nil {
			http.Error(w, "Internal server error", http.StatusInternalServerError)
			return
		}

		tx, err := pool.Begin(ctx)
		if err != nil {
			log.Printf("[Post Groups Error]: %v", err)
			http.Error(w, "Internal server error", http.StatusInternalServerError)
			return
		}
		defer tx.Rollback(ctx)

		if _, err := tx.Exec(ctx, "SELECT set_config('app.company_id', $1, true)", companyID.String()); err != nil {
			log.Printf("[Tenant Tx Error]: %v", err)
			http.Error(w, "Internal server error", http.StatusInternalServerError)
			return
		}

		type rejectedItem struct {
			Name   string `json:"name"`
			Reason string `json:"reason"`
		}
		var rejected []rejectedItem
		results := make(map[string]int)
		var maxAlterID int64

		for _, g := range payload.Groups {
			spTx, err := tx.Begin(ctx)
			if err != nil {
				log.Printf("[Savepoint Error]: %v", err)
				http.Error(w, "Internal server error", http.StatusInternalServerError)
				return
			}

			if err := store.IngestGroup(ctx, spTx, companyID, g); err != nil {
				_ = spTx.Rollback(ctx)
				log.Printf("[Group Ingest Error] %q: %v", g.Name, err)
				rejected = append(rejected, rejectedItem{Name: g.Name, Reason: err.Error()})
				results["rejected"]++
				continue
			}
			if err := spTx.Commit(ctx); err != nil {
				log.Printf("[Savepoint Commit Error] %q: %v", g.Name, err)
				rejected = append(rejected, rejectedItem{Name: g.Name, Reason: "savepoint commit failure"})
				results["rejected"]++
				continue
			}

			results["upserted"]++
			if g.AlterID > maxAlterID {
				maxAlterID = g.AlterID
			}
		}

		if maxAlterID > 0 {
			if err := store.SetCursor(ctx, tx, companyID, "group", maxAlterID); err != nil {
				log.Printf("[Set Cursor Error]: %v", err)
				http.Error(w, "Failed to update sync cursor", http.StatusInternalServerError)
				return
			}
		}

		if err := tx.Commit(ctx); err != nil {
			log.Printf("[Tx Commit Error]: %v", err)
			http.Error(w, "Internal server error", http.StatusInternalServerError)
			return
		}

		recordMasterSyncRun(ctx, pool, companyID, len(payload.Groups), maxAlterID)
		updateCompanyLastSyncedAt(ctx, pool, companyID)

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{
			"status":   "success",
			"results":  results,
			"rejected": rejected,
			"cursor":   maxAlterID,
		})
	}
}

func PostGodowns(pool *pgxpool.Pool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		companyID, ok := ctx.Value(auth.CompanyIDKey).(uuid.UUID)
		if !ok {
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}

		r.Body = http.MaxBytesReader(w, r.Body, 8<<20)

		var payload struct {
			Godowns []tallywire.GodownEntry `json:"godowns"`
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			http.Error(w, "Invalid payload", http.StatusBadRequest)
			return
		}

		if pool == nil {
			http.Error(w, "Internal server error", http.StatusInternalServerError)
			return
		}

		tx, err := pool.Begin(ctx)
		if err != nil {
			log.Printf("[Post Godowns Error]: %v", err)
			http.Error(w, "Internal server error", http.StatusInternalServerError)
			return
		}
		defer tx.Rollback(ctx)

		if _, err := tx.Exec(ctx, "SELECT set_config('app.company_id', $1, true)", companyID.String()); err != nil {
			log.Printf("[Tenant Tx Error]: %v", err)
			http.Error(w, "Internal server error", http.StatusInternalServerError)
			return
		}

		type rejectedItem struct {
			Name   string `json:"name"`
			Reason string `json:"reason"`
		}
		var rejected []rejectedItem
		results := make(map[string]int)
		var maxAlterID int64

		for _, g := range payload.Godowns {
			spTx, err := tx.Begin(ctx)
			if err != nil {
				log.Printf("[Savepoint Error]: %v", err)
				http.Error(w, "Internal server error", http.StatusInternalServerError)
				return
			}

			if err := store.IngestGodown(ctx, spTx, companyID, g); err != nil {
				_ = spTx.Rollback(ctx)
				log.Printf("[Godown Ingest Error] %q: %v", g.Name, err)
				rejected = append(rejected, rejectedItem{Name: g.Name, Reason: err.Error()})
				results["rejected"]++
				continue
			}
			if err := spTx.Commit(ctx); err != nil {
				log.Printf("[Savepoint Commit Error] %q: %v", g.Name, err)
				rejected = append(rejected, rejectedItem{Name: g.Name, Reason: "savepoint commit failure"})
				results["rejected"]++
				continue
			}

			results["upserted"]++
			if g.AlterID > maxAlterID {
				maxAlterID = g.AlterID
			}
		}

		if maxAlterID > 0 {
			if err := store.SetCursor(ctx, tx, companyID, "godown", maxAlterID); err != nil {
				log.Printf("[Set Cursor Error]: %v", err)
				http.Error(w, "Failed to update sync cursor", http.StatusInternalServerError)
				return
			}
		}

		if err := tx.Commit(ctx); err != nil {
			log.Printf("[Tx Commit Error]: %v", err)
			http.Error(w, "Internal server error", http.StatusInternalServerError)
			return
		}

		recordMasterSyncRun(ctx, pool, companyID, len(payload.Godowns), maxAlterID)
		updateCompanyLastSyncedAt(ctx, pool, companyID)

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{
			"status":   "success",
			"results":  results,
			"rejected": rejected,
			"cursor":   maxAlterID,
		})
	}
}

func recordMasterSyncRun(ctx context.Context, pool *pgxpool.Pool, companyID uuid.UUID, recordCount int, maxAlterID int64) {
	if pool == nil {
		return
	}
	runToken := uuid.New().String()
	_, _ = pool.Exec(ctx, `
		INSERT INTO tally.sync_runs (run_token, company_id, run_type, started_at, finished_at, status, rows_upserted, alter_id_after)
		VALUES ($1, $2, 'master', now(), now(), 'committed', $3, $4)
	`, runToken, companyID, recordCount, maxAlterID)
}

func PostCompanies(pool *pgxpool.Pool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		tenantCompanyID, ok := ctx.Value(auth.CompanyIDKey).(uuid.UUID)
		if !ok {
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}

		r.Body = http.MaxBytesReader(w, r.Body, 8<<20)

		var payload struct {
			Companies []tallywire.CompanyEntry `json:"companies"`
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			http.Error(w, "Invalid payload", http.StatusBadRequest)
			return
		}

		if pool == nil {
			http.Error(w, "Internal server error", http.StatusInternalServerError)
			return
		}

		var ownerUserID uuid.UUID
		userID, _ := ctx.Value(auth.UserIDKey).(uuid.UUID)

		if tenantCompanyID != uuid.Nil {
			err := pool.QueryRow(ctx, `SELECT owner_user_id FROM tally.companies WHERE company_id = $1`, tenantCompanyID).Scan(&ownerUserID)
			if err != nil && !errors.Is(err, pgx.ErrNoRows) {
				log.Printf("[Post Companies Error] resolving owner_user_id: %v", err)
				http.Error(w, "Internal server error", http.StatusInternalServerError)
				return
			}
		}
		if ownerUserID == uuid.Nil && userID != uuid.Nil {
			ownerUserID = userID
		}

		if ownerUserID == uuid.Nil {
			http.Error(w, "Unauthorized: failed to resolve tenant owner for company", http.StatusUnauthorized)
			return
		}

		tx, err := pool.Begin(ctx)
		if err != nil {
			log.Printf("[Post Companies Error]: %v", err)
			http.Error(w, "Internal server error", http.StatusInternalServerError)
			return
		}
		defer tx.Rollback(ctx)

		var openGUIDs []string
		for _, c := range payload.Companies {
			if c.TallyGUID == "" {
				continue
			}
			params := store.DiscoveredCompanyParams{
				TallyGUID:     c.TallyGUID,
				DisplayName:   c.DisplayName,
				CompanyNumber: c.CompanyNumber,
				GSTIN:         c.GSTIN,
				PAN:           c.PAN,
				OwnerUserID:   ownerUserID,
			}
			discoveredID, err := store.IngestDiscoveredCompany(ctx, tx, params)
			if err != nil {
				log.Printf("[Ingest Discovered Company Error] %s: %v", c.DisplayName, err)
				http.Error(w, "Internal server error", http.StatusInternalServerError)
				return
			}
			if c.CurrentlyOpen {
				_, err := tx.Exec(ctx, `UPDATE tally.connector_credentials SET company_id = $1 WHERE (company_id IS NULL OR company_id = $2) AND user_id = $3`, discoveredID, tenantCompanyID, ownerUserID)
				if err != nil {
					log.Printf("[Post Companies Error] updating credential company_id: %v", err)
					http.Error(w, "Internal server error", http.StatusInternalServerError)
					return
				}
				auth.ClearKeyCache()
				openGUIDs = append(openGUIDs, c.TallyGUID)
			}
		}

		if err := store.ReconcileCompanyOpenStatus(ctx, tx, ownerUserID, openGUIDs); err != nil {
			log.Printf("[Reconcile Company Open Status Error]: %v", err)
			http.Error(w, "Internal server error", http.StatusInternalServerError)
			return
		}

		if err := tx.Commit(ctx); err != nil {
			log.Printf("[Post Companies Commit Error]: %v", err)
			http.Error(w, "Internal server error", http.StatusInternalServerError)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"status": "success", "count": len(payload.Companies)})
	}
}

func PostTombstones(pool *pgxpool.Pool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		companyID, ok := ctx.Value(auth.CompanyIDKey).(uuid.UUID)
		if !ok {
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}

		r.Body = http.MaxBytesReader(w, r.Body, 8<<20)

		var payload struct {
			RecordType  string   `json:"record_type"`
			FiscalYear  string   `json:"fiscal_year"`
			ActiveGUIDs []string `json:"active_guids"`
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			http.Error(w, "Invalid payload or size limit exceeded", http.StatusBadRequest)
			return
		}

		if pool == nil {
			http.Error(w, "Internal server error", http.StatusInternalServerError)
			return
		}

		if payload.RecordType == "" {
			payload.RecordType = "voucher"
		}
		if payload.RecordType == "voucher" {
			if payload.FiscalYear == "" {
				fy, err := tallyxml.DeriveIndiaFiscalYear(time.Now().Format("2006-01-02"))
				if err != nil {
					payload.FiscalYear = "FY2027"
				} else {
					payload.FiscalYear = fy
				}
			}
		} else {
			payload.FiscalYear = ""
		}

		liveGUIDs := make(map[uuid.UUID]struct{}, len(payload.ActiveGUIDs))
		for _, rawG := range payload.ActiveGUIDs {
			g := store.ResolveUUID("tally", rawG)
			liveGUIDs[g] = struct{}{}
		}

		runToken := uuid.New().String()
		var syncRunID int64
		err := pool.QueryRow(ctx, `
			INSERT INTO tally.sync_runs (run_token, company_id, run_type, fiscal_year, started_at, status)
			VALUES ($1, $2, 'tombstone', $3, now(), 'running')
			RETURNING id
		`, runToken, companyID, payload.FiscalYear).Scan(&syncRunID)
		if err != nil {
			log.Printf("[Post Tombstones Error] failed to init sync run: %v", err)
			http.Error(w, "Internal server error", http.StatusInternalServerError)
			return
		}

		var tombstonedCount int
		txErr := store.WithTenantTx(ctx, pool, companyID, func(tx pgx.Tx) error {
			count, err := store.ReconcileTombstones(ctx, tx, companyID, payload.RecordType, payload.FiscalYear, liveGUIDs, syncRunID)
			if err != nil {
				return err
			}
			tombstonedCount = count
			return nil
		})

		if txErr != nil {
			_, _ = pool.Exec(ctx, `
				UPDATE tally.sync_runs
				SET finished_at = now(), status = 'failed'
				WHERE id = $1
			`, syncRunID)
			log.Printf("[Post Tombstones Error]: %v", txErr)
			http.Error(w, "Internal server error", http.StatusInternalServerError)
			return
		}

		_, _ = pool.Exec(ctx, `
			UPDATE tally.sync_runs
			SET finished_at = now(), status = 'committed', rows_tombstoned = $1
			WHERE id = $2
		`, tombstonedCount, syncRunID)

		updateCompanyLastSyncedAt(ctx, pool, companyID)

		if err != nil {
			log.Printf("[Post Tombstones Error]: %v", err)
			http.Error(w, "Internal server error", http.StatusInternalServerError)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{
			"status":           "success",
			"tombstoned_count": tombstonedCount,
		})
	}
}

func GetSyncStatus(pool *pgxpool.Pool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		companyID, ok := r.Context().Value(auth.CompanyIDKey).(uuid.UUID)
		if !ok {
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}
		if pool == nil {
			http.Error(w, "Internal server error", http.StatusInternalServerError)
			return
		}
		recordType := r.URL.Query().Get("record_type")
		if recordType == "" {
			recordType = "voucher"
		}

		var lastAlterID int64
		err := store.WithTenantTx(r.Context(), pool, companyID, func(tx pgx.Tx) error {
			return tx.QueryRow(r.Context(), `
				SELECT last_alter_id 
				FROM tally.sync_cursors 
				WHERE company_id = $1 AND record_type = $2
			`, companyID, recordType).Scan(&lastAlterID)
		})

		if err != nil && err != pgx.ErrNoRows {
			log.Printf("[Sync Status Error]: %v", err)
			http.Error(w, "Internal server error", http.StatusInternalServerError)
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

func updateCompanyLastSyncedAt(ctx context.Context, pool *pgxpool.Pool, companyID uuid.UUID) {
	if pool == nil || companyID == uuid.Nil {
		return
	}
	if _, err := pool.Exec(ctx, `
		UPDATE tally.companies
		SET last_seen_in_tally = now()
		WHERE company_id = $1
	`, companyID); err != nil {
		log.Printf("[Warn]: failed to update last_seen_in_tally for company %s: %v", companyID, err)
	}
}
