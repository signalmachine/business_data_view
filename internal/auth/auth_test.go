package auth_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"business_data_view/internal/auth"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

func TestJWTAuthMiddleware(t *testing.T) {
	secret := []byte("test-secret-key-12345")
	validUserID := uuid.MustParse("11111111-2222-3333-4444-555555555555")

	// Generate valid token
	validClaims := &auth.Claims{
		UserID: validUserID,
		RegisteredClaims: jwt.RegisteredClaims{
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(1 * time.Hour)),
		},
	}
	validToken := jwt.NewWithClaims(jwt.SigningMethodHS256, validClaims)
	validTokenStr, err := validToken.SignedString(secret)
	if err != nil {
		t.Fatalf("failed to sign test token: %v", err)
	}

	// Generate expired token
	expiredClaims := &auth.Claims{
		UserID: validUserID,
		RegisteredClaims: jwt.RegisteredClaims{
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(-1 * time.Hour)),
		},
	}
	expiredToken := jwt.NewWithClaims(jwt.SigningMethodHS256, expiredClaims)
	expiredTokenStr, err := expiredToken.SignedString(secret)
	if err != nil {
		t.Fatalf("failed to sign expired test token: %v", err)
	}

	// Token with wrong secret
	wrongSecretTokenStr, err := validToken.SignedString([]byte("wrong-secret-key"))
	if err != nil {
		t.Fatalf("failed to sign token with wrong secret: %v", err)
	}

	tests := []struct {
		name              string
		method            string
		authHeader        string
		allowDevAnonymous bool
		allowDemoMode     bool
		wantStatus        int
		wantUserID        uuid.UUID
	}{
		{
			name:              "Valid Bearer Token",
			method:            http.MethodGet,
			authHeader:        "Bearer " + validTokenStr,
			allowDevAnonymous: false,
			allowDemoMode:     false,
			wantStatus:        http.StatusOK,
			wantUserID:        validUserID,
		},
		{
			name:              "Missing Header (Dev Anonymous Disallowed)",
			method:            http.MethodGet,
			authHeader:        "",
			allowDevAnonymous: false,
			allowDemoMode:     false,
			wantStatus:        http.StatusUnauthorized,
		},
		{
			name:              "Missing Header (Dev Anonymous Allowed)",
			method:            http.MethodGet,
			authHeader:        "",
			allowDevAnonymous: true,
			allowDemoMode:     false,
			wantStatus:        http.StatusOK,
			wantUserID:        uuid.Nil,
		},
		{
			name:              "Missing Header (Demo Mode Allowed - GET)",
			method:            http.MethodGet,
			authHeader:        "",
			allowDevAnonymous: false,
			allowDemoMode:     true,
			wantStatus:        http.StatusOK,
			wantUserID:        uuid.Nil,
		},
		{
			name:              "Missing Header (Demo Mode Allowed - POST Forbidden)",
			method:            http.MethodPost,
			authHeader:        "",
			allowDevAnonymous: false,
			allowDemoMode:     true,
			wantStatus:        http.StatusForbidden,
		},
		{
			name:              "Malformed Header Format",
			method:            http.MethodGet,
			authHeader:        "Token " + validTokenStr,
			allowDevAnonymous: false,
			allowDemoMode:     false,
			wantStatus:        http.StatusUnauthorized,
		},
		{
			name:              "Expired Token",
			method:            http.MethodGet,
			authHeader:        "Bearer " + expiredTokenStr,
			allowDevAnonymous: false,
			allowDemoMode:     false,
			wantStatus:        http.StatusUnauthorized,
		},
		{
			name:              "Invalid Signature Token",
			method:            http.MethodGet,
			authHeader:        "Bearer " + wrongSecretTokenStr,
			allowDevAnonymous: false,
			allowDemoMode:     false,
			wantStatus:        http.StatusUnauthorized,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var capturedCtx context.Context
			nextHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				capturedCtx = r.Context()
				w.WriteHeader(http.StatusOK)
			})

			middleware := auth.JWTAuthMiddleware(secret, tt.allowDevAnonymous, tt.allowDemoMode)
			handler := middleware(nextHandler)

			method := tt.method
			if method == "" {
				method = http.MethodGet
			}
			req := httptest.NewRequest(method, "/api/v1/reports/trial-balance", nil)
			if tt.authHeader != "" {
				req.Header.Set("Authorization", tt.authHeader)
			}
			rec := httptest.NewRecorder()

			handler.ServeHTTP(rec, req)

			if rec.Code != tt.wantStatus {
				t.Errorf("status = %d, want %d", rec.Code, tt.wantStatus)
			}

			if tt.wantStatus == http.StatusOK {
				userID, ok := capturedCtx.Value(auth.UserIDKey).(uuid.UUID)
				if !ok {
					t.Errorf("expected UserID in context, but not found")
				} else if userID != tt.wantUserID {
					t.Errorf("got UserID = %s, want %s", userID, tt.wantUserID)
				}
			}
		})
	}
}

func TestConnectorAuthMiddleware_MissingHeader(t *testing.T) {
	middleware := auth.ConnectorAuthMiddleware(nil)
	nextHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	handler := middleware(nextHandler)

	req := httptest.NewRequest(http.MethodPost, "/api/v1/vouchers", nil)
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Errorf("expected status 401 Unauthorized for missing API key, got %d", rec.Code)
	}
}

func TestConnectorAuthMiddleware_InvalidKeyWithNilPool(t *testing.T) {
	middleware := auth.ConnectorAuthMiddleware(nil)
	nextHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	handler := middleware(nextHandler)

	req := httptest.NewRequest(http.MethodPost, "/api/v1/vouchers", nil)
	req.Header.Set("X-Connector-API-Key", "invalid-key")
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusInternalServerError {
		t.Errorf("expected status 500 Internal Server Error when pool is nil during key lookup, got %d", rec.Code)
	}
}

func TestCompanyIDKeyConstant(t *testing.T) {
	if string(auth.CompanyIDKey) != "company_id" {
		t.Errorf("expected CompanyIDKey to be 'company_id', got %q", auth.CompanyIDKey)
	}
}

func TestGenerateJWTToken(t *testing.T) {
	secret := []byte("super-secret-key-12345")
	userID := uuid.New()

	tokenStr, err := auth.GenerateJWTToken(userID, secret, 1*time.Hour)
	if err != nil {
		t.Fatalf("GenerateJWTToken failed: %v", err)
	}

	if tokenStr == "" {
		t.Fatalf("expected non-empty token string")
	}

	// Validate generated token
	parsedToken, err := jwt.ParseWithClaims(tokenStr, &auth.Claims{}, func(token *jwt.Token) (interface{}, error) {
		return secret, nil
	})

	if err != nil || !parsedToken.Valid {
		t.Fatalf("parsed generated token is invalid: %v", err)
	}

	claims, ok := parsedToken.Claims.(*auth.Claims)
	if !ok || claims.UserID != userID {
		t.Errorf("expected claims UserID = %s, got %v", userID, claims.UserID)
	}
}

func TestLogCredentialEvent_NilPool(t *testing.T) {
	// Must not panic when pool is nil
	auth.LogCredentialEvent(context.Background(), nil, "dummy-hash", "issued", map[string]any{"test": true})
}

func TestClearKeyCache(t *testing.T) {
	auth.ClearKeyCache()
}

func TestConnectorAuthMiddleware_PreBinding(t *testing.T) {
	middleware := auth.ConnectorAuthMiddleware(nil)
	var capturedUserID uuid.UUID
	var capturedCompID uuid.UUID
	nextHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if uid, ok := r.Context().Value(auth.UserIDKey).(uuid.UUID); ok {
			capturedUserID = uid
		}
		if cid, ok := r.Context().Value(auth.CompanyIDKey).(uuid.UUID); ok {
			capturedCompID = cid
		}
		w.WriteHeader(http.StatusOK)
	})

	handler := middleware(nextHandler)

	req := httptest.NewRequest(http.MethodPost, "/api/v1/companies", nil)
	req.Header.Set("X-Connector-API-Key", "test-prebound-key")
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	// Since pool is nil and key is not cached, middleware returns 500 without panic
	if rec.Code != http.StatusInternalServerError {
		t.Errorf("expected status 500 when pool is nil, got %d", rec.Code)
	}
	_ = capturedUserID
	_ = capturedCompID
}

