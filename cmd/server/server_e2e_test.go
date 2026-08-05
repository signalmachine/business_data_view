//go:build e2e
// +build e2e

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"business_data_view/internal/auth"
	"business_data_view/internal/multisource"
	"business_data_view/internal/tallywire"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestE2E_MultiSourceVoucherPayloadPipeline(t *testing.T) {
	stripeVch, err := multisource.BuildStripeChargeVoucher("ch_e2e_100", "2026-04-15", "100.00", "E2E Customer")
	if err != nil {
		t.Fatalf("failed to build Stripe voucher: %v", err)
	}

	shopifyVch, err := multisource.BuildShopifyOrderVoucher("order_e2e_200", "2026-04-15", "500.00", "25.00", "42.00")
	if err != nil {
		t.Fatalf("failed to build Shopify voucher: %v", err)
	}

	bankVch, err := multisource.BuildBankFeedVoucher("tx_e2e_300", "2026-04-15", "1500.00", "inflow", "HDFC Bank", "Party Settlement")
	if err != nil {
		t.Fatalf("failed to build Bank Feed voucher: %v", err)
	}

	payload := struct {
		Vouchers []tallywire.VoucherEntry `json:"vouchers"`
	}{
		Vouchers: []tallywire.VoucherEntry{stripeVch, shopifyVch, bankVch},
	}

	bodyBytes, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("failed to marshal payload: %v", err)
	}

	connStr := os.Getenv("TEST_DATABASE_URL")
	var pool *pgxpool.Pool
	if connStr != "" {
		p, err := pgxpool.New(context.Background(), connStr)
		if err == nil && p.Ping(context.Background()) == nil {
			pool = p
			defer pool.Close()
		}
	}

	companyID := uuid.New()
	if pool != nil {
		userID := uuid.New()
		_, _ = pool.Exec(context.Background(), `INSERT INTO tally.users (id, email, password_hash, full_name, is_admin) VALUES ($1, $2, 'hash', 'E2E User', false) ON CONFLICT (id) DO NOTHING`, userID, userID.String()+"@example.com")
		_, _ = pool.Exec(context.Background(), `INSERT INTO tally.companies (company_id, owner_user_id, tally_guid, display_name, is_active) VALUES ($1, $2, $3, 'E2E Company', true) ON CONFLICT (company_id) DO NOTHING`, companyID, userID, companyID.String())
	}

	handler := handlePostVouchers(pool)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/vouchers", bytes.NewBuffer(bodyBytes))
	ctx := context.WithValue(req.Context(), auth.CompanyIDKey, companyID)
	req = req.WithContext(ctx)

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if pool != nil {
		if rec.Code != http.StatusOK {
			t.Errorf("expected 200 OK status when DB pool is initialized in E2E pipeline test, got %d. Body: %s", rec.Code, rec.Body.String())
		}
		var resp map[string]any
		if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
			t.Fatalf("failed to decode response JSON: %v", err)
		}
		if resp["status"] != "success" && resp["status"] != "ok" {
			t.Errorf("expected status 'success' or 'ok', got %v", resp["status"])
		}
	} else {
		// Since pool is nil in unit/e2e harness without live DB, expect 500 DB error on pool access
		if rec.Code != http.StatusInternalServerError {
			t.Errorf("expected 500 status when DB pool is uninitialized in API pipeline test, got %d", rec.Code)
		}
	}
}

func TestE2E_AIDigestFallbackPipeline(t *testing.T) {
	handler := handleAIDigest()

	reqPayload := map[string]string{
		"anomaly_json": `[{"category":"Cash Statutory Threshold","severity":"HIGH","description":"E2E Test violation"}]`,
	}
	bodyBytes, _ := json.Marshal(reqPayload)

	req := httptest.NewRequest(http.MethodPost, "/api/v1/ai/digest", bytes.NewBuffer(bodyBytes))
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusServiceUnavailable {
		t.Errorf("expected status 503 Service Unavailable for unconfigured AI digest in E2E pipeline, got %d", rec.Code)
	}
}
