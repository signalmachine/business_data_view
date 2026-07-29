package auth

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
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
	expiry    time.Time
}

var keyCache sync.Map

// ClearKeyCache purges the connector API key resolution cache.
func ClearKeyCache() {
	keyCache = sync.Map{}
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
					ctx := context.WithValue(r.Context(), CompanyIDKey, item.companyID)
					next.ServeHTTP(w, r.WithContext(ctx))
					return
				}
			}

			if pool == nil {
				http.Error(w, "Database error", http.StatusInternalServerError)
				return
			}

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

			keyCache.Store(hashedKey, keyCacheItem{
				companyID: companyID,
				expiry:    time.Now().Add(60 * time.Second),
			})

			ctx := context.WithValue(r.Context(), CompanyIDKey, companyID)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}
