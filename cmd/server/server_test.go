package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"business_data_view/internal/auth"
	"business_data_view/internal/tallywire"

	"github.com/google/uuid"
)

func TestHandlePostVouchers_Unauthorized(t *testing.T) {
	handler := handlePostVouchers(nil)

	req := httptest.NewRequest(http.MethodPost, "/api/v1/vouchers", bytes.NewBufferString(`{"vouchers":[]}`))
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Errorf("expected status 401 Unauthorized for unauthenticated request, got %d", rec.Code)
	}
}

func TestHandlePostVouchers_InvalidJSON(t *testing.T) {
	handler := handlePostVouchers(nil)

	companyID := uuid.New()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/vouchers", bytes.NewBufferString(`invalid json`))
	ctx := context.WithValue(req.Context(), auth.CompanyIDKey, companyID)
	req = req.WithContext(ctx)

	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Errorf("expected status 400 Bad Request for invalid JSON, got %d", rec.Code)
	}
}

func TestHandlePostMasters_PayloadParsing(t *testing.T) {
	companyID := uuid.New()

	tests := []struct {
		name       string
		handler    http.HandlerFunc
		endpoint   string
		validBody  string
		invalidBody string
	}{
		{
			name:        "Post Ledgers Handler",
			handler:     handlePostLedgers(nil),
			endpoint:    "/api/v1/masters/ledgers",
			validBody:   `{"ledgers":[{"name":"Sales Revenue","parent_group":"Sales Accounts"}]}`,
			invalidBody: `{invalid}`,
		},
		{
			name:        "Post Stock Items Handler",
			handler:     handlePostStockItems(nil),
			endpoint:    "/api/v1/masters/stock-items",
			validBody:   `{"stock_items":[{"name":"Item A","base_units":"Pcs"}]}`,
			invalidBody: `{invalid}`,
		},
		{
			name:        "Post Groups Handler",
			handler:     handlePostGroups(nil),
			endpoint:    "/api/v1/masters/groups",
			validBody:   `{"groups":[{"name":"Sundry Debtors","parent":"Current Assets"}]}`,
			invalidBody: `{invalid}`,
		},
		{
			name:        "Post Godowns Handler",
			handler:     handlePostGodowns(nil),
			endpoint:    "/api/v1/masters/godowns",
			validBody:   `{"godowns":[{"name":"Main Location"}]}`,
			invalidBody: `{invalid}`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name+" Unauthorized", func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, tt.endpoint, bytes.NewBufferString(tt.validBody))
			rec := httptest.NewRecorder()
			tt.handler.ServeHTTP(rec, req)

			if rec.Code != http.StatusUnauthorized {
				t.Errorf("expected status 401 Unauthorized, got %d", rec.Code)
			}
		})

		t.Run(tt.name+" Invalid JSON", func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, tt.endpoint, bytes.NewBufferString(tt.invalidBody))
			ctx := context.WithValue(req.Context(), auth.CompanyIDKey, companyID)
			req = req.WithContext(ctx)
			rec := httptest.NewRecorder()

			tt.handler.ServeHTTP(rec, req)

			if rec.Code != http.StatusBadRequest {
				t.Errorf("expected status 400 Bad Request, got %d", rec.Code)
			}
		})
	}
}

func TestVoucherDTOJSONSerialization(t *testing.T) {
	vch := tallywire.VoucherEntry{
		TallyGUID:     "vch-test-1",
		VoucherNumber: "INV-001",
		VoucherType:   "Sales",
		VchDate:       "2026-04-15",
		FiscalYear:    "FY2027",
		Amount:        "1000.00",
		Lines: []tallywire.LedgerLine{
			{LedgerName: "Party A", Amount: "1000.00", Side: "debit", IsDeemedPositive: true},
			{LedgerName: "Sales Revenue", Amount: "1000.00", Side: "credit", IsDeemedPositive: false},
		},
	}

	data, err := json.Marshal(vch)
	if err != nil {
		t.Fatalf("failed to marshal VoucherEntry: %v", err)
	}

	var decoded tallywire.VoucherEntry
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("failed to unmarshal VoucherEntry: %v", err)
	}

	if decoded.TallyGUID != vch.TallyGUID || len(decoded.Lines) != 2 {
		t.Errorf("decoded VoucherEntry mismatch: %+v", decoded)
	}
}

func TestHandlePostCompanies_UnauthorizedAndInvalidJSON(t *testing.T) {
	handler := handlePostCompanies(nil)

	// Unauthorized (missing CompanyIDKey context)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/masters/companies", bytes.NewBufferString(`{"companies":[]}`))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("expected 401 Unauthorized, got %d", rec.Code)
	}

	// Invalid JSON
	companyID := uuid.New()
	req = httptest.NewRequest(http.MethodPost, "/api/v1/masters/companies", bytes.NewBufferString(`{invalid}`))
	ctx := context.WithValue(req.Context(), auth.CompanyIDKey, companyID)
	req = req.WithContext(ctx)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("expected 400 Bad Request, got %d", rec.Code)
	}
}

func TestHandlePostCompanies_PreDiscoveryUnboundCredential(t *testing.T) {
	handler := handlePostCompanies(nil)

	// Pre-discovery context: CompanyIDKey is uuid.Nil, UserIDKey is valid user
	userID := uuid.New()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/masters/companies", bytes.NewBufferString(`{"companies":[]}`))
	ctx := context.WithValue(req.Context(), auth.CompanyIDKey, uuid.Nil)
	ctx = context.WithValue(ctx, auth.UserIDKey, userID)
	req = req.WithContext(ctx)

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	// With nil pool, it should reach pool check and return 500 Internal Server Error, NOT 401 Unauthorized
	if rec.Code != http.StatusInternalServerError {
		t.Errorf("expected 500 InternalServerError for nil pool in pre-discovery state, got %d", rec.Code)
	}
}

func TestHandlePostTombstones_UnauthorizedAndInvalidJSON(t *testing.T) {
	handler := handlePostTombstones(nil)

	// Unauthorized
	req := httptest.NewRequest(http.MethodPost, "/api/v1/sync/tombstones", bytes.NewBufferString(`{}`))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("expected 401 Unauthorized, got %d", rec.Code)
	}

	// Invalid JSON
	companyID := uuid.New()
	req = httptest.NewRequest(http.MethodPost, "/api/v1/sync/tombstones", bytes.NewBufferString(`{invalid}`))
	ctx := context.WithValue(req.Context(), auth.CompanyIDKey, companyID)
	req = req.WithContext(ctx)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("expected 400 Bad Request, got %d", rec.Code)
	}
}

func TestHandleReports_InvalidCompanyID(t *testing.T) {
	reportHandlers := []struct {
		name    string
		handler http.HandlerFunc
		path    string
	}{
		{"Trial Balance", handleTrialBalance(nil), "/api/v1/reports/trial-balance?company_id=invalid"},
		{"PnL", handlePnL(nil), "/api/v1/reports/pnl?company_id=invalid"},
		{"Balance Sheet", handleBalanceSheet(nil), "/api/v1/reports/balance-sheet?company_id=invalid"},
		{"Anomalies", handleAnomalies(nil), "/api/v1/anomalies?company_id=invalid"},
	}

	for _, rh := range reportHandlers {
		t.Run(rh.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, rh.path, nil)
			rec := httptest.NewRecorder()
			rh.handler.ServeHTTP(rec, req)

			if rec.Code != http.StatusBadRequest {
				t.Errorf("expected status 400 Bad Request for invalid company_id parameter, got %d", rec.Code)
			}
		})
	}
}

func TestHandleAIDigest_FallbackResponse(t *testing.T) {
	handler := handleAIDigest()

	req := httptest.NewRequest(http.MethodPost, "/api/v1/ai/digest", bytes.NewBufferString(`{"anomaly_json":"[]"}`))
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusServiceUnavailable {
		t.Errorf("expected status 503 Service Unavailable for unconfigured AI digest, got %d", rec.Code)
	}
}

func TestHandleAIDigest_InvalidJSONPayload(t *testing.T) {
	handler := handleAIDigest()

	req := httptest.NewRequest(http.MethodPost, "/api/v1/ai/digest", bytes.NewBufferString(`{"anomaly_json":"{not valid json"}`))
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Errorf("expected status 400 Bad Request for invalid anomaly_json, got %d", rec.Code)
	}
}

func TestHandlePostVouchers_PayloadTooLarge(t *testing.T) {
	handler := handlePostVouchers(nil)
	companyID := uuid.New()

	// Generate a payload exceeding 32MB max bytes limit
	largePadding := bytes.Repeat([]byte("a"), 33*1024*1024)
	reqBody := bytes.NewBuffer(append([]byte(`{"vouchers":[], "padding":"`), append(largePadding, []byte(`"}`)...)...))

	req := httptest.NewRequest(http.MethodPost, "/api/v1/vouchers", reqBody)
	ctx := context.WithValue(req.Context(), auth.CompanyIDKey, companyID)
	req = req.WithContext(ctx)

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	// http.MaxBytesReader causes json.Decode to return a MaxBytesError which is returned as Bad Request 400
	if rec.Code != http.StatusBadRequest && rec.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("expected status 400 or 413 for oversized payload, got %d", rec.Code)
	}
}

func TestHandleReports_NilPoolHandling(t *testing.T) {
	t.Setenv("ALLOW_DEV_ANONYMOUS", "true")
	companyID := uuid.New()
	userID := uuid.New()
	reportHandlers := []struct {
		name string
		path string
		h    http.HandlerFunc
	}{
		{"Trial Balance", "/api/v1/reports/trial-balance?company_id=" + companyID.String(), handleTrialBalance(nil)},
		{"PnL", "/api/v1/reports/pnl?company_id=" + companyID.String(), handlePnL(nil)},
		{"Balance Sheet", "/api/v1/reports/balance-sheet?company_id=" + companyID.String(), handleBalanceSheet(nil)},
		{"Anomalies", "/api/v1/anomalies?company_id=" + companyID.String(), handleAnomalies(nil)},
		{"Sync Status", "/api/v1/sync/status?company_id=" + companyID.String(), handleGetSyncStatus(nil)},
	}

	for _, rh := range reportHandlers {
		t.Run(rh.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, rh.path, nil)
			ctx := context.WithValue(req.Context(), auth.CompanyIDKey, companyID)
			ctx = context.WithValue(ctx, auth.UserIDKey, userID)
			req = req.WithContext(ctx)

			rec := httptest.NewRecorder()
			rh.h.ServeHTTP(rec, req)

			if rec.Code != http.StatusInternalServerError {
				t.Errorf("expected status 500 Internal Server Error when pool is nil, got %d", rec.Code)
			}
		})
	}
}

func TestHandleAuthLogin_ValidationErrors(t *testing.T) {
	jwtSecret := []byte("secret")
	handler := handleAuthLogin(nil, jwtSecret)

	// Missing Body
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", bytes.NewBufferString(`{invalid}`))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("expected 400 Bad Request for invalid JSON, got %d", rec.Code)
	}

	// Empty Email/Password
	req = httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", bytes.NewBufferString(`{"email":"","password":""}`))
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("expected 400 Bad Request for empty credentials, got %d", rec.Code)
	}
}

func TestHandlePostAdminCredentials_Unauthorized(t *testing.T) {
	handler := handlePostAdminCredentials(nil)

	req := httptest.NewRequest(http.MethodPost, "/api/v1/admin/credentials", bytes.NewBufferString(`{}`))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Errorf("expected 401 Unauthorized for missing user context, got %d", rec.Code)
	}
}

func TestHandleDashboardOverview_InvalidCompanyID(t *testing.T) {
	handler := handleDashboardOverview(nil)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/dashboard/overview?company_id=invalid-uuid", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Errorf("expected 400 Bad Request for invalid company_id, got %d", rec.Code)
	}
}

func TestHandleGetLedgers_InvalidCompanyID(t *testing.T) {
	handler := handleGetLedgers(nil)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/reports/ledgers?company_id=invalid-uuid", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Errorf("expected 400 Bad Request for invalid company_id, got %d", rec.Code)
	}
}

func TestHandleGetVouchers_InvalidCompanyID(t *testing.T) {
	handler := handleGetVouchers(nil)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/reports/vouchers?company_id=invalid-uuid", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Errorf("expected 400 Bad Request for invalid company_id, got %d", rec.Code)
	}
}

func TestHandleAuthStatus_DemoMode(t *testing.T) {
	t.Setenv("ALLOW_DEMO_MODE", "true")

	req := httptest.NewRequest(http.MethodGet, "/api/v1/auth/status", nil)
	rec := httptest.NewRecorder()

	handleAuthStatus(rec, req)

	if rec.Code != http.StatusOK {
		t.Errorf("expected 200 OK for auth status, got %d", rec.Code)
	}
	if !bytes.Contains(rec.Body.Bytes(), []byte(`"demo_mode":true`)) {
		t.Errorf("expected response to contain demo_mode:true, got %s", rec.Body.String())
	}
}

func TestHandleHealthCheck_NilPool(t *testing.T) {
	handler := handleHealth(nil)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/health", nil)
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusServiceUnavailable {
		t.Errorf("expected status 503 Service Unavailable for uninitialized DB pool in health check, got %d", rec.Code)
	}

	if !bytes.Contains(rec.Body.Bytes(), []byte(`"status":"degraded"`)) {
		t.Errorf("expected degraded status message, got %s", rec.Body.String())
	}
}

func TestHandleAuthStatus_StandardMode(t *testing.T) {
	t.Setenv("ALLOW_DEMO_MODE", "false")

	req := httptest.NewRequest(http.MethodGet, "/api/v1/auth/status", nil)
	rec := httptest.NewRecorder()

	handleAuthStatus(rec, req)

	if rec.Code != http.StatusOK {
		t.Errorf("expected 200 OK for auth status, got %d", rec.Code)
	}
	if !bytes.Contains(rec.Body.Bytes(), []byte(`"demo_mode":false`)) {
		t.Errorf("expected response to contain demo_mode:false, got %s", rec.Body.String())
	}
}



