package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

func Health(pool *pgxpool.Pool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()

		if pool == nil || pool.Ping(ctx) != nil {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte(`{"status":"degraded","db":"unreachable"}`))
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
