package handler

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"

	"business_data_view/internal/auth"
	"business_data_view/internal/store"

	"github.com/cockroachdb/apd/v3"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type anomalyItemDTO struct {
	Category    string `json:"category"`
	Severity    string `json:"severity"`
	Description string `json:"description"`
}

type tdsSectionDTO struct {
	Section   string  `json:"section"`
	Rate      string  `json:"rate"`
	Deposited float64 `json:"deposited"`
}

type statutorySummaryDTO struct {
	CGSTOutput  float64         `json:"cgst_output"`
	CGSTITC     float64         `json:"cgst_itc"`
	SGSTOutput  float64         `json:"sgst_output"`
	SGSTITC     float64         `json:"sgst_itc"`
	IGSTOutput  float64         `json:"igst_output"`
	IGSTITC     float64         `json:"igst_itc"`
	TDSSections []tdsSectionDTO `json:"tds_sections"`
}

func Anomalies(pool *pgxpool.Pool) http.HandlerFunc {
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

		var items []anomalyItemDTO
		err = store.WithTenantTx(r.Context(), pool, companyID, func(tx pgx.Tx) error {
			// 1. GST Mismatches (HIGH)
			rows1, err := tx.Query(r.Context(), `SELECT party_ledger, mismatch_reason FROM analytics.gst_tax_mismatch WHERE company_id = $1`, companyID)
			if err != nil {
				return fmt.Errorf("gst_tax_mismatch query failed: %w", err)
			}
			defer rows1.Close()
			for rows1.Next() {
				var party, reason string
				if err := rows1.Scan(&party, &reason); err != nil {
					return fmt.Errorf("failed to scan gst_tax_mismatch row: %w", err)
				}
				items = append(items, anomalyItemDTO{
					Category:    "GST Tax Type Mismatch",
					Severity:    "HIGH",
					Description: fmt.Sprintf("Party %s: %s", party, reason),
				})
			}
			if err := rows1.Err(); err != nil {
				return fmt.Errorf("error iterating gst_tax_mismatch rows: %w", err)
			}

			// 2. Cash Statutory Threshold (HIGH)
			rows2, err := tx.Query(r.Context(), `SELECT party_name, total_cash_paid_today::text FROM analytics.cash_threshold_violations WHERE company_id = $1`, companyID)
			if err != nil {
				return fmt.Errorf("cash_threshold_violations query failed: %w", err)
			}
			defer rows2.Close()
			for rows2.Next() {
				var party, amt string
				if err := rows2.Scan(&party, &amt); err != nil {
					return fmt.Errorf("failed to scan cash_threshold_violations row: %w", err)
				}
				items = append(items, anomalyItemDTO{
					Category:    "Cash Statutory Threshold",
					Severity:    "HIGH",
					Description: fmt.Sprintf("Cash payment of ₹%s to party %s exceeds Section 40A(3) threshold (₹10,000)", amt, party),
				})
			}
			if err := rows2.Err(); err != nil {
				return fmt.Errorf("error iterating cash_threshold_violations rows: %w", err)
			}

			// 3. TDS No-PAN Violations (MEDIUM)
			rows3, err := tx.Query(r.Context(), `SELECT vendor_name, effective_tds_rate::text FROM analytics.tds_no_pan_violations WHERE company_id = $1`, companyID)
			if err != nil {
				return fmt.Errorf("tds_no_pan_violations query failed: %w", err)
			}
			defer rows3.Close()
			for rows3.Next() {
				var vendor, rate string
				if err := rows3.Scan(&vendor, &rate); err != nil {
					return fmt.Errorf("failed to scan tds_no_pan_violations row: %w", err)
				}
				items = append(items, anomalyItemDTO{
					Category:    "TDS No-PAN Violation",
					Severity:    "MEDIUM",
					Description: fmt.Sprintf("Vendor %s has no PAN on record but TDS deducted at lower rate (%s%%)", vendor, rate),
				})
			}
			if err := rows3.Err(); err != nil {
				return fmt.Errorf("error iterating tds_no_pan_violations rows: %w", err)
			}

			// 4. Structured Payments (MEDIUM)
			rows4, err := tx.Query(r.Context(), `SELECT party_ledger, aggregate_amount::text FROM analytics.structured_payments WHERE company_id = $1`, companyID)
			if err != nil {
				return fmt.Errorf("structured_payments query failed: %w", err)
			}
			defer rows4.Close()
			for rows4.Next() {
				var party, aggAmt string
				if err := rows4.Scan(&party, &aggAmt); err != nil {
					return fmt.Errorf("failed to scan structured_payments row: %w", err)
				}
				items = append(items, anomalyItemDTO{
					Category:    "Structured Payment Warning",
					Severity:    "MEDIUM",
					Description: fmt.Sprintf("Multiple split cash payments to %s totaling ₹%s within 3 days", party, aggAmt),
				})
			}
			if err := rows4.Err(); err != nil {
				return fmt.Errorf("error iterating structured_payments rows: %w", err)
			}

			// 5. Related Party Proxies (MEDIUM)
			rows5, err := tx.Query(r.Context(), `SELECT vendor_a, vendor_b FROM analytics.related_party_proxies WHERE company_id = $1`, companyID)
			if err != nil {
				return fmt.Errorf("related_party_proxies query failed: %w", err)
			}
			defer rows5.Close()
			for rows5.Next() {
				var va, vb string
				if err := rows5.Scan(&va, &vb); err != nil {
					return fmt.Errorf("failed to scan related_party_proxies row: %w", err)
				}
				items = append(items, anomalyItemDTO{
					Category:    "Related Party Proxy",
					Severity:    "MEDIUM",
					Description: fmt.Sprintf("Vendors %s and %s share duplicate contact phone, PAN, or address", va, vb),
				})
			}
			if err := rows5.Err(); err != nil {
				return fmt.Errorf("error iterating related_party_proxies rows: %w", err)
			}

			// 6. Same-Day Reversals (HIGH)
			rows6, err := tx.Query(r.Context(), `SELECT ledger_name, amount::text FROM analytics.same_day_reversals WHERE company_id = $1`, companyID)
			if err != nil {
				return fmt.Errorf("same_day_reversals query failed: %w", err)
			}
			defer rows6.Close()
			for rows6.Next() {
				var ledgerName, amt string
				if err := rows6.Scan(&ledgerName, &amt); err != nil {
					return fmt.Errorf("failed to scan same_day_reversals row: %w", err)
				}
				items = append(items, anomalyItemDTO{
					Category:    "Same-Day Reversal Warning",
					Severity:    "HIGH",
					Description: fmt.Sprintf("Same-day debit/credit reversal of ₹%s detected on ledger %s", amt, ledgerName),
				})
			}
			if err := rows6.Err(); err != nil {
				return fmt.Errorf("error iterating same_day_reversals rows: %w", err)
			}

			// 7. Benford's Law Anomalies (MEDIUM)
			rows7, err := tx.Query(r.Context(), `SELECT ledger_name, first_digit, occurrence_percentage::text FROM analytics.benfords_law_check WHERE company_id = $1 AND (first_digit = 1 AND occurrence_percentage < 15.0 OR first_digit = 9 AND occurrence_percentage > 20.0)`, companyID)
			if err != nil {
				return fmt.Errorf("benfords_law_check query failed: %w", err)
			}
			defer rows7.Close()
			for rows7.Next() {
				var ledgerName, pct string
				var digit int
				if err := rows7.Scan(&ledgerName, &digit, &pct); err != nil {
					return fmt.Errorf("failed to scan benfords_law_check row: %w", err)
				}
				items = append(items, anomalyItemDTO{
					Category:    "Benford's Law Anomaly",
					Severity:    "MEDIUM",
					Description: fmt.Sprintf("Ledger %s exhibits unusual leading digit %d frequency distribution (%s%%)", ledgerName, digit, pct),
				})
			}
			if err := rows7.Err(); err != nil {
				return fmt.Errorf("error iterating benfords_law_check rows: %w", err)
			}

			return nil
		})

		if err != nil {
			log.Printf("[Anomalies Handler Error]: %v", err)
			http.Error(w, "Internal server error", http.StatusInternalServerError)
			return
		}

		if items == nil {
			items = []anomalyItemDTO{}
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"data": items})
	}
}

func StatutoryAudit(pool *pgxpool.Pool) http.HandlerFunc {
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

		var summary statutorySummaryDTO
		summary.TDSSections = []tdsSectionDTO{}

		err = store.WithTenantTx(r.Context(), pool, companyID, func(tx pgx.Tx) error {
			rows, queryErr := tx.Query(r.Context(), `
				SELECT 
					COALESCE(SUM(CASE WHEN l.tax_subtype = 'gst_cgst' AND vl.side = 'credit' THEN vl.amount ELSE 0 END), 0)::text AS cgst_out,
					COALESCE(SUM(CASE WHEN l.tax_subtype = 'gst_cgst' AND vl.side = 'debit' THEN vl.amount ELSE 0 END), 0)::text AS cgst_in,
					COALESCE(SUM(CASE WHEN l.tax_subtype = 'gst_sgst' AND vl.side = 'credit' THEN vl.amount ELSE 0 END), 0)::text AS sgst_out,
					COALESCE(SUM(CASE WHEN l.tax_subtype = 'gst_sgst' AND vl.side = 'debit' THEN vl.amount ELSE 0 END), 0)::text AS sgst_in,
					COALESCE(SUM(CASE WHEN l.tax_subtype = 'gst_igst' AND vl.side = 'credit' THEN vl.amount ELSE 0 END), 0)::text AS igst_out,
					COALESCE(SUM(CASE WHEN l.tax_subtype = 'gst_igst' AND vl.side = 'debit' THEN vl.amount ELSE 0 END), 0)::text AS igst_in
				FROM tally.voucher_lines vl
				JOIN tally.ledgers l ON vl.company_id = l.company_id AND vl.ledger_guid = l.ledger_guid
				JOIN tally.vouchers v ON vl.company_id = v.company_id AND vl.voucher_guid = v.voucher_guid
				WHERE vl.company_id = $1 AND v.is_deleted = FALSE AND v.is_cancelled = FALSE
			`, companyID)
			if queryErr != nil {
				return queryErr
			}
			defer rows.Close()

			if rows.Next() {
				var cgstOutStr, cgstInStr, sgstOutStr, sgstInStr, igstOutStr, igstInStr string
				if err := rows.Scan(&cgstOutStr, &cgstInStr, &sgstOutStr, &sgstInStr, &igstOutStr, &igstInStr); err != nil {
					return err
				}
				var dec apd.Decimal
				if _, cond, err := dec.SetString(cgstOutStr); err == nil && !cond.Any() {
					summary.CGSTOutput, _ = dec.Float64()
				}
				if _, cond, err := dec.SetString(cgstInStr); err == nil && !cond.Any() {
					summary.CGSTITC, _ = dec.Float64()
				}
				if _, cond, err := dec.SetString(sgstOutStr); err == nil && !cond.Any() {
					summary.SGSTOutput, _ = dec.Float64()
				}
				if _, cond, err := dec.SetString(sgstInStr); err == nil && !cond.Any() {
					summary.SGSTITC, _ = dec.Float64()
				}
				if _, cond, err := dec.SetString(igstOutStr); err == nil && !cond.Any() {
					summary.IGSTOutput, _ = dec.Float64()
				}
				if _, cond, err := dec.SetString(igstInStr); err == nil && !cond.Any() {
					summary.IGSTITC, _ = dec.Float64()
				}
			}

			tdsRows, queryErr := tx.Query(r.Context(), `
				SELECT l.name, SUM(vl.amount)::text
				FROM tally.voucher_lines vl
				JOIN tally.ledgers l ON vl.company_id = l.company_id AND vl.ledger_guid = l.ledger_guid
				JOIN tally.vouchers v ON vl.company_id = v.company_id AND vl.voucher_guid = v.voucher_guid
				WHERE vl.company_id = $1 AND v.is_deleted = FALSE AND (l.tax_subtype = 'tds' OR l.name ILIKE '%TDS%')
				GROUP BY l.name
			`, companyID)
			if queryErr == nil {
				defer tdsRows.Close()
				for tdsRows.Next() {
					var lname, amtStr string
					if err := tdsRows.Scan(&lname, &amtStr); err == nil {
						var dec apd.Decimal
						if _, cond, err := dec.SetString(amtStr); err == nil && !cond.Any() {
							fval, _ := dec.Float64()
							summary.TDSSections = append(summary.TDSSections, tdsSectionDTO{
								Section:   lname,
								Rate:      "Standard Rate",
								Deposited: fval,
							})
						}
					}
				}
			}

			return nil
		})

		if err != nil {
			log.Printf("[StatutoryAudit Error]: %v", err)
			http.Error(w, "Internal server error", http.StatusInternalServerError)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(summary)
	}
}
