package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"business_data_view/internal/auth"
	"business_data_view/internal/config"
	"business_data_view/internal/store"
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
	mux.Handle("POST /api/v1/admin/users", jwtAuth(http.HandlerFunc(handlePostAdminCreateUser(pool))))
	mux.Handle("POST /api/v1/admin/reconcile", jwtAuth(http.HandlerFunc(handlePostReconcile(pool))))
	mux.Handle("GET /api/v1/dashboard/overview", jwtAuth(http.HandlerFunc(handleDashboardOverview(pool))))
	mux.Handle("GET /api/v1/reports/ledgers", jwtAuth(http.HandlerFunc(handleGetLedgers(pool))))
	mux.Handle("GET /api/v1/reports/vouchers", jwtAuth(http.HandlerFunc(handleGetVouchers(pool))))
	mux.Handle("GET /api/v1/reports/trial-balance", jwtAuth(http.HandlerFunc(handleTrialBalance(pool))))
	mux.Handle("GET /api/v1/reports/pnl", jwtAuth(http.HandlerFunc(handlePnL(pool))))
	mux.Handle("GET /api/v1/reports/balance-sheet", jwtAuth(http.HandlerFunc(handleBalanceSheet(pool))))
	mux.Handle("GET /api/v1/reports/daybook", jwtAuth(http.HandlerFunc(handleDayBook(pool))))
	mux.Handle("GET /api/v1/reports/cash-bank-books", jwtAuth(http.HandlerFunc(handleCashBankBooks(pool))))
	mux.Handle("GET /api/v1/reports/sales-register", jwtAuth(http.HandlerFunc(handleSalesRegister(pool))))
	mux.Handle("GET /api/v1/reports/purchase-register", jwtAuth(http.HandlerFunc(handlePurchaseRegister(pool))))
	mux.Handle("GET /api/v1/reports/ledger-vouchers", jwtAuth(http.HandlerFunc(handleLedgerVouchers(pool))))
	mux.Handle("GET /api/v1/anomalies", jwtAuth(http.HandlerFunc(handleAnomalies(pool))))
	mux.Handle("GET /api/v1/analytics/statutory", jwtAuth(http.HandlerFunc(handleStatutoryAudit(pool))))
	mux.Handle("GET /api/v1/analytics/patterns", jwtAuth(http.HandlerFunc(handlePatternAudits(pool))))
	mux.Handle("POST /api/v1/ai/digest", jwtAuth(http.HandlerFunc(handleAIDigest())))
	mux.Handle("POST /api/v1/ai/insights", jwtAuth(http.HandlerFunc(handleAIInsights(pool))))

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
