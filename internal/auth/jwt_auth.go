package auth

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

const (
	UserIDKey contextKey = "user_id"
	IsDemoKey contextKey = "is_demo"
)

type Claims struct {
	UserID uuid.UUID `json:"user_id"`
	jwt.RegisteredClaims
}

func JWTAuthMiddleware(jwtSecret []byte, allowDevAnonymous bool, allowDemoMode bool) func(http.Handler) http.Handler {
	if allowDevAnonymous {
		fmt.Println("WARNING: ALLOW_DEV_ANONYMOUS=true — all JWT authentication is bypassed. NEVER use in production.")
	}
	if allowDemoMode {
		fmt.Println("[SECURITY WARNING]: Server starting in DEMO MODE (ALLOW_DEMO_MODE=true). Unauthenticated visitors can view real active company reports in READ-ONLY mode.")
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			authHeader := r.Header.Get("Authorization")
			if authHeader == "" || !strings.HasPrefix(authHeader, "Bearer ") {
				if allowDevAnonymous {
					ctx := context.WithValue(r.Context(), UserIDKey, uuid.Nil)
					next.ServeHTTP(w, r.WithContext(ctx))
					return
				}
				if allowDemoMode {
					if r.Method == http.MethodGet || r.Method == http.MethodHead || r.Method == http.MethodOptions {
						ctx := context.WithValue(r.Context(), UserIDKey, uuid.Nil)
						ctx = context.WithValue(ctx, IsDemoKey, true)
						next.ServeHTTP(w, r.WithContext(ctx))
						return
					}
					w.Header().Set("Content-Type", "application/json")
					w.WriteHeader(http.StatusForbidden)
					json.NewEncoder(w).Encode(map[string]string{
						"error":   "demo_read_only",
						"message": "Demo mode is read-only. Please log in to perform write operations.",
					})
					return
				}
				http.Error(w, "Unauthorized: missing token", http.StatusUnauthorized)
				return
			}

			tokenStr := strings.TrimPrefix(authHeader, "Bearer ")
			claims := &Claims{}

			token, err := jwt.ParseWithClaims(tokenStr, claims, func(t *jwt.Token) (any, error) {
				if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok {
					return nil, fmt.Errorf("unexpected signing method: %v", t.Header["alg"])
				}
				return jwtSecret, nil
			})

			if err != nil || !token.Valid {
				http.Error(w, "Unauthorized: invalid token", http.StatusUnauthorized)
				return
			}

			ctx := context.WithValue(r.Context(), UserIDKey, claims.UserID)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

func GenerateJWTToken(userID uuid.UUID, jwtSecret []byte, duration time.Duration) (string, error) {
	claims := &Claims{
		UserID: userID,
		RegisteredClaims: jwt.RegisteredClaims{
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(duration)),
			IssuedAt:  jwt.NewNumericDate(time.Now()),
		},
	}
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	return token.SignedString(jwtSecret)
}
