package handler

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
	"strings"
	"time"

	"business_data_view/internal/auth"
	"business_data_view/internal/service"
	"business_data_view/internal/store"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/crypto/bcrypt"
)

func checkAdminAccess(ctx context.Context, pool *pgxpool.Pool, userID uuid.UUID) bool {
	if os.Getenv("ALLOW_DEV_ANONYMOUS") == "true" {
		return true
	}
	if pool == nil || userID == uuid.Nil {
		return false
	}
	var isAdmin bool
	err := pool.QueryRow(ctx, `SELECT COALESCE(is_admin, FALSE) FROM tally.users WHERE id = $1`, userID).Scan(&isAdmin)
	return err == nil && isAdmin
}

func AdminSyncRuns(pool *pgxpool.Pool) http.HandlerFunc {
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

		var compIDs []uuid.UUID
		if userID != uuid.Nil {
			cRows, err := pool.Query(r.Context(), `SELECT company_id FROM tally.companies WHERE owner_user_id = $1 AND is_deleted = FALSE`, userID)
			if err == nil {
				defer cRows.Close()
				for cRows.Next() {
					var cid uuid.UUID
					if err := cRows.Scan(&cid); err == nil {
						compIDs = append(compIDs, cid)
					}
				}
			}
		} else {
			cRows, err := pool.Query(r.Context(), `SELECT company_id FROM tally.companies WHERE is_deleted = FALSE`)
			if err == nil {
				defer cRows.Close()
				for cRows.Next() {
					var cid uuid.UUID
					if err := cRows.Scan(&cid); err == nil {
						compIDs = append(compIDs, cid)
					}
				}
			}
		}

		var items []syncRunDTO
		for _, cid := range compIDs {
			_ = store.WithTenantTx(r.Context(), pool, cid, func(tx pgx.Tx) error {
				rows, err := tx.Query(r.Context(), `
					SELECT 
						r.id::text, 
						r.started_at::text, 
						COALESCE(c.display_name, 'System'), 
						COALESCE(r.rows_upserted, 0), 
						COALESCE(r.rows_skipped, 0), 
						r.status
					FROM tally.sync_runs r
					LEFT JOIN tally.companies c ON r.company_id = c.company_id
					WHERE r.company_id = $1
					ORDER BY r.started_at DESC
					LIMIT 50
				`, cid)
				if err != nil {
					return err
				}
				defer rows.Close()

				for rows.Next() {
					var sr syncRunDTO
					var rawStatus string
					if err := rows.Scan(&sr.ID, &sr.Timestamp, &sr.CompanyName, &sr.VouchersProcessed, &sr.MastersProcessed, &rawStatus); err == nil {
						switch strings.ToLower(rawStatus) {
						case "committed", "completed":
							sr.Status = "Completed"
						case "failed":
							sr.Status = "Failed"
						case "running":
							sr.Status = "Running"
						case "reconciling":
							sr.Status = "Reconciling"
						case "guard_tripped":
							sr.Status = "Guard Tripped"
						default:
							if sr.VouchersProcessed > 0 || sr.MastersProcessed > 0 {
								sr.Status = "Completed"
							} else {
								sr.Status = "No Changes"
							}
						}
						items = append(items, sr)
					}
				}
				return rows.Err()
			})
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

func AdminHealthExtended(pool *pgxpool.Pool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		stat := pool.Stat()

		var maxAlterID int64
		cRows, err := pool.Query(r.Context(), `SELECT company_id FROM tally.companies WHERE is_deleted = FALSE`)
		if err == nil {
			defer cRows.Close()
			for cRows.Next() {
				var cid uuid.UUID
				if err := cRows.Scan(&cid); err == nil {
					var curMax int64
					_ = store.WithTenantTx(r.Context(), pool, cid, func(tx pgx.Tx) error {
						return tx.QueryRow(r.Context(), `SELECT COALESCE(MAX(last_alter_id), 0) FROM tally.sync_cursors WHERE company_id = $1`, cid).Scan(&curMax)
					})
					if curMax > maxAlterID {
						maxAlterID = curMax
					}
				}
			}
		}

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

func PostAdminCredentials(pool *pgxpool.Pool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID, ok := r.Context().Value(auth.UserIDKey).(uuid.UUID)
		if !ok || userID == uuid.Nil {
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}
		if !checkAdminAccess(r.Context(), pool, userID) {
			http.Error(w, "Forbidden: administrator privileges required", http.StatusForbidden)
			return
		}

		r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
		var req struct {
			CompanyID string `json:"company_id"`
			Label     string `json:"label"`
			ExpiresAt string `json:"expires_at"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)

		var parsedExpiresAt *time.Time
		if req.ExpiresAt != "" {
			t, err := time.Parse(time.RFC3339, req.ExpiresAt)
			if err != nil {
				http.Error(w, "Invalid expires_at parameter: expected RFC3339 timestamp", http.StatusBadRequest)
				return
			}
			parsedExpiresAt = &t
		}

		var labelArg *string
		if req.Label != "" {
			labelArg = &req.Label
		}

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
			_ = pool.QueryRow(r.Context(), `SELECT company_id FROM tally.companies WHERE owner_user_id = $1 AND is_deleted = FALSE ORDER BY created_at DESC LIMIT 1`, userID).Scan(&targetCompanyID)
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
		var userIDArg any
		if userID != uuid.Nil {
			userIDArg = userID
		}

		_, err := pool.Exec(r.Context(), `
			INSERT INTO tally.connector_credentials (hashed_key, company_id, user_id, is_active, label, expires_at, created_at)
			VALUES ($1, $2, $3, TRUE, $4, $5, now())
			ON CONFLICT (hashed_key) DO UPDATE SET 
				company_id = EXCLUDED.company_id, 
				user_id = COALESCE(EXCLUDED.user_id, tally.connector_credentials.user_id),
				is_active = TRUE,
				label = COALESCE(EXCLUDED.label, tally.connector_credentials.label),
				expires_at = COALESCE(EXCLUDED.expires_at, tally.connector_credentials.expires_at)
		`, keyHash, compIDArg, userIDArg, labelArg, parsedExpiresAt)

		if err != nil {
			log.Printf("[Post Admin Credentials Error]: %v", err)
			http.Error(w, "Internal server error", http.StatusInternalServerError)
			return
		}

		auth.ClearKeyCache()

		auth.LogCredentialEvent(r.Context(), pool, keyHash, "issued", map[string]any{
			"company_id": targetCompanyID,
			"label":      req.Label,
			"expires_at": req.ExpiresAt,
		})

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{
			"status":     "success",
			"key_hash":   keyHash,
			"company_id": targetCompanyID,
			"api_key":    plaintextKey,
		})
	}
}

func PostReconcile(pool *pgxpool.Pool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID, ok := r.Context().Value(auth.UserIDKey).(uuid.UUID)
		if !ok || userID == uuid.Nil {
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}

		r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
		var req struct {
			CompanyID string `json:"company_id"`
			Month     string `json:"month"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "Invalid request body", http.StatusBadRequest)
			return
		}

		companyID, err := uuid.Parse(req.CompanyID)
		if err != nil {
			http.Error(w, "Invalid company_id parameter", http.StatusBadRequest)
			return
		}

		hasAccess, err := store.ValidateUserCompanyAccess(r.Context(), pool, userID, companyID)
		if err != nil || !hasAccess {
			http.Error(w, "Forbidden: company access denied", http.StatusForbidden)
			return
		}

		if req.Month == "" {
			req.Month = time.Now().Format("2006-01")
		}

		tallyURL := os.Getenv("TALLY_URL")
		if tallyURL == "" {
			tallyURL = "http://localhost:9000"
		}

		reconcileSvc := service.NewReconcileService(pool, &service.HTTPTallyClient{TallyURL: tallyURL})
		res, err := reconcileSvc.ReconcileMonth(r.Context(), companyID, req.Month)
		if err != nil {
			log.Printf("[Post Reconcile Error]: %v", err)
			http.Error(w, fmt.Sprintf("Reconciliation error: %v", err), http.StatusBadRequest)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(res)
	}
}

func PostAdminCreateUser(pool *pgxpool.Pool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID, ok := r.Context().Value(auth.UserIDKey).(uuid.UUID)
		if !ok || userID == uuid.Nil {
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}
		if !checkAdminAccess(r.Context(), pool, userID) {
			http.Error(w, "Forbidden: administrator privileges required", http.StatusForbidden)
			return
		}

		r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
		var req struct {
			Email    string `json:"email"`
			Password string `json:"password"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "Invalid request body", http.StatusBadRequest)
			return
		}

		email := strings.TrimSpace(req.Email)
		if email == "" || req.Password == "" {
			http.Error(w, "Email and password are required", http.StatusBadRequest)
			return
		}

		passwordHash, err := bcrypt.GenerateFromPassword([]byte(req.Password), bcrypt.DefaultCost)
		if err != nil {
			http.Error(w, "Internal server error", http.StatusInternalServerError)
			return
		}

		var newUserID uuid.UUID
		err = pool.QueryRow(r.Context(), `
			INSERT INTO tally.users (email, password_hash, created_at)
			VALUES ($1, $2, now())
			RETURNING id
		`, email, string(passwordHash)).Scan(&newUserID)

		if err != nil {
			log.Printf("[Post Admin Create User Error]: %v", err)
			http.Error(w, "User already exists or database error", http.StatusBadRequest)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{
			"status":  "success",
			"user_id": newUserID,
			"email":   email,
		})
	}
}
