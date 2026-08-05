package auth

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type contextKey string

const CompanyIDKey contextKey = "company_id"

type keyCacheItem struct {
	companyID uuid.UUID
	userID    uuid.UUID
	expiry    time.Time
}

var keyCache sync.Map

// ClearKeyCache purges the connector API key resolution cache.
func ClearKeyCache() {
	keyCache.Range(func(k, _ any) bool {
		keyCache.Delete(k)
		return true
	})
}

func ConnectorAuthMiddleware(pool *pgxpool.Pool) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			apiKey := r.Header.Get("X-Connector-API-Key")
			if apiKey == "" {
				http.Error(w, "Unauthorized: missing API key", http.StatusUnauthorized)
				return
			}

			hasher := sha256.New()
			hasher.Write([]byte(apiKey))
			hashedKey := hex.EncodeToString(hasher.Sum(nil))

			if itemVal, ok := keyCache.Load(hashedKey); ok {
				item := itemVal.(keyCacheItem)
				if time.Now().Before(item.expiry) {
					targetCompID := resolveCompanyID(r.Context(), pool, r, item.companyID, item.userID)
					ctx := context.WithValue(r.Context(), CompanyIDKey, targetCompID)
					ctx = context.WithValue(ctx, UserIDKey, item.userID)
					next.ServeHTTP(w, r.WithContext(ctx))
					return
				}
			}

			if pool == nil {
				http.Error(w, "Database error", http.StatusInternalServerError)
				return
			}

			var companyID, userID uuid.NullUUID
			var expiresAt *time.Time
			err := pool.QueryRow(r.Context(), `
				SELECT company_id, user_id, expires_at FROM tally.connector_credentials 
				WHERE hashed_key = $1 AND is_active = TRUE
			`, hashedKey).Scan(&companyID, &userID, &expiresAt)

			if errors.Is(err, pgx.ErrNoRows) {
				http.Error(w, "Unauthorized: invalid API key", http.StatusUnauthorized)
				return
			} else if err != nil {
				http.Error(w, "Database error", http.StatusInternalServerError)
				return
			}

			if expiresAt != nil && time.Now().After(*expiresAt) {
				LogCredentialEvent(r.Context(), pool, hashedKey, "expired", nil)
				http.Error(w, "Unauthorized: connector credential expired", http.StatusUnauthorized)
				return
			}

			compUUID := uuid.Nil
			if companyID.Valid {
				compUUID = companyID.UUID
			}
			usrUUID := uuid.Nil
			if userID.Valid {
				usrUUID = userID.UUID
			}

			targetCompID := resolveCompanyID(r.Context(), pool, r, compUUID, usrUUID)

			eventType := "authenticated"
			if targetCompID == uuid.Nil {
				eventType = "first_connected"
			}
			LogCredentialEvent(r.Context(), pool, hashedKey, eventType, nil)

			keyCache.Store(hashedKey, keyCacheItem{
				companyID: compUUID,
				userID:    usrUUID,
				expiry:    time.Now().Add(60 * time.Second),
			})

			ctx := context.WithValue(r.Context(), CompanyIDKey, targetCompID)
			ctx = context.WithValue(ctx, UserIDKey, usrUUID)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

func resolveCompanyID(ctx context.Context, pool *pgxpool.Pool, r *http.Request, defaultCompID, userID uuid.UUID) uuid.UUID {
	if pool == nil || userID == uuid.Nil {
		return defaultCompID
	}
	companyIDHeader := r.Header.Get("X-Company-ID")
	if companyIDHeader != "" {
		if parsed, err := uuid.Parse(companyIDHeader); err == nil {
			var count int
			_ = pool.QueryRow(ctx, `
				SELECT COUNT(*) FROM tally.companies 
				WHERE company_id = $1 AND owner_user_id = $2 AND is_active = TRUE
			`, parsed, userID).Scan(&count)
			if count > 0 {
				return parsed
			}
		}
	}
	companyGUIDHeader := r.Header.Get("X-Company-GUID")
	if companyGUIDHeader != "" {
		var targetID uuid.UUID
		err := pool.QueryRow(ctx, `
			SELECT company_id FROM tally.companies 
			WHERE tally_guid = $1 AND owner_user_id = $2 AND is_active = TRUE
		`, companyGUIDHeader, userID).Scan(&targetID)
		if err == nil && targetID != uuid.Nil {
			return targetID
		}
	}
	return defaultCompID
}

// LogCredentialEvent records audit events in tally.credential_events.
func LogCredentialEvent(ctx context.Context, pool *pgxpool.Pool, hashedKey, eventType string, metadata any) {
	if pool == nil || hashedKey == "" {
		return
	}
	var metaJSON []byte
	if metadata != nil {
		metaJSON, _ = json.Marshal(metadata)
	}
	_, _ = pool.Exec(ctx, `
		INSERT INTO tally.credential_events (hashed_key, event_type, metadata)
		VALUES ($1, $2, $3)
	`, hashedKey, eventType, metaJSON)
}
