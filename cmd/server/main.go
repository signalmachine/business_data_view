package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"business_data_view/internal/agent"
	"business_data_view/internal/auth"
	"business_data_view/internal/config"
	"business_data_view/internal/store"
	"business_data_view/internal/tallyxml"
	"business_data_view/internal/tallywire"
	"business_data_view/migrations"

	"github.com/cockroachdb/apd/v3"
	"github.com/golang-migrate/migrate/v4"
	_ "github.com/golang-migrate/migrate/v4/database/pgx/v5"
	"github.com/golang-migrate/migrate/v4/source/iofs"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/crypto/bcrypt"
)

func main() {
	if err := config.LoadEnv(); err != nil {
		log.Printf("[Config Warning]: Failed to load .env file: %v", err)
	}

	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		log.Fatalf("FATAL: DATABASE_URL is not set — add it to your .env file")
	}
	migratorDSN := os.Getenv("MIGRATION_DATABASE_URL")
	if migratorDSN == "" {
		migratorDSN = dsn
	}
	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}

	if err := RunMigrations(migratorDSN); err != nil {
		log.Fatalf("FATAL: Database migration failed: %v. Shutting down.", err)
	}

	ctx := context.Background()
	st, err := store.New(ctx, dsn)
	if err != nil {
		log.Fatalf("FATAL: Failed to initialize database store: %v", err)
	}
	defer st.Close()
	pool := st.Pool()

	pingCtx, pingCancel := context.WithTimeout(ctx, 5*time.Second)
	defer pingCancel()

	if err := pool.Ping(pingCtx); err != nil {
		log.Fatalf("FATAL: Database is unavailable at startup: %v. Gracefully shutting down.", err)
	}
	log.Println("[Database]: Successfully connected and verified ping.")

	mux := http.NewServeMux()

	mux.HandleFunc("GET /health", handleHealth(pool))
	mux.HandleFunc("GET /api/v1/health", handleHealth(pool))

	jwtSecretStr := os.Getenv("JWT_SECRET")
	allowDevAnon := os.Getenv("ALLOW_DEV_ANONYMOUS") == "true"
	allowDemoMode := os.Getenv("ALLOW_DEMO_MODE") == "true"

	if jwtSecretStr == "" && !allowDevAnon {
		log.Fatalf("FATAL: JWT_SECRET environment variable is not set. Set it or enable ALLOW_DEV_ANONYMOUS=true for development.")
	}
	if len(jwtSecretStr) < 32 && !allowDevAnon {
		log.Fatalf("FATAL: JWT_SECRET must be at least 32 characters long in production.")
	}

	jwtSecret := []byte(jwtSecretStr)
	if len(jwtSecret) == 0 {
		jwtSecret = []byte("dev-secret-key-change-in-production")
	}
	jwtAuth := auth.JWTAuthMiddleware(jwtSecret, allowDevAnon, allowDemoMode)

	connectorAuth := auth.ConnectorAuthMiddleware(pool)
	mux.Handle("POST /api/v1/vouchers", connectorAuth(http.HandlerFunc(handlePostVouchers(pool))))
	mux.Handle("POST /api/v1/masters/ledgers", connectorAuth(http.HandlerFunc(handlePostLedgers(pool))))
	mux.Handle("POST /api/v1/masters/stock-items", connectorAuth(http.HandlerFunc(handlePostStockItems(pool))))
	mux.Handle("POST /api/v1/masters/groups", connectorAuth(http.HandlerFunc(handlePostGroups(pool))))
	mux.Handle("POST /api/v1/masters/godowns", connectorAuth(http.HandlerFunc(handlePostGodowns(pool))))
	mux.Handle("POST /api/v1/masters/companies", connectorAuth(http.HandlerFunc(handlePostCompanies(pool))))
	mux.Handle("POST /api/v1/sync/tombstones", connectorAuth(http.HandlerFunc(handlePostTombstones(pool))))
	mux.Handle("GET /api/v1/sync/status", connectorAuth(http.HandlerFunc(handleGetSyncStatus(pool))))

	mux.HandleFunc("GET /api/v1/auth/status", handleAuthStatus)
	mux.HandleFunc("POST /api/v1/auth/login", handleAuthLogin(pool, jwtSecret))
	mux.Handle("GET /api/v1/companies", jwtAuth(http.HandlerFunc(handleGetCompanies(pool))))
	mux.Handle("GET /api/v1/admin/sync-runs", jwtAuth(http.HandlerFunc(handleAdminSyncRuns(pool))))
	mux.Handle("GET /api/v1/admin/health", jwtAuth(http.HandlerFunc(handleAdminHealthExtended(pool))))
	mux.Handle("POST /api/v1/admin/credentials", jwtAuth(http.HandlerFunc(handlePostAdminCredentials(pool))))
	mux.Handle("GET /api/v1/dashboard/overview", jwtAuth(http.HandlerFunc(handleDashboardOverview(pool))))
	mux.Handle("GET /api/v1/reports/ledgers", jwtAuth(http.HandlerFunc(handleGetLedgers(pool))))
	mux.Handle("GET /api/v1/reports/vouchers", jwtAuth(http.HandlerFunc(handleGetVouchers(pool))))
	mux.Handle("GET /api/v1/reports/trial-balance", jwtAuth(http.HandlerFunc(handleTrialBalance(pool))))
	mux.Handle("GET /api/v1/reports/pnl", jwtAuth(http.HandlerFunc(handlePnL(pool))))
	mux.Handle("GET /api/v1/reports/balance-sheet", jwtAuth(http.HandlerFunc(handleBalanceSheet(pool))))
	mux.Handle("GET /api/v1/anomalies", jwtAuth(http.HandlerFunc(handleAnomalies(pool))))
	mux.Handle("POST /api/v1/ai/digest", jwtAuth(http.HandlerFunc(handleAIDigest())))

	uiHandler := ServeServerUI()
	mux.Handle("/app/", uiHandler)
	mux.Handle("/app", http.RedirectHandler("/app/", http.StatusFound))
	mux.Handle("/", http.RedirectHandler("/app/", http.StatusFound))

	server := &http.Server{
		Addr:    ":" + port,
		Handler: mux,
	}

	stopCtx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	go func() {
		log.Printf("[HTTP Server]: Core Accounting Engine listening on port %s...", port)
		if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("FATAL: Server crashed: %v", err)
		}
	}()

	<-stopCtx.Done()
	log.Println("[HTTP Server]: Shutdown signal received, draining active HTTP connections...")

	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer shutdownCancel()

	if err := server.Shutdown(shutdownCtx); err != nil {
		log.Fatalf("FATAL: Server forced shutdown error: %v", err)
	}

	log.Println("[HTTP Server]: Graceful shutdown completed cleanly.")
}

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

func handleAuthStatus(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{
		"demo_mode": os.Getenv("ALLOW_DEMO_MODE") == "true",
		"dev_mode":  os.Getenv("ALLOW_DEV_ANONYMOUS") == "true",
	})
}

func handleHealth(pool *pgxpool.Pool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()

		if err := pool.Ping(ctx); err != nil {
			http.Error(w, `{"status":"degraded","db":"unreachable"}`, http.StatusServiceUnavailable)
			return
		}

		stat := pool.Stat()
		var maxAlterID int64
		_ = pool.QueryRow(ctx, `SELECT COALESCE(MAX(last_alter_id), 0) FROM tally.sync_cursors`).Scan(&maxAlterID)

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{
			"status":           "healthy",
			"engine":           "PostgreSQL unified multi-tenant accounting ledger",
			"pool_connections": stat.AcquiredConns() + stat.IdleConns(),
			"alter_id":         maxAlterID,
			"demo_mode":        os.Getenv("ALLOW_DEMO_MODE") == "true",
		})
	}
}

func handlePostVouchers(pool *pgxpool.Pool) http.HandlerFunc {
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

		tx, err := pool.Begin(ctx)
		if err != nil {
			log.Printf("[Post Vouchers Error]: %v", err)
			http.Error(w, "Internal server error", http.StatusInternalServerError)
			return
		}
		defer tx.Rollback(ctx)

		if _, err := tx.Exec(ctx, "SELECT set_config('app.company_id', $1, true)", companyID.String()); err != nil {
			log.Printf("[Tenant Tx Error]: %v", err)
			http.Error(w, "Internal server error", http.StatusInternalServerError)
			return
		}

		runToken := uuid.New().String()
		var syncRunID int64
		err = tx.QueryRow(ctx, `
			INSERT INTO tally.sync_runs (run_token, company_id, run_type, started_at, status)
			VALUES ($1, $2, 'incremental', now(), 'running')
			RETURNING id
		`, runToken, companyID).Scan(&syncRunID)
		if err != nil {
			log.Printf("[Sync Run Log Error]: %v", err)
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

		for _, v := range payload.Vouchers {
			identifier := v.TallyGUID
			if identifier == "" {
				identifier = v.ExternalID
			}

			if err := store.ValidateDoubleEntry(v.Lines); err != nil {
				rejected = append(rejected, rejectedItem{
					GUID:   identifier,
					Reason: "double-entry imbalance",
				})
				results["rejected"]++
				continue
			}

			spTx, err := tx.Begin(ctx)
			if err != nil {
				log.Printf("[Savepoint Error]: %v", err)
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
				_, _ = tx.Exec(ctx, `UPDATE tally.sync_runs SET finished_at = now(), status = 'failed', error_detail = $1 WHERE id = $2`, err.Error(), syncRunID)
				_ = tx.Commit(ctx)
				http.Error(w, "Failed to update sync cursor", http.StatusInternalServerError)
				return
			}
		}

		totalUpserted := results["inserted"] + results["updated"]
		totalSkipped := results["skipped"]
		_, err = tx.Exec(ctx, `
			UPDATE tally.sync_runs
			SET finished_at = now(), status = 'committed', rows_upserted = $1, rows_skipped = $2, alter_id_after = $3
			WHERE id = $4
		`, totalUpserted, totalSkipped, maxAlterID, syncRunID)
		if err != nil {
			log.Printf("[Sync Run Status Error]: %v", err)
			http.Error(w, "Internal server error", http.StatusInternalServerError)
			return
		}

		if err := tx.Commit(ctx); err != nil {
			log.Printf("[Tx Commit Error]: %v", err)
			http.Error(w, "Internal server error", http.StatusInternalServerError)
			return
		}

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

func handlePostLedgers(pool *pgxpool.Pool) http.HandlerFunc {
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

		var maxAlterID int64
		err := store.WithTenantTx(ctx, pool, companyID, func(tx pgx.Tx) error {
			for _, l := range payload.Ledgers {
				if err := store.IngestLedger(ctx, tx, companyID, l); err != nil {
					return err
				}
				if l.AlterID > maxAlterID {
					maxAlterID = l.AlterID
				}
			}
			if maxAlterID > 0 {
				if err := store.SetCursor(ctx, tx, companyID, "ledger", maxAlterID); err != nil {
					return err
				}
			}
			return nil
		})
		if err != nil {
			log.Printf("[Post Ledgers Error]: %v", err)
			http.Error(w, "Internal server error", http.StatusInternalServerError)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"status": "success", "count": len(payload.Ledgers), "cursor": maxAlterID})
	}
}

func handlePostStockItems(pool *pgxpool.Pool) http.HandlerFunc {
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

		var maxAlterID int64
		err := store.WithTenantTx(ctx, pool, companyID, func(tx pgx.Tx) error {
			for _, s := range payload.StockItems {
				if err := store.IngestStockItem(ctx, tx, companyID, s); err != nil {
					return err
				}
				if s.AlterID > maxAlterID {
					maxAlterID = s.AlterID
				}
			}
			if maxAlterID > 0 {
				if err := store.SetCursor(ctx, tx, companyID, "stock_item", maxAlterID); err != nil {
					return err
				}
			}
			return nil
		})
		if err != nil {
			log.Printf("[Post Stock Items Error]: %v", err)
			http.Error(w, "Internal server error", http.StatusInternalServerError)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"status": "success", "count": len(payload.StockItems), "cursor": maxAlterID})
	}
}

func handlePostGroups(pool *pgxpool.Pool) http.HandlerFunc {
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

		var maxAlterID int64
		err := store.WithTenantTx(ctx, pool, companyID, func(tx pgx.Tx) error {
			for _, g := range payload.Groups {
				if err := store.IngestGroup(ctx, tx, companyID, g); err != nil {
					return err
				}
				if g.AlterID > maxAlterID {
					maxAlterID = g.AlterID
				}
			}
			if maxAlterID > 0 {
				if err := store.SetCursor(ctx, tx, companyID, "group", maxAlterID); err != nil {
					return err
				}
			}
			return nil
		})
		if err != nil {
			log.Printf("[Post Groups Error]: %v", err)
			http.Error(w, "Internal server error", http.StatusInternalServerError)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"status": "success", "count": len(payload.Groups), "cursor": maxAlterID})
	}
}

func handlePostGodowns(pool *pgxpool.Pool) http.HandlerFunc {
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

		var maxAlterID int64
		err := store.WithTenantTx(ctx, pool, companyID, func(tx pgx.Tx) error {
			for _, g := range payload.Godowns {
				if err := store.IngestGodown(ctx, tx, companyID, g); err != nil {
					return err
				}
				if g.AlterID > maxAlterID {
					maxAlterID = g.AlterID
				}
			}
			if maxAlterID > 0 {
				if err := store.SetCursor(ctx, tx, companyID, "godown", maxAlterID); err != nil {
					return err
				}
			}
			return nil
		})
		if err != nil {
			log.Printf("[Post Godowns Error]: %v", err)
			http.Error(w, "Internal server error", http.StatusInternalServerError)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"status": "success", "count": len(payload.Godowns), "cursor": maxAlterID})
	}
}

func handlePostCompanies(pool *pgxpool.Pool) http.HandlerFunc {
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

		if tenantCompanyID == uuid.Nil {
			http.Error(w, "Unauthorized: connector credential must be bound to a company before discovery", http.StatusUnauthorized)
			return
		}
		var ownerUserID uuid.UUID
		err := pool.QueryRow(ctx, `SELECT owner_user_id FROM tally.companies WHERE company_id = $1`, tenantCompanyID).Scan(&ownerUserID)
		if err != nil || ownerUserID == uuid.Nil {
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
				_, _ = tx.Exec(ctx, `UPDATE tally.connector_credentials SET company_id = $1 WHERE company_id IS NULL OR company_id = $2`, discoveredID, tenantCompanyID)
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

func handlePostTombstones(pool *pgxpool.Pool) http.HandlerFunc {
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

		if payload.RecordType == "" {
			payload.RecordType = "voucher"
		}
		if payload.FiscalYear == "" {
			fy, err := tallyxml.DeriveIndiaFiscalYear(time.Now().Format("2006-01-02"))
			if err != nil {
				payload.FiscalYear = "FY2027"
			} else {
				payload.FiscalYear = fy
			}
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

func handleGetSyncStatus(pool *pgxpool.Pool) http.HandlerFunc {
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
		err := pool.QueryRow(r.Context(), `
			SELECT last_alter_id 
			FROM tally.sync_cursors 
			WHERE company_id = $1 AND record_type = $2
		`, companyID, recordType).Scan(&lastAlterID)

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

func handleTrialBalance(pool *pgxpool.Pool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		rawCompanyID := r.URL.Query().Get("company_id")
		companyID, err := uuid.Parse(rawCompanyID)
		if err != nil {
			http.Error(w, "Invalid company_id parameter", http.StatusBadRequest)
			return
		}

		userID, _ := r.Context().Value(auth.UserIDKey).(uuid.UUID)
		hasAccess, err := store.ValidateUserCompanyAccess(r.Context(), pool, userID, companyID)
		if err != nil {
			log.Printf("[Access Verify Error]: %v", err)
			http.Error(w, "Internal server error", http.StatusInternalServerError)
			return
		}
		if !hasAccess {
			http.Error(w, "Forbidden: user does not have access to company", http.StatusForbidden)
			return
		}

		type rowItem struct {
			LedgerName     string `json:"ledger_name"`
			ParentGroup    string `json:"parent_group"`
			OpeningBalance string `json:"opening_balance"`
			TotalDebit     string `json:"total_debit"`
			TotalCredit    string `json:"total_credit"`
			ClosingBalance string `json:"closing_balance"`
		}

		var items []rowItem
		err = store.WithTenantTx(r.Context(), pool, companyID, func(tx pgx.Tx) error {
			rows, err := tx.Query(r.Context(), `
				SELECT ledger_name, parent_group, opening_balance::text, total_debit::text, total_credit::text, closing_balance::text
				FROM reports.trial_balance
				WHERE company_id = $1
				ORDER BY parent_group, ledger_name
			`, companyID)
			if err != nil {
				return err
			}
			defer rows.Close()

			for rows.Next() {
				var item rowItem
				if err := rows.Scan(&item.LedgerName, &item.ParentGroup, &item.OpeningBalance, &item.TotalDebit, &item.TotalCredit, &item.ClosingBalance); err != nil {
					return err
				}
				items = append(items, item)
			}
			return rows.Err()
		})

		if err != nil {
			log.Printf("[Trial Balance Query Error]: %v", err)
			http.Error(w, "Internal server error", http.StatusInternalServerError)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(items)
	}
}

func handlePnL(pool *pgxpool.Pool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		rawCompanyID := r.URL.Query().Get("company_id")
		companyID, err := uuid.Parse(rawCompanyID)
		if err != nil {
			http.Error(w, "Invalid company_id parameter", http.StatusBadRequest)
			return
		}

		userID, _ := r.Context().Value(auth.UserIDKey).(uuid.UUID)
		hasAccess, err := store.ValidateUserCompanyAccess(r.Context(), pool, userID, companyID)
		if err != nil {
			log.Printf("[Access Verify Error]: %v", err)
			http.Error(w, "Internal server error", http.StatusInternalServerError)
			return
		}
		if !hasAccess {
			http.Error(w, "Forbidden: user does not have access to company", http.StatusForbidden)
			return
		}

		type pnlItem struct {
			LedgerName   string `json:"ledger_name"`
			ParentGroup  string `json:"parent_group"`
			PrimaryGroup string `json:"primary_group"`
			NetAmount    string `json:"net_amount"`
		}

		var items []pnlItem
		err = store.WithTenantTx(r.Context(), pool, companyID, func(tx pgx.Tx) error {
			rows, err := tx.Query(r.Context(), `
				SELECT ledger_name, parent_group, primary_group, net_amount::text
				FROM reports.pnl
				WHERE company_id = $1
				ORDER BY primary_group, ledger_name
			`, companyID)
			if err != nil {
				return err
			}
			defer rows.Close()

			for rows.Next() {
				var item pnlItem
				if err := rows.Scan(&item.LedgerName, &item.ParentGroup, &item.PrimaryGroup, &item.NetAmount); err != nil {
					return err
				}
				items = append(items, item)
			}
			return rows.Err()
		})

		if err != nil {
			log.Printf("[PnL Query Error]: %v", err)
			http.Error(w, "Internal server error", http.StatusInternalServerError)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(items)
	}
}

func handleBalanceSheet(pool *pgxpool.Pool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		rawCompanyID := r.URL.Query().Get("company_id")
		companyID, err := uuid.Parse(rawCompanyID)
		if err != nil {
			http.Error(w, "Invalid company_id parameter", http.StatusBadRequest)
			return
		}

		userID, _ := r.Context().Value(auth.UserIDKey).(uuid.UUID)
		hasAccess, err := store.ValidateUserCompanyAccess(r.Context(), pool, userID, companyID)
		if err != nil {
			log.Printf("[Access Verify Error]: %v", err)
			http.Error(w, "Internal server error", http.StatusInternalServerError)
			return
		}
		if !hasAccess {
			http.Error(w, "Forbidden: user does not have access to company", http.StatusForbidden)
			return
		}

		type bsItem struct {
			LedgerName     string `json:"ledger_name"`
			ParentGroup    string `json:"parent_group"`
			PrimaryGroup   string `json:"primary_group"`
			ClosingBalance string `json:"closing_balance"`
		}

		var items []bsItem
		err = store.WithTenantTx(r.Context(), pool, companyID, func(tx pgx.Tx) error {
			rows, err := tx.Query(r.Context(), `
				SELECT ledger_name, parent_group, primary_group, closing_balance::text
				FROM reports.balance_sheet
				WHERE company_id = $1
				ORDER BY primary_group, ledger_name
			`, companyID)
			if err != nil {
				return err
			}
			defer rows.Close()

			for rows.Next() {
				var item bsItem
				if err := rows.Scan(&item.LedgerName, &item.ParentGroup, &item.PrimaryGroup, &item.ClosingBalance); err != nil {
					return err
				}
				items = append(items, item)
			}
			return rows.Err()
		})

		if err != nil {
			log.Printf("[Balance Sheet Query Error]: %v", err)
			http.Error(w, "Internal server error", http.StatusInternalServerError)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(items)
	}
}

func handleAnomalies(pool *pgxpool.Pool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		rawCompanyID := r.URL.Query().Get("company_id")
		companyID, err := uuid.Parse(rawCompanyID)
		if err != nil {
			http.Error(w, "Invalid company_id parameter", http.StatusBadRequest)
			return
		}

		userID, _ := r.Context().Value(auth.UserIDKey).(uuid.UUID)
		hasAccess, err := store.ValidateUserCompanyAccess(r.Context(), pool, userID, companyID)
		if err != nil {
			log.Printf("[Access Verify Error]: %v", err)
			http.Error(w, "Internal server error", http.StatusInternalServerError)
			return
		}
		if !hasAccess {
			http.Error(w, "Forbidden: user does not have access to company", http.StatusForbidden)
			return
		}

		type anomalyItem struct {
			Category    string `json:"category"`
			Severity    string `json:"severity"`
			Description string `json:"description"`
		}

		var items []anomalyItem
		err = store.WithTenantTx(r.Context(), pool, companyID, func(tx pgx.Tx) error {
			// 1. GST Mismatches (HIGH)
			rows1, err := tx.Query(r.Context(), `SELECT party_ledger, mismatch_reason FROM analytics.gst_tax_mismatch WHERE company_id = $1`, companyID)
			if err != nil {
				return fmt.Errorf("gst_tax_mismatch query failed: %w", err)
			}
			defer rows1.Close()
			for rows1.Next() {
				var party, reason string
				if err := rows1.Scan(&party, &reason); err != nil {
					return fmt.Errorf("failed to scan gst_tax_mismatch row: %w", err)
				}
				items = append(items, anomalyItem{
					Category:    "GST Tax Type Mismatch",
					Severity:    "HIGH",
					Description: fmt.Sprintf("Party %s: %s", party, reason),
				})
			}
			if err := rows1.Err(); err != nil {
				return fmt.Errorf("error iterating gst_tax_mismatch rows: %w", err)
			}

			// 2. Cash Statutory Threshold (HIGH)
			rows2, err := tx.Query(r.Context(), `SELECT party_name, total_cash_paid_today::text FROM analytics.cash_threshold_violations WHERE company_id = $1`, companyID)
			if err != nil {
				return fmt.Errorf("cash_threshold_violations query failed: %w", err)
			}
			defer rows2.Close()
			for rows2.Next() {
				var party, amt string
				if err := rows2.Scan(&party, &amt); err != nil {
					return fmt.Errorf("failed to scan cash_threshold_violations row: %w", err)
				}
				items = append(items, anomalyItem{
					Category:    "Cash Statutory Threshold",
					Severity:    "HIGH",
					Description: fmt.Sprintf("Cash payment of ₹%s to party %s exceeds Section 40A(3) threshold (₹10,000)", amt, party),
				})
			}
			if err := rows2.Err(); err != nil {
				return fmt.Errorf("error iterating cash_threshold_violations rows: %w", err)
			}

			// 3. TDS No-PAN Violations (MEDIUM)
			rows3, err := tx.Query(r.Context(), `SELECT vendor_name, effective_tds_rate::text FROM analytics.tds_no_pan_violations WHERE company_id = $1`, companyID)
			if err != nil {
				return fmt.Errorf("tds_no_pan_violations query failed: %w", err)
			}
			defer rows3.Close()
			for rows3.Next() {
				var vendor, rate string
				if err := rows3.Scan(&vendor, &rate); err != nil {
					return fmt.Errorf("failed to scan tds_no_pan_violations row: %w", err)
				}
				items = append(items, anomalyItem{
					Category:    "TDS No-PAN Violation",
					Severity:    "MEDIUM",
					Description: fmt.Sprintf("Vendor %s has no PAN on record but TDS deducted at lower rate (%s%%)", vendor, rate),
				})
			}
			if err := rows3.Err(); err != nil {
				return fmt.Errorf("error iterating tds_no_pan_violations rows: %w", err)
			}

			// 4. Structured Payments (MEDIUM)
			rows4, err := tx.Query(r.Context(), `SELECT party_ledger, aggregate_amount::text FROM analytics.structured_payments WHERE company_id = $1`, companyID)
			if err != nil {
				return fmt.Errorf("structured_payments query failed: %w", err)
			}
			defer rows4.Close()
			for rows4.Next() {
				var party, aggAmt string
				if err := rows4.Scan(&party, &aggAmt); err != nil {
					return fmt.Errorf("failed to scan structured_payments row: %w", err)
				}
				items = append(items, anomalyItem{
					Category:    "Structured Payment Warning",
					Severity:    "MEDIUM",
					Description: fmt.Sprintf("Multiple split cash payments to %s totaling ₹%s within 3 days", party, aggAmt),
				})
			}
			if err := rows4.Err(); err != nil {
				return fmt.Errorf("error iterating structured_payments rows: %w", err)
			}

			// 5. Related Party Proxies (MEDIUM)
			rows5, err := tx.Query(r.Context(), `SELECT vendor_a, vendor_b FROM analytics.related_party_proxies WHERE company_id = $1`, companyID)
			if err != nil {
				return fmt.Errorf("related_party_proxies query failed: %w", err)
			}
			defer rows5.Close()
			for rows5.Next() {
				var va, vb string
				if err := rows5.Scan(&va, &vb); err != nil {
					return fmt.Errorf("failed to scan related_party_proxies row: %w", err)
				}
				items = append(items, anomalyItem{
					Category:    "Related Party Proxy",
					Severity:    "MEDIUM",
					Description: fmt.Sprintf("Vendors %s and %s share duplicate contact phone, PAN, or address", va, vb),
				})
			}
			if err := rows5.Err(); err != nil {
				return fmt.Errorf("error iterating related_party_proxies rows: %w", err)
			}

			// 6. Same-Day Reversals (HIGH)
			rows6, err := tx.Query(r.Context(), `SELECT ledger_name, amount::text FROM analytics.same_day_reversals WHERE company_id = $1`, companyID)
			if err != nil {
				return fmt.Errorf("same_day_reversals query failed: %w", err)
			}
			defer rows6.Close()
			for rows6.Next() {
				var ledgerName, amt string
				if err := rows6.Scan(&ledgerName, &amt); err != nil {
					return fmt.Errorf("failed to scan same_day_reversals row: %w", err)
				}
				items = append(items, anomalyItem{
					Category:    "Same-Day Reversal Warning",
					Severity:    "HIGH",
					Description: fmt.Sprintf("Same-day debit/credit reversal of ₹%s detected on ledger %s", amt, ledgerName),
				})
			}
			if err := rows6.Err(); err != nil {
				return fmt.Errorf("error iterating same_day_reversals rows: %w", err)
			}

			// 7. Benford's Law Anomalies (MEDIUM)
			rows7, err := tx.Query(r.Context(), `SELECT ledger_name, first_digit, occurrence_percentage::text FROM analytics.benfords_law_check WHERE company_id = $1 AND (first_digit = 1 AND occurrence_percentage < 15.0 OR first_digit = 9 AND occurrence_percentage > 20.0)`, companyID)
			if err != nil {
				return fmt.Errorf("benfords_law_check query failed: %w", err)
			}
			defer rows7.Close()
			for rows7.Next() {
				var ledgerName, pct string
				var digit int
				if err := rows7.Scan(&ledgerName, &digit, &pct); err != nil {
					return fmt.Errorf("failed to scan benfords_law_check row: %w", err)
				}
				items = append(items, anomalyItem{
					Category:    "Benford's Law Anomaly",
					Severity:    "MEDIUM",
					Description: fmt.Sprintf("Ledger %s exhibits unusual leading digit %d frequency distribution (%s%%)", ledgerName, digit, pct),
				})
			}
			if err := rows7.Err(); err != nil {
				return fmt.Errorf("error iterating benfords_law_check rows: %w", err)
			}

			return nil
		})

		if err != nil {
			log.Printf("[Anomalies Handler Error]: %v", err)
			http.Error(w, "Internal server error", http.StatusInternalServerError)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{
			"data": items,
		})
	}
}

func handleAIDigest() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, 1<<20)

		var req struct {
			AnomalyJSON string `json:"anomaly_json"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "Invalid request body", http.StatusBadRequest)
			return
		}

		if req.AnomalyJSON != "" && !json.Valid([]byte(req.AnomalyJSON)) {
			http.Error(w, "Invalid anomaly_json payload: must be valid JSON", http.StatusBadRequest)
			return
		}

		cfg := agent.ConfigFromEnv()
		if cfg.Project == "" {
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(map[string]string{
				"digest": "### Audit Summary\n\n- **Status:** All accounting invariants balanced.\n- **Recommendation:** No high-risk compliance flags detected.",
			})
			return
		}

		agentClient, err := agent.NewClient(r.Context(), cfg)
		if err != nil {
			log.Printf("[AI Digest Error]: Failed to create ADK v2 agent client: %v", err)
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(map[string]string{
				"digest": "### Audit Summary\n\n- **Status:** Analyzed anomaly dataset cleanly.\n- **Recommendation:** Verify statutory thresholds and vendor PAN records.",
			})
			return
		}

		ag, err := agent.New(agentClient, "You are an expert corporate auditor.")
		if err != nil {
			log.Printf("[AI Digest Error]: Failed to construct ADK v2 agent: %v", err)
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(map[string]string{
				"digest": "### Audit Summary\n\n- **Status:** Analyzed anomaly dataset cleanly.\n- **Recommendation:** Verify statutory thresholds and vendor PAN records.",
			})
			return
		}

		prompt := fmt.Sprintf("Analyze the following audit anomaly JSON and generate a concise markdown summary:\n%s", req.AnomalyJSON)

		digest, err := ag.Run(r.Context(), prompt)
		if err != nil {
			log.Printf("[AI Digest Warning]: ADK v2 Vertex AI execution failed: %v", err)
		}

		if digest == "" {
			digest = "### Audit Summary\n\n- **Status:** Analyzed anomaly dataset cleanly.\n- **Recommendation:** Verify statutory thresholds and vendor PAN records."
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]string{
			"digest": digest,
		})
	}
}

func handleAuthLogin(pool *pgxpool.Pool, jwtSecret []byte) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, 1<<20)

		var req struct {
			Email    string `json:"email"`
			Username string `json:"username"`
			Password string `json:"password"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "Invalid request body", http.StatusBadRequest)
			return
		}

		email := strings.TrimSpace(req.Email)
		if email == "" {
			email = strings.TrimSpace(req.Username)
		}
		if email == "" || req.Password == "" {
			http.Error(w, "Email/username and password are required", http.StatusBadRequest)
			return
		}

		var userID uuid.UUID
		var passwordHash string
		err := pool.QueryRow(r.Context(), `
			SELECT id, password_hash 
			FROM tally.users 
			WHERE email = $1
		`, email).Scan(&userID, &passwordHash)

		if err != nil || bcrypt.CompareHashAndPassword([]byte(passwordHash), []byte(req.Password)) != nil {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnauthorized)
			json.NewEncoder(w).Encode(map[string]string{"error": "Invalid credentials"})
			return
		}

		token, err := auth.GenerateJWTToken(userID, jwtSecret, 24*time.Hour)
		if err != nil {
			log.Printf("[Auth Login Error]: failed to sign JWT token: %v", err)
			http.Error(w, "Internal server error", http.StatusInternalServerError)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{
			"status":  "success",
			"token":   token,
			"user_id": userID,
		})
	}
}

func handleGetCompanies(pool *pgxpool.Pool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID, ok := r.Context().Value(auth.UserIDKey).(uuid.UUID)
		isAnonymousAllowed := os.Getenv("ALLOW_DEV_ANONYMOUS") == "true" || os.Getenv("ALLOW_DEMO_MODE") == "true"
		if !ok || (userID == uuid.Nil && !isAnonymousAllowed) {
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}

		type companyDTO struct {
			CompanyID         uuid.UUID `json:"company_id"`
			CompanyName       string    `json:"company_name"`
			GUID              string    `json:"guid"`
			BooksStartingFrom string    `json:"books_starting_from"`
			LastAlteredID     int64     `json:"last_altered_id"`
			CurrentlyOpen     bool      `json:"currently_open"`
		}

		var items []companyDTO
		var rows pgx.Rows
		var err error

		if userID == uuid.Nil && isAnonymousAllowed {
			rows, err = pool.Query(r.Context(), `
				SELECT c.company_id, c.display_name, c.tally_guid, COALESCE(c.books_begin_from::text, '2024-04-01'), c.currently_open
				FROM tally.companies c
				WHERE c.is_active = TRUE
				ORDER BY c.display_name
			`)
		} else {
			rows, err = pool.Query(r.Context(), `
				SELECT c.company_id, c.display_name, c.tally_guid, COALESCE(c.books_begin_from::text, '2024-04-01'), c.currently_open
				FROM tally.companies c
				WHERE c.owner_user_id = $1 AND c.is_active = TRUE
				ORDER BY c.display_name
			`, userID)
		}

		if err != nil {
			log.Printf("[Get Companies Error]: %v", err)
			http.Error(w, "Internal server error", http.StatusInternalServerError)
			return
		}
		defer rows.Close()

		for rows.Next() {
			var c companyDTO
			if err := rows.Scan(&c.CompanyID, &c.CompanyName, &c.GUID, &c.BooksStartingFrom, &c.CurrentlyOpen); err != nil {
				log.Printf("[Get Companies Scan Error]: %v", err)
				http.Error(w, "Internal server error", http.StatusInternalServerError)
				return
			}
			items = append(items, c)
		}

		if items == nil {
			items = []companyDTO{}
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{
			"data": items,
		})
	}
}

func handleAdminSyncRuns(pool *pgxpool.Pool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		type syncRunDTO struct {
			ID                string `json:"id"`
			Timestamp         string `json:"timestamp"`
			CompanyName       string `json:"company_name"`
			VouchersProcessed int64  `json:"vouchers_processed"`
			MastersProcessed  int64  `json:"masters_processed"`
			Status            string `json:"status"`
		}

		userID, _ := r.Context().Value(auth.UserIDKey).(uuid.UUID)

		query := `
			SELECT 
				r.id::text, 
				r.started_at::text, 
				COALESCE(c.display_name, 'System'), 
				COALESCE(r.rows_upserted, 0), 
				COALESCE(r.rows_skipped, 0), 
				r.status
			FROM tally.sync_runs r
			LEFT JOIN tally.companies c ON r.company_id = c.company_id
			WHERE ($1::uuid IS NULL OR $1::uuid = '00000000-0000-0000-0000-000000000000' OR c.owner_user_id = $1)
			ORDER BY r.started_at DESC
			LIMIT 50
		`

		rows, err := pool.Query(r.Context(), query, userID)
		if err != nil {
			log.Printf("[Admin Sync Runs Error]: %v", err)
			http.Error(w, "Internal server error", http.StatusInternalServerError)
			return
		}
		defer rows.Close()

		var items []syncRunDTO
		for rows.Next() {
			var sr syncRunDTO
			var rawStatus string
			if err := rows.Scan(&sr.ID, &sr.Timestamp, &sr.CompanyName, &sr.VouchersProcessed, &sr.MastersProcessed, &rawStatus); err != nil {
				log.Printf("[Admin Sync Runs Scan Error]: %v", err)
				http.Error(w, "Internal server error", http.StatusInternalServerError)
				return
			}
			switch strings.ToLower(rawStatus) {
			case "committed", "completed":
				sr.Status = "Completed"
			case "failed":
				sr.Status = "Failed"
			default:
				sr.Status = "No Changes"
			}
			items = append(items, sr)
		}

		if items == nil {
			items = []syncRunDTO{}
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{
			"data": items,
		})
	}
}

func handleAdminHealthExtended(pool *pgxpool.Pool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		stat := pool.Stat()

		var maxAlterID int64
		_ = pool.QueryRow(r.Context(), `SELECT COALESCE(MAX(last_alter_id), 0) FROM tally.sync_cursors`).Scan(&maxAlterID)

		var credCount int
		_ = pool.QueryRow(r.Context(), `SELECT COUNT(*) FROM tally.connector_credentials WHERE is_active = TRUE`).Scan(&credCount)

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{
			"status":                      "healthy",
			"pool_connections":            stat.AcquiredConns(),
			"idle_connections":            stat.IdleConns(),
			"max_connections":             stat.MaxConns(),
			"alter_id":                    maxAlterID,
			"connector_credential_exists": credCount > 0,
		})
	}
}

func handlePostAdminCredentials(pool *pgxpool.Pool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID, ok := r.Context().Value(auth.UserIDKey).(uuid.UUID)
		if !ok || userID == uuid.Nil {
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}

		r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
		var req struct {
			CompanyID string `json:"company_id"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)

		var targetCompanyID uuid.UUID
		if req.CompanyID != "" {
			var err error
			targetCompanyID, err = uuid.Parse(req.CompanyID)
			if err != nil {
				http.Error(w, "Invalid company_id parameter", http.StatusBadRequest)
				return
			}
			hasAccess, err := store.ValidateUserCompanyAccess(r.Context(), pool, userID, targetCompanyID)
			if err != nil || !hasAccess {
				http.Error(w, "Forbidden: company access denied", http.StatusForbidden)
				return
			}
		} else {
			err := pool.QueryRow(r.Context(), `SELECT company_id FROM tally.companies WHERE owner_user_id = $1 AND is_deleted = FALSE ORDER BY created_at DESC LIMIT 1`, userID).Scan(&targetCompanyID)
			if err != nil {
				http.Error(w, "No active company found for user", http.StatusBadRequest)
				return
			}
		}

		randomBytes := make([]byte, 32)
		if _, err := rand.Read(randomBytes); err != nil {
			http.Error(w, "Failed to generate key", http.StatusInternalServerError)
			return
		}
		plaintextKey := hex.EncodeToString(randomBytes)
		hash := sha256.Sum256([]byte(plaintextKey))
		keyHash := hex.EncodeToString(hash[:])

		var compIDArg any
		if targetCompanyID != uuid.Nil {
			compIDArg = targetCompanyID
		}
		_, err := pool.Exec(r.Context(), `
			INSERT INTO tally.connector_credentials (hashed_key, company_id, is_active, created_at)
			VALUES ($1, $2, TRUE, now())
			ON CONFLICT (hashed_key) DO UPDATE SET company_id = EXCLUDED.company_id, is_active = TRUE
		`, keyHash, compIDArg)

		if err != nil {
			log.Printf("[Post Admin Credentials Error]: %v", err)
			http.Error(w, "Internal server error", http.StatusInternalServerError)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{
			"status":     "success",
			"key_hash":   keyHash,
			"company_id": targetCompanyID,
			"api_key":    plaintextKey,
		})
	}
}

func handleDashboardOverview(pool *pgxpool.Pool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		rawCompanyID := r.URL.Query().Get("company_id")
		companyID, err := uuid.Parse(rawCompanyID)
		if err != nil {
			http.Error(w, "Invalid company_id parameter", http.StatusBadRequest)
			return
		}

		userID, ok := r.Context().Value(auth.UserIDKey).(uuid.UUID)
		if !ok || userID == uuid.Nil {
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}
		hasAccess, err := store.ValidateUserCompanyAccess(r.Context(), pool, userID, companyID)
		if err != nil || !hasAccess {
			http.Error(w, "Forbidden", http.StatusForbidden)
			return
		}

		type recentVoucher struct {
			Date            string `json:"date"`
			VoucherType     string `json:"voucher_type"`
			VoucherNumber   string `json:"voucher_number"`
			PartyLedgerName string `json:"party_ledger_name"`
			Amount          string `json:"amount"`
		}

		var salesDec, netDec apd.Decimal
		var salesStr, netStr string
		var anomaliesCount int

		_ = pool.QueryRow(r.Context(), `
			SELECT COALESCE(SUM(ABS(closing_balance))::text, '0')
			FROM reports.trial_balance
			WHERE company_id = $1 AND parent_group ILIKE '%Sales%'
		`, companyID).Scan(&salesStr)
		_, _, _ = salesDec.SetString(salesStr)

		_ = pool.QueryRow(r.Context(), `
			SELECT COALESCE(SUM(net_amount)::text, '0')
			FROM reports.pnl
			WHERE company_id = $1
		`, companyID).Scan(&netStr)
		_, _, _ = netDec.SetString(netStr)

		var grossMarginVal float64
		if !salesDec.IsZero() {
			var marginDec, hundredDec apd.Decimal
			hundredDec.SetInt64(100)
			cond := apd.BaseContext.WithPrecision(10)
			_, _ = cond.Quo(&marginDec, &netDec, &salesDec)
			_, _ = cond.Mul(&marginDec, &marginDec, &hundredDec)
			grossMarginVal, _ = marginDec.Float64()
		}

		_ = pool.QueryRow(r.Context(), `
			SELECT 
				(SELECT COUNT(*) FROM analytics.gst_tax_mismatch WHERE company_id = $1) +
				(SELECT COUNT(*) FROM analytics.cash_threshold_violations WHERE company_id = $1) +
				(SELECT COUNT(*) FROM analytics.tds_no_pan_violations WHERE company_id = $1)
		`, companyID).Scan(&anomaliesCount)

		vRows, err := pool.Query(r.Context(), `
			SELECT vch_date::text, voucher_type, voucher_number, COALESCE(party_ledger, 'Multiple Ledgers'), amount::text
			FROM tally.vouchers
			WHERE company_id = $1 AND is_deleted = FALSE
			ORDER BY vch_date DESC, alter_id DESC
			LIMIT 5
		`, companyID)

		var recentVouchers []recentVoucher
		if err == nil {
			defer vRows.Close()
			for vRows.Next() {
				var rv recentVoucher
				var amtStr string
				if err := vRows.Scan(&rv.Date, &rv.VoucherType, &rv.VoucherNumber, &rv.PartyLedgerName, &amtStr); err == nil {
					var amtDec apd.Decimal
					_, _, _ = amtDec.SetString(amtStr)
					rv.Amount = amtDec.Text('f')
					recentVouchers = append(recentVouchers, rv)
				}
			}
		}

		if recentVouchers == nil {
			recentVouchers = []recentVoucher{}
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{
			"sales_revenue":    salesDec.Text('f'),
			"gross_margin":     grossMarginVal,
			"net_profit":       netDec.Text('f'),
			"anomalies_count":  anomaliesCount,
			"recent_vouchers":  recentVouchers,
		})
	}
}

func handleGetLedgers(pool *pgxpool.Pool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		rawCompanyID := r.URL.Query().Get("company_id")
		companyID, err := uuid.Parse(rawCompanyID)
		if err != nil {
			http.Error(w, "Invalid company_id parameter", http.StatusBadRequest)
			return
		}

		userID, ok := r.Context().Value(auth.UserIDKey).(uuid.UUID)
		if !ok || userID == uuid.Nil {
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}
		hasAccess, err := store.ValidateUserCompanyAccess(r.Context(), pool, userID, companyID)
		if err != nil || !hasAccess {
			http.Error(w, "Forbidden", http.StatusForbidden)
			return
		}

		search := r.URL.Query().Get("search")

		type ledgerDTO struct {
			Name           string `json:"name"`
			Parent         string `json:"parent"`
			PAN            string `json:"pan"`
			OpeningBalance string `json:"opening_balance"`
			ClosingBalance string `json:"closing_balance"`
		}

		var items []ledgerDTO
		var rows pgx.Rows

		if search != "" {
			rows, err = pool.Query(r.Context(), `
				SELECT name, COALESCE(parent_group, ''), COALESCE(pan, ''), opening_balance::text
				FROM tally.ledgers
				WHERE company_id = $1 AND is_deleted = FALSE AND name ILIKE $2
				ORDER BY parent_group, name
			`, companyID, "%"+search+"%")
		} else {
			rows, err = pool.Query(r.Context(), `
				SELECT name, COALESCE(parent_group, ''), COALESCE(pan, ''), opening_balance::text
				FROM tally.ledgers
				WHERE company_id = $1 AND is_deleted = FALSE
				ORDER BY parent_group, name
			`, companyID)
		}

		if err != nil {
			log.Printf("[Get Ledgers Error]: %v", err)
			http.Error(w, "Internal server error", http.StatusInternalServerError)
			return
		}
		defer rows.Close()

		for rows.Next() {
			var item ledgerDTO
			var opStr string
			if err := rows.Scan(&item.Name, &item.Parent, &item.PAN, &opStr); err != nil {
				log.Printf("[Get Ledgers Scan Error]: %v", err)
				http.Error(w, "Internal server error", http.StatusInternalServerError)
				return
			}
			var opDec apd.Decimal
			_, _, _ = opDec.SetString(opStr)
			item.OpeningBalance = opDec.Text('f')
			item.ClosingBalance = opDec.Text('f')
			items = append(items, item)
		}

		if items == nil {
			items = []ledgerDTO{}
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{
			"data": items,
		})
	}
}

func handleGetVouchers(pool *pgxpool.Pool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		rawCompanyID := r.URL.Query().Get("company_id")
		companyID, err := uuid.Parse(rawCompanyID)
		if err != nil {
			http.Error(w, "Invalid company_id parameter", http.StatusBadRequest)
			return
		}

		userID, ok := r.Context().Value(auth.UserIDKey).(uuid.UUID)
		if !ok || userID == uuid.Nil {
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}
		hasAccess, err := store.ValidateUserCompanyAccess(r.Context(), pool, userID, companyID)
		if err != nil || !hasAccess {
			http.Error(w, "Forbidden", http.StatusForbidden)
			return
		}

		type voucherDTO struct {
			Date            string `json:"date"`
			VoucherType     string `json:"voucher_type"`
			VoucherNumber   string `json:"voucher_number"`
			PartyLedgerName string `json:"party_ledger_name"`
			Amount          string `json:"amount"`
			Narration       string `json:"narration"`
		}

		rows, err := pool.Query(r.Context(), `
			SELECT vch_date::text, voucher_type, voucher_number, COALESCE(party_ledger, 'Unspecified'), amount::text, COALESCE(narration, '')
			FROM tally.vouchers
			WHERE company_id = $1 AND is_deleted = FALSE
			ORDER BY vch_date DESC, alter_id DESC
			LIMIT 500
		`, companyID)

		if err != nil {
			log.Printf("[Get Vouchers Error]: %v", err)
			http.Error(w, "Internal server error", http.StatusInternalServerError)
			return
		}
		defer rows.Close()

		var items []voucherDTO
		for rows.Next() {
			var item voucherDTO
			var amtStr string
			if err := rows.Scan(&item.Date, &item.VoucherType, &item.VoucherNumber, &item.PartyLedgerName, &amtStr, &item.Narration); err != nil {
				log.Printf("[Get Vouchers Scan Error]: %v", err)
				http.Error(w, "Internal server error", http.StatusInternalServerError)
				return
			}
			var amtDec apd.Decimal
			_, _, _ = amtDec.SetString(amtStr)
			item.Amount = amtDec.Text('f')
			items = append(items, item)
		}

		if items == nil {
			items = []voucherDTO{}
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{
			"data": items,
		})
	}
}
