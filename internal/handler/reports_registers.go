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

type dayBookEntryDTO struct {
	VoucherGUID     string `json:"voucher_guid"`
	Date            string `json:"date"`
	VoucherNumber   string `json:"voucher_number"`
	VoucherType     string `json:"voucher_type"`
	PartyLedgerName string `json:"party_ledger_name"`
	PartyLedgerGUID string `json:"party_ledger_guid"`
	Amount          string `json:"amount"`
	Narration       string `json:"narration"`
}

type cashBankBookEntryDTO struct {
	VoucherGUID     string `json:"voucher_guid"`
	Date            string `json:"date"`
	VoucherNumber   string `json:"voucher_number"`
	VoucherType     string `json:"voucher_type"`
	BankCashLedger  string `json:"bank_cash_ledger"`
	CashFlowAmount  string `json:"cash_flow_amount"`
	LineNarration   string `json:"line_narration"`
}

func DayBook(pool *pgxpool.Pool) http.HandlerFunc {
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

		var items []dayBookEntryDTO
		err = store.WithTenantTx(r.Context(), pool, companyID, func(tx pgx.Tx) error {
			rows, queryErr := tx.Query(r.Context(), `
				SELECT voucher_guid::text, vch_date::text, voucher_number, voucher_type, COALESCE(party_ledger, 'Unspecified'), COALESCE(party_ledger_guid::text, ''), amount::text, COALESCE(narration, '')
				FROM reports.daybook
				WHERE company_id = $1
				ORDER BY vch_date DESC, voucher_number
				LIMIT 500
			`, companyID)
			if queryErr != nil {
				return queryErr
			}
			defer rows.Close()

			for rows.Next() {
				var item dayBookEntryDTO
				var amtStr string
				if err := rows.Scan(&item.VoucherGUID, &item.Date, &item.VoucherNumber, &item.VoucherType, &item.PartyLedgerName, &item.PartyLedgerGUID, &amtStr, &item.Narration); err != nil {
					return err
				}
				var amtDec apd.Decimal
				_, cond, err := amtDec.SetString(amtStr)
				if err != nil || cond.Any() {
					return fmt.Errorf("invalid daybook amount decimal string %q (cond: %v): %w", amtStr, cond, err)
				}
				item.Amount = formatAmountDec(&amtDec)
				items = append(items, item)
			}
			return rows.Err()
		})

		if err != nil {
			log.Printf("[DayBook Query Error]: %v", err)
			http.Error(w, "Internal server error", http.StatusInternalServerError)
			return
		}

		if items == nil {
			items = []dayBookEntryDTO{}
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"data": items})
	}
}

func CashBankBooks(pool *pgxpool.Pool) http.HandlerFunc {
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

		var items []cashBankBookEntryDTO
		err = store.WithTenantTx(r.Context(), pool, companyID, func(tx pgx.Tx) error {
			rows, queryErr := tx.Query(r.Context(), `
				SELECT voucher_guid::text, vch_date::text, voucher_number, voucher_type, bank_cash_ledger, cash_flow_amount::text, COALESCE(line_narration, '')
				FROM reports.cash_bank_books
				WHERE company_id = $1
				ORDER BY vch_date DESC, voucher_number
				LIMIT 500
			`, companyID)
			if queryErr != nil {
				return queryErr
			}
			defer rows.Close()

			for rows.Next() {
				var item cashBankBookEntryDTO
				var amtStr string
				if err := rows.Scan(&item.VoucherGUID, &item.Date, &item.VoucherNumber, &item.VoucherType, &item.BankCashLedger, &amtStr, &item.LineNarration); err != nil {
					return err
				}
				var amtDec apd.Decimal
				_, cond, err := amtDec.SetString(amtStr)
				if err != nil || cond.Any() {
					return fmt.Errorf("invalid cash_bank_books amount decimal string %q (cond: %v): %w", amtStr, cond, err)
				}
				item.CashFlowAmount = formatAmountDec(&amtDec)
				items = append(items, item)
			}
			return rows.Err()
		})

		if err != nil {
			log.Printf("[CashBankBooks Query Error]: %v", err)
			http.Error(w, "Internal server error", http.StatusInternalServerError)
			return
		}

		if items == nil {
			items = []cashBankBookEntryDTO{}
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"data": items})
	}
}

func SalesRegister(pool *pgxpool.Pool) http.HandlerFunc {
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

		var items []dayBookEntryDTO
		err = store.WithTenantTx(r.Context(), pool, companyID, func(tx pgx.Tx) error {
			rows, queryErr := tx.Query(r.Context(), `
				SELECT voucher_guid::text, vch_date::text, voucher_number, voucher_type, COALESCE(party_ledger, 'Unspecified'), COALESCE(party_ledger_guid::text, ''), amount::text, COALESCE(narration, '')
				FROM reports.sales_register
				WHERE company_id = $1
				ORDER BY vch_date DESC, voucher_number
				LIMIT 500
			`, companyID)
			if queryErr != nil {
				return queryErr
			}
			defer rows.Close()

			for rows.Next() {
				var item dayBookEntryDTO
				var amtStr string
				if err := rows.Scan(&item.VoucherGUID, &item.Date, &item.VoucherNumber, &item.VoucherType, &item.PartyLedgerName, &item.PartyLedgerGUID, &amtStr, &item.Narration); err != nil {
					return err
				}
				var amtDec apd.Decimal
				_, cond, err := amtDec.SetString(amtStr)
				if err != nil || cond.Any() {
					return fmt.Errorf("invalid sales_register amount decimal string %q (cond: %v): %w", amtStr, cond, err)
				}
				item.Amount = formatAmountDec(&amtDec)
				items = append(items, item)
			}
			return rows.Err()
		})

		if err != nil {
			log.Printf("[SalesRegister Query Error]: %v", err)
			http.Error(w, "Internal server error", http.StatusInternalServerError)
			return
		}

		if items == nil {
			items = []dayBookEntryDTO{}
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"data": items})
	}
}

func PurchaseRegister(pool *pgxpool.Pool) http.HandlerFunc {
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

		var items []dayBookEntryDTO
		err = store.WithTenantTx(r.Context(), pool, companyID, func(tx pgx.Tx) error {
			rows, queryErr := tx.Query(r.Context(), `
				SELECT voucher_guid::text, vch_date::text, voucher_number, voucher_type, COALESCE(party_ledger, 'Unspecified'), COALESCE(party_ledger_guid::text, ''), amount::text, COALESCE(narration, '')
				FROM reports.purchase_register
				WHERE company_id = $1
				ORDER BY vch_date DESC, voucher_number
				LIMIT 500
			`, companyID)
			if queryErr != nil {
				return queryErr
			}
			defer rows.Close()

			for rows.Next() {
				var item dayBookEntryDTO
				var amtStr string
				if err := rows.Scan(&item.VoucherGUID, &item.Date, &item.VoucherNumber, &item.VoucherType, &item.PartyLedgerName, &item.PartyLedgerGUID, &amtStr, &item.Narration); err != nil {
					return err
				}
				var amtDec apd.Decimal
				_, cond, err := amtDec.SetString(amtStr)
				if err != nil || cond.Any() {
					return fmt.Errorf("invalid purchase_register amount decimal string %q (cond: %v): %w", amtStr, cond, err)
				}
				item.Amount = formatAmountDec(&amtDec)
				items = append(items, item)
			}
			return rows.Err()
		})

		if err != nil {
			log.Printf("[PurchaseRegister Query Error]: %v", err)
			http.Error(w, "Internal server error", http.StatusInternalServerError)
			return
		}

		if items == nil {
			items = []dayBookEntryDTO{}
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"data": items})
	}
}
