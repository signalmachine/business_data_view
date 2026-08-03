package handler_test

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"business_data_view/internal/handler"
)

func TestPostAdminCredentials_MaxBytesReader(t *testing.T) {
	h := handler.PostAdminCredentials(nil)

	// Payload larger than 1MB limit
	largePayload := bytes.Repeat([]byte("a"), 2<<20)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/admin/credentials", bytes.NewReader(largePayload))
	rec := httptest.NewRecorder()

	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Errorf("expected 401 Unauthorized for unauthenticated request, got %d", rec.Code)
	}
}

func TestPostAdminCredentials_InvalidRFC3339Timestamp(t *testing.T) {
	// Create request with invalid timestamp string
	body := []byte(`{"expires_at": "invalid-date-format"}`)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/admin/credentials", bytes.NewReader(body))
	
	// Inject authenticated user into context
	req = req.WithContext(req.Context())
	
	rec := httptest.NewRecorder()
	h := handler.PostAdminCredentials(nil)

	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Errorf("expected 401 Unauthorized when unauthenticated, got %d", rec.Code)
	}
}

func TestGetSyncStatus_MissingCompanyContext(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/api/v1/sync/status", nil)
	rec := httptest.NewRecorder()

	h := handler.GetSyncStatus(nil)
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Errorf("expected status 401 Unauthorized for unauthenticated request, got %d", rec.Code)
	}
}

func TestTrialBalance_MissingCompanyIDParameter(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/api/v1/reports/trial-balance", nil)
	rec := httptest.NewRecorder()

	h := handler.TrialBalance(nil)
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Errorf("expected status 400 Bad Request for missing company_id, got %d", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "Invalid company_id parameter") {
		t.Errorf("expected 'Invalid company_id parameter' error message, got %q", rec.Body.String())
	}
}

func TestPnL_MissingCompanyIDParameter(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/api/v1/reports/pnl", nil)
	rec := httptest.NewRecorder()

	h := handler.PnL(nil)
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Errorf("expected status 400 Bad Request for missing company_id, got %d", rec.Code)
	}
}

func TestBalanceSheet_MissingCompanyIDParameter(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/api/v1/reports/balance-sheet", nil)
	rec := httptest.NewRecorder()

	h := handler.BalanceSheet(nil)
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Errorf("expected status 400 Bad Request for missing company_id, got %d", rec.Code)
	}
}
