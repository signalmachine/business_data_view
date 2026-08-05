package handler

import (
	"encoding/json"
	"log"
	"net/http"

	"business_data_view/internal/auth"
	"business_data_view/internal/store"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type benfordDigitDTO struct {
	LedgerName           string  `json:"ledger_name"`
	FirstDigit           int     `json:"first_digit"`
	DigitOccurrence      int64   `json:"digit_occurrence"`
	OccurrencePercentage float64 `json:"occurrence_percentage"`
}

type sameDayReversalDTO struct {
	OriginalVoucherGUID string `json:"original_voucher_guid"`
	ReversalVoucherGUID string `json:"reversal_voucher_guid"`
	Date                string `json:"date"`
	LedgerName          string `json:"ledger_name"`
	Amount              string `json:"amount"`
}

type structuredPaymentDTO struct {
	VoucherA        string `json:"voucher_a"`
	VoucherB        string `json:"voucher_b"`
	DateA           string `json:"date_a"`
	DateB           string `json:"date_b"`
	PartyLedgerName string `json:"party_ledger_name"`
	AmountA         string `json:"amount_a"`
	AmountB         string `json:"amount_b"`
	AggregateAmount string `json:"aggregate_amount"`
}

type patternAuditResponseDTO struct {
	BenfordDigits      []benfordDigitDTO      `json:"benford_digits"`
	SameDayReversals   []sameDayReversalDTO   `json:"same_day_reversals"`
	StructuredPayments []structuredPaymentDTO `json:"structured_payments"`
}

func PatternAudits(pool *pgxpool.Pool) http.HandlerFunc {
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

		var resp patternAuditResponseDTO
		resp.BenfordDigits = []benfordDigitDTO{}
		resp.SameDayReversals = []sameDayReversalDTO{}
		resp.StructuredPayments = []structuredPaymentDTO{}

		err = store.WithTenantTx(r.Context(), pool, companyID, func(tx pgx.Tx) error {
			// 1. Benford's Law
			bRows, err := tx.Query(r.Context(), `
				SELECT ledger_name, first_digit, digit_occurrence, occurrence_percentage::float8
				FROM analytics.benfords_law_check
				WHERE company_id = $1
				ORDER BY ledger_name, first_digit
			`, companyID)
			if err == nil {
				defer bRows.Close()
				for bRows.Next() {
					var bd benfordDigitDTO
					if err := bRows.Scan(&bd.LedgerName, &bd.FirstDigit, &bd.DigitOccurrence, &bd.OccurrencePercentage); err == nil {
						resp.BenfordDigits = append(resp.BenfordDigits, bd)
					}
				}
			}

			// 2. Same-Day Reversals
			rRows, err := tx.Query(r.Context(), `
				SELECT original_voucher_guid::text, reversal_voucher_guid::text, vch_date::text, ledger_name, amount::text
				FROM analytics.same_day_reversals
				WHERE company_id = $1
				ORDER BY vch_date DESC
			`, companyID)
			if err == nil {
				defer rRows.Close()
				for rRows.Next() {
					var sdr sameDayReversalDTO
					if err := rRows.Scan(&sdr.OriginalVoucherGUID, &sdr.ReversalVoucherGUID, &sdr.Date, &sdr.LedgerName, &sdr.Amount); err == nil {
						resp.SameDayReversals = append(resp.SameDayReversals, sdr)
					}
				}
			}

			// 3. Structured Payments
			spRows, err := tx.Query(r.Context(), `
				SELECT voucher_a::text, voucher_b::text, date_a::text, date_b::text, party_ledger, amount_a::text, amount_b::text, aggregate_amount::text
				FROM analytics.structured_payments
				WHERE company_id = $1
				ORDER BY date_a DESC
			`, companyID)
			if err == nil {
				defer spRows.Close()
				for spRows.Next() {
					var sp structuredPaymentDTO
					if err := spRows.Scan(&sp.VoucherA, &sp.VoucherB, &sp.DateA, &sp.DateB, &sp.PartyLedgerName, &sp.AmountA, &sp.AmountB, &sp.AggregateAmount); err == nil {
						resp.StructuredPayments = append(resp.StructuredPayments, sp)
					}
				}
			}

			return nil
		})

		if err != nil {
			log.Printf("[PatternAudits Handler Error]: %v", err)
			http.Error(w, "Internal server error", http.StatusInternalServerError)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(resp)
	}
}
