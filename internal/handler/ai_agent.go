package handler

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"

	"business_data_view/internal/agent"
	"business_data_view/internal/auth"
	"business_data_view/internal/store"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func AIDigest() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, 1<<20)

		var req struct {
			AnomalyJSON string `json:"anomaly_json"`
			CompanyID   string `json:"company_id"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "Invalid request body", http.StatusBadRequest)
			return
		}

		if req.AnomalyJSON == "" && req.CompanyID != "" {
			req.AnomalyJSON = fmt.Sprintf(`{"company_id": %q}`, req.CompanyID)
		}

		if req.AnomalyJSON != "" && !json.Valid([]byte(req.AnomalyJSON)) {
			http.Error(w, "Invalid anomaly_json payload: must be valid JSON", http.StatusBadRequest)
			return
		}

		cfg := agent.ConfigFromEnv()
		if cfg.Project == "" {
			http.Error(w, "Service Unavailable: Vertex AI project unconfigured", http.StatusServiceUnavailable)
			return
		}

		agentClient, err := agent.NewClient(r.Context(), cfg)
		if err != nil {
			log.Printf("[AI Digest Error]: Failed to create ADK v2 agent client: %v", err)
			http.Error(w, "Service Unavailable: failed to initialize AI client", http.StatusServiceUnavailable)
			return
		}

		ag, err := agent.New(agentClient, "You are an expert corporate auditor.")
		if err != nil {
			log.Printf("[AI Digest Error]: Failed to construct ADK v2 agent: %v", err)
			http.Error(w, "Service Unavailable: failed to construct AI agent", http.StatusServiceUnavailable)
			return
		}

		prompt := fmt.Sprintf("Analyze the following audit anomaly JSON and generate a concise markdown summary:\n%s", req.AnomalyJSON)

		digest, err := ag.Run(r.Context(), prompt)
		if err != nil || digest == "" {
			log.Printf("[AI Digest Warning]: ADK v2 Vertex AI execution failed: %v", err)
			http.Error(w, "Service Unavailable: AI digest generation failed", http.StatusServiceUnavailable)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]string{
			"digest": digest,
		})
	}
}

func AIInsights(pool *pgxpool.Pool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		rawCompanyID := r.URL.Query().Get("company_id")
		companyID, err := uuid.Parse(rawCompanyID)
		if err != nil {
			http.Error(w, "Invalid company_id parameter", http.StatusBadRequest)
			return
		}

		if pool == nil {
			http.Error(w, "Internal server error", http.StatusInternalServerError)
			return
		}

		userID, ok := r.Context().Value(auth.UserIDKey).(uuid.UUID)
		if !ok || userID == uuid.Nil {
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}
		hasAccess, err := store.ValidateUserCompanyAccess(r.Context(), pool, userID, companyID)
		if err != nil || !hasAccess {
			http.Error(w, "Forbidden", http.StatusForbidden)
			return
		}

		var salesRev, netProf, anomaliesCount string
		err = store.WithTenantTx(r.Context(), pool, companyID, func(tx pgx.Tx) error {
			_ = tx.QueryRow(r.Context(), `SELECT COALESCE(SUM(ABS(closing_balance))::text, '0') FROM reports.trial_balance WHERE company_id = $1 AND parent_group ILIKE '%Sales%'`, companyID).Scan(&salesRev)
			_ = tx.QueryRow(r.Context(), `SELECT COALESCE(SUM(net_amount)::text, '0') FROM reports.pnl WHERE company_id = $1`, companyID).Scan(&netProf)
			_ = tx.QueryRow(r.Context(), `SELECT (SELECT COUNT(*) FROM analytics.gst_tax_mismatch WHERE company_id = $1) + (SELECT COUNT(*) FROM analytics.cash_threshold_violations WHERE company_id = $1)` , companyID).Scan(&anomaliesCount)
			return nil
		})
		if err != nil {
			http.Error(w, "Internal server error", http.StatusInternalServerError)
			return
		}

		cfg := agent.ConfigFromEnv()
		if cfg.Project == "" {
			// Fallback structured insight if Vertex AI isn't configured
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(map[string]any{
				"insights": fmt.Sprintf("Company Financial Summary:\n- Sales Revenue: ₹%s\n- Net Profit: ₹%s\n- Unresolved Compliance Anomalies: %s\n\nRecommendation: Review GST tax mismatches and cash payment thresholds to prevent statutory penalties.", salesRev, netProf, anomaliesCount),
				"status": "ready",
			})
			return
		}

		agentClient, err := agent.NewClient(r.Context(), cfg)
		if err != nil {
			http.Error(w, "Service Unavailable: failed to initialize AI client", http.StatusServiceUnavailable)
			return
		}

		ag, err := agent.New(agentClient, "You are a senior financial analyst providing executive summaries.")
		if err != nil {
			http.Error(w, "Service Unavailable: failed to construct AI agent", http.StatusServiceUnavailable)
			return
		}

		prompt := fmt.Sprintf("Provide an executive financial health analysis for Company %s with Sales ₹%s, Net Profit ₹%s, and %s compliance anomalies.", companyID, salesRev, netProf, anomaliesCount)
		insightsText, err := ag.Run(r.Context(), prompt)
		if err != nil || insightsText == "" {
			insightsText = fmt.Sprintf("Financial Health Summary:\n- Sales Revenue: ₹%s\n- Net Profit: ₹%s\n- Compliance Anomalies: %s", salesRev, netProf, anomaliesCount)
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{
			"insights": insightsText,
			"status":   "ready",
		})
	}
}
