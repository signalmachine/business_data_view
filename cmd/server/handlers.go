package main

import (
	"net/http"

	"business_data_view/internal/handler"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Shims — keep tests in package main calling the same unexported names.
// These are thin forwarding wrappers with zero logic of their own.

func handleHealth(pool *pgxpool.Pool) http.HandlerFunc {
	return handler.Health(pool)
}

func handleAuthStatus(w http.ResponseWriter, r *http.Request) {
	handler.AuthStatus(w, r)
}

func handleAuthLogin(pool *pgxpool.Pool, jwtSecret []byte) http.HandlerFunc {
	return handler.AuthLogin(pool, jwtSecret)
}

func handleGetCompanies(pool *pgxpool.Pool) http.HandlerFunc {
	return handler.GetCompanies(pool)
}

func handlePostVouchers(pool *pgxpool.Pool) http.HandlerFunc {
	return handler.PostVouchers(pool)
}

func handlePostLedgers(pool *pgxpool.Pool) http.HandlerFunc {
	return handler.PostLedgers(pool)
}

func handlePostStockItems(pool *pgxpool.Pool) http.HandlerFunc {
	return handler.PostStockItems(pool)
}

func handlePostGroups(pool *pgxpool.Pool) http.HandlerFunc {
	return handler.PostGroups(pool)
}

func handlePostGodowns(pool *pgxpool.Pool) http.HandlerFunc {
	return handler.PostGodowns(pool)
}

func handlePostCompanies(pool *pgxpool.Pool) http.HandlerFunc {
	return handler.PostCompanies(pool)
}

func handlePostTombstones(pool *pgxpool.Pool) http.HandlerFunc {
	return handler.PostTombstones(pool)
}

func handleGetSyncStatus(pool *pgxpool.Pool) http.HandlerFunc {
	return handler.GetSyncStatus(pool)
}

func handleTrialBalance(pool *pgxpool.Pool) http.HandlerFunc {
	return handler.TrialBalance(pool)
}

func handlePnL(pool *pgxpool.Pool) http.HandlerFunc {
	return handler.PnL(pool)
}

func handleBalanceSheet(pool *pgxpool.Pool) http.HandlerFunc {
	return handler.BalanceSheet(pool)
}

func handleDayBook(pool *pgxpool.Pool) http.HandlerFunc {
	return handler.DayBook(pool)
}

func handleCashBankBooks(pool *pgxpool.Pool) http.HandlerFunc {
	return handler.CashBankBooks(pool)
}

func handleSalesRegister(pool *pgxpool.Pool) http.HandlerFunc {
	return handler.SalesRegister(pool)
}

func handlePurchaseRegister(pool *pgxpool.Pool) http.HandlerFunc {
	return handler.PurchaseRegister(pool)
}

func handleLedgerVouchers(pool *pgxpool.Pool) http.HandlerFunc {
	return handler.LedgerVouchers(pool)
}

func handleGetLedgers(pool *pgxpool.Pool) http.HandlerFunc {
	return handler.GetLedgers(pool)
}

func handleGetVouchers(pool *pgxpool.Pool) http.HandlerFunc {
	return handler.GetVouchers(pool)
}

func handleDashboardOverview(pool *pgxpool.Pool) http.HandlerFunc {
	return handler.DashboardOverview(pool)
}

func handleAnomalies(pool *pgxpool.Pool) http.HandlerFunc {
	return handler.Anomalies(pool)
}

func handleStatutoryAudit(pool *pgxpool.Pool) http.HandlerFunc {
	return handler.StatutoryAudit(pool)
}

func handlePatternAudits(pool *pgxpool.Pool) http.HandlerFunc {
	return handler.PatternAudits(pool)
}

func handleAIDigest() http.HandlerFunc {
	return handler.AIDigest()
}

func handleAIInsights(pool *pgxpool.Pool) http.HandlerFunc {
	return handler.AIInsights(pool)
}

func handleAdminSyncRuns(pool *pgxpool.Pool) http.HandlerFunc {
	return handler.AdminSyncRuns(pool)
}

func handleAdminHealthExtended(pool *pgxpool.Pool) http.HandlerFunc {
	return handler.AdminHealthExtended(pool)
}

func handlePostAdminCredentials(pool *pgxpool.Pool) http.HandlerFunc {
	return handler.PostAdminCredentials(pool)
}

func handlePostAdminCreateUser(pool *pgxpool.Pool) http.HandlerFunc {
	return handler.PostAdminCreateUser(pool)
}

func handlePostReconcile(pool *pgxpool.Pool) http.HandlerFunc {
	return handler.PostReconcile(pool)
}
