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

type ledgerDTO struct {
	Name           string `json:"name"`
	Parent         string `json:"parent"`
	PAN            string `json:"pan"`
	OpeningBalance string `json:"opening_balance"`
	ClosingBalance string `json:"closing_balance"`
}

type ledgerVoucherEntryDTO struct {
	LedgerGUID      string `json:"ledger_guid"`
	LedgerName      string `json:"ledger_name"`
	Date            string `json:"date"`
	VoucherNumber   string `json:"voucher_number"`
	VoucherType     string `json:"voucher_type"`
	PartyLedgerName string `json:"party_ledger_name"`
	PartyLedgerGUID string `json:"party_ledger_guid"`
	DebitAmount     string `json:"debit_amount"`
	CreditAmount    string `json:"credit_amount"`
	Narration       string `json:"narration"`
}

type voucherDTO struct {
	Date            string `json:"date"`
	VoucherType     string `json:"voucher_type"`
	VoucherNumber   string `json:"voucher_number"`
	PartyLedgerName string `json:"party_ledger_name"`
	Amount          string `json:"amount"`
	Narration       string `json:"narration"`
}

func GetLedgers(pool *pgxpool.Pool) http.HandlerFunc {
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

		search := r.URL.Query().Get("search")

		var items []ledgerDTO
		err = store.WithTenantTx(r.Context(), pool, companyID, func(tx pgx.Tx) error {
			var rows pgx.Rows
			var queryErr error
			if search != "" {
				rows, queryErr = tx.Query(r.Context(), `
					SELECT l.name, COALESCE(l.parent_group, ''), COALESCE(l.pan, ''), COALESCE(l.opening_balance::text, '0'), COALESCE(tb.closing_balance::text, l.opening_balance::text, '0')
					FROM tally.ledgers l
					LEFT JOIN reports.trial_balance tb ON l.company_id = tb.company_id AND l.name = tb.ledger_name
					WHERE l.company_id = $1 AND l.is_deleted = FALSE AND l.name ILIKE $2
					ORDER BY l.parent_group, l.name
				`, companyID, "%"+search+"%")
			} else {
				rows, queryErr = tx.Query(r.Context(), `
					SELECT l.name, COALESCE(l.parent_group, ''), COALESCE(l.pan, ''), COALESCE(l.opening_balance::text, '0'), COALESCE(tb.closing_balance::text, l.opening_balance::text, '0')
					FROM tally.ledgers l
					LEFT JOIN reports.trial_balance tb ON l.company_id = tb.company_id AND l.name = tb.ledger_name
					WHERE l.company_id = $1 AND l.is_deleted = FALSE
					ORDER BY l.parent_group, l.name
				`, companyID)
			}
			if queryErr != nil {
				return queryErr
			}
			defer rows.Close()

			for rows.Next() {
				var item ledgerDTO
				var opStr, clStr string
				if err := rows.Scan(&item.Name, &item.Parent, &item.PAN, &opStr, &clStr); err != nil {
					return err
				}
				var opDec, clDec apd.Decimal
				_, condOp, errOp := opDec.SetString(opStr)
				if errOp != nil || condOp.Any() {
					return fmt.Errorf("invalid ledger opening balance decimal string %q (cond: %v): %w", opStr, condOp, errOp)
				}
				_, condCl, errCl := clDec.SetString(clStr)
				if errCl != nil || condCl.Any() {
					return fmt.Errorf("invalid ledger closing balance decimal string %q (cond: %v): %w", clStr, condCl, errCl)
				}
				item.OpeningBalance = formatAmountDec(&opDec)
				item.ClosingBalance = formatAmountDec(&clDec)
				items = append(items, item)
			}
			return rows.Err()
		})

		if err != nil {
			log.Printf("[Get Ledgers Error]: %v", err)
			http.Error(w, "Internal server error", http.StatusInternalServerError)
			return
		}

		if items == nil {
			items = []ledgerDTO{}
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"data": items})
	}
}

func LedgerVouchers(pool *pgxpool.Pool) http.HandlerFunc {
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

		ledgerParam := r.URL.Query().Get("ledger")

		var items []ledgerVoucherEntryDTO
		err = store.WithTenantTx(r.Context(), pool, companyID, func(tx pgx.Tx) error {
			rows, queryErr := tx.Query(r.Context(), `
				SELECT ledger_guid::text, ledger_name, vch_date::text, voucher_number, voucher_type, COALESCE(party_ledger, ''), COALESCE(party_ledger_guid::text, ''), debit_amount::text, credit_amount::text, COALESCE(narration, '')
				FROM reports.ledger_vouchers
				WHERE company_id = $1 AND ($2::text = '' OR ledger_guid::text = $2 OR ledger_name ILIKE $3)
				ORDER BY vch_date DESC, voucher_number
				LIMIT 500
			`, companyID, ledgerParam, "%"+ledgerParam+"%")
			if queryErr != nil {
				return queryErr
			}
			defer rows.Close()

			for rows.Next() {
				var item ledgerVoucherEntryDTO
				var drStr, crStr string
				if err := rows.Scan(&item.LedgerGUID, &item.LedgerName, &item.Date, &item.VoucherNumber, &item.VoucherType, &item.PartyLedgerName, &item.PartyLedgerGUID, &drStr, &crStr, &item.Narration); err != nil {
					return err
				}
				var drDec, crDec apd.Decimal
				_, condDr, errDr := drDec.SetString(drStr)
				if errDr != nil || condDr.Any() {
					return fmt.Errorf("invalid debit amount decimal string %q (cond: %v): %w", drStr, condDr, errDr)
				}
				_, condCr, errCr := crDec.SetString(crStr)
				if errCr != nil || condCr.Any() {
					return fmt.Errorf("invalid credit amount decimal string %q (cond: %v): %w", crStr, condCr, errCr)
				}
				item.DebitAmount = formatAmountDec(&drDec)
				item.CreditAmount = formatAmountDec(&crDec)
				items = append(items, item)
			}
			return rows.Err()
		})

		if err != nil {
			log.Printf("[LedgerVouchers Query Error]: %v", err)
			http.Error(w, "Internal server error", http.StatusInternalServerError)
			return
		}

		if items == nil {
			items = []ledgerVoucherEntryDTO{}
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"data": items})
	}
}

func GetVouchers(pool *pgxpool.Pool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		rawCompanyID := r.URL.Query().Get("company_id")
		companyID, err := uuid.Parse(rawCompanyID)
		if err != nil {
			http.Error(w, "Invalid company_id parameter", http.StatusBadRequest)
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

		var items []voucherDTO
		err = store.WithTenantTx(r.Context(), pool, companyID, func(tx pgx.Tx) error {
			rows, queryErr := tx.Query(r.Context(), `
				SELECT vch_date::text, voucher_type, voucher_number, COALESCE(party_ledger, 'Unspecified'), amount::text, COALESCE(narration, '')
				FROM tally.vouchers
				WHERE company_id = $1 AND NOT is_deleted AND NOT is_cancelled AND NOT is_optional AND NOT is_postdated
				ORDER BY vch_date DESC, alter_id DESC
				LIMIT 500
			`, companyID)
			if queryErr != nil {
				return queryErr
			}
			defer rows.Close()

			for rows.Next() {
				var item voucherDTO
				var amtStr string
				if err := rows.Scan(&item.Date, &item.VoucherType, &item.VoucherNumber, &item.PartyLedgerName, &amtStr, &item.Narration); err != nil {
					return err
				}
				var amtDec apd.Decimal
				_, cond, err := amtDec.SetString(amtStr)
				if err != nil || cond.Any() {
					return fmt.Errorf("invalid voucher amount decimal string %q (cond: %v): %w", amtStr, cond, err)
				}
				item.Amount = formatAmountDec(&amtDec)
				items = append(items, item)
			}
			return rows.Err()
		})

		if err != nil {
			log.Printf("[Get Vouchers Error]: %v", err)
			http.Error(w, "Internal server error", http.StatusInternalServerError)
			return
		}

		if items == nil {
			items = []voucherDTO{}
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"data": items})
	}
}

func DashboardOverview(pool *pgxpool.Pool) http.HandlerFunc {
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

		type recentVoucher struct {
			Date            string `json:"date"`
			VoucherType     string `json:"voucher_type"`
			VoucherNumber   string `json:"voucher_number"`
			PartyLedgerName string `json:"party_ledger_name"`
			Amount          string `json:"amount"`
		}

		var salesDec, netDec apd.Decimal
		var salesStr, netStr string
		var anomaliesCount int
		var recentVouchers []recentVoucher

		err = store.WithTenantTx(r.Context(), pool, companyID, func(tx pgx.Tx) error {
			if err := tx.QueryRow(r.Context(), `
				SELECT COALESCE(SUM(ABS(closing_balance))::text, '0')
				FROM reports.trial_balance
				WHERE company_id = $1 AND parent_group ILIKE '%Sales%'
			`, companyID).Scan(&salesStr); err != nil {
				return err
			}
			_, cond, err := salesDec.SetString(salesStr)
			if err != nil || cond.Any() {
				return fmt.Errorf("invalid sales decimal string %q (cond: %v): %w", salesStr, cond, err)
			}

			if err := tx.QueryRow(r.Context(), `
				SELECT COALESCE(SUM(net_amount)::text, '0')
				FROM reports.pnl
				WHERE company_id = $1
			`, companyID).Scan(&netStr); err != nil {
				return err
			}
			_, cond, err = netDec.SetString(netStr)
			if err != nil || cond.Any() {
				return fmt.Errorf("invalid net profit decimal string %q (cond: %v): %w", netStr, cond, err)
			}

			if err := tx.QueryRow(r.Context(), `
				SELECT 
					(SELECT COUNT(*) FROM analytics.gst_tax_mismatch WHERE company_id = $1) +
					(SELECT COUNT(*) FROM analytics.cash_threshold_violations WHERE company_id = $1) +
					(SELECT COUNT(*) FROM analytics.tds_no_pan_violations WHERE company_id = $1) +
					(SELECT COUNT(*) FROM analytics.related_party_proxies WHERE company_id = $1) +
					(SELECT COUNT(*) FROM analytics.same_day_reversals WHERE company_id = $1) +
					(SELECT COUNT(*) FROM analytics.benfords_law_check WHERE company_id = $1) +
					(SELECT COUNT(*) FROM analytics.structured_payments WHERE company_id = $1)
			`, companyID).Scan(&anomaliesCount); err != nil {
				return err
			}

			vRows, err := tx.Query(r.Context(), `
				SELECT vch_date::text, voucher_type, voucher_number, COALESCE(party_ledger, 'Multiple Ledgers'), amount::text
				FROM tally.vouchers
				WHERE company_id = $1 AND NOT is_deleted AND NOT is_cancelled AND NOT is_optional AND NOT is_postdated
				ORDER BY vch_date DESC, alter_id DESC
				LIMIT 5
			`, companyID)
			if err != nil {
				return err
			}
			defer vRows.Close()

			for vRows.Next() {
				var rv recentVoucher
				var amtStr string
				if err := vRows.Scan(&rv.Date, &rv.VoucherType, &rv.VoucherNumber, &rv.PartyLedgerName, &amtStr); err != nil {
					return err
				}
				var amtDec apd.Decimal
				_, cond, err := amtDec.SetString(amtStr)
				if err != nil || cond.Any() {
					return fmt.Errorf("invalid voucher amount decimal string %q (cond: %v): %w", amtStr, cond, err)
				}
				rv.Amount = formatAmountDec(&amtDec)
				recentVouchers = append(recentVouchers, rv)
			}
			return vRows.Err()
		})

		if err != nil {
			log.Printf("[Dashboard Overview Error]: %v", err)
			http.Error(w, "Internal server error", http.StatusInternalServerError)
			return
		}

		var grossMarginVal float64
		if !salesDec.IsZero() {
			var marginDec, hundredDec apd.Decimal
			hundredDec.SetInt64(100)
			cond := apd.BaseContext.WithPrecision(10)
			_, _ = cond.Quo(&marginDec, &netDec, &salesDec)
			_, _ = cond.Mul(&marginDec, &marginDec, &hundredDec)
			grossMarginVal, _ = marginDec.Float64()
		}

		if recentVouchers == nil {
			recentVouchers = []recentVoucher{}
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{
			"sales_revenue":   formatAmountDec(&salesDec),
			"gross_margin":    grossMarginVal,
			"net_profit":      formatAmountDec(&netDec),
			"anomalies_count": anomaliesCount,
			"recent_vouchers": recentVouchers,
		})
	}
}
