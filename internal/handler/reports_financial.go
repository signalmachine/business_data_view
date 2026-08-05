package handler

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"

	"business_data_view/internal/auth"
	"business_data_view/internal/store"

	"github.com/cockroachdb/apd/v3"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type trialBalanceNodeDTO struct {
	ID             string                `json:"id"`
	Name           string                `json:"name"`
	Parent         string                `json:"parent,omitempty"`
	IsLedger       bool                  `json:"is_ledger"`
	OpeningBalance string                `json:"opening_balance"`
	OpeningType    string                `json:"opening_type"`
	DebitTotal     string                `json:"debit_total"`
	CreditTotal    string                `json:"credit_total"`
	ClosingDebit   string                `json:"closing_debit"`
	ClosingCredit  string                `json:"closing_credit"`
	ClosingBalance string                `json:"closing_balance"`
	ClosingType    string                `json:"closing_type"`
	Children       []trialBalanceNodeDTO `json:"children,omitempty"`
}

type trialBalanceResponseDTO struct {
	Nodes              []trialBalanceNodeDTO `json:"nodes"`
	TotalClosingDebit  string                `json:"total_closing_debit"`
	TotalClosingCredit string                `json:"total_closing_credit"`
	NetDifference      string                `json:"net_difference"`
	IsBalanced         bool                  `json:"is_balanced"`
}

func parseDateRangeParams(r *http.Request) (fromDate, toDate string, err error) {
	fromDate = strings.TrimSpace(r.URL.Query().Get("from_date"))
	if fromDate != "" {
		if _, parseErr := time.Parse("2006-01-02", fromDate); parseErr != nil {
			return "", "", fmt.Errorf("invalid from_date format, expected YYYY-MM-DD: %w", parseErr)
		}
	}
	toDate = strings.TrimSpace(r.URL.Query().Get("to_date"))
	if toDate == "" {
		toDate = strings.TrimSpace(r.URL.Query().Get("as_of_date"))
	}
	if toDate != "" {
		if _, parseErr := time.Parse("2006-01-02", toDate); parseErr != nil {
			return "", "", fmt.Errorf("invalid to_date/as_of_date format, expected YYYY-MM-DD: %w", parseErr)
		}
	}
	return fromDate, toDate, nil
}

func TrialBalance(pool *pgxpool.Pool) http.HandlerFunc {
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
		if err != nil {
			log.Printf("[Access Verify Error]: %v", err)
			http.Error(w, "Internal server error", http.StatusInternalServerError)
			return
		}
		if !hasAccess {
			http.Error(w, "Forbidden: user does not have access to company", http.StatusForbidden)
			return
		}

		fromDate, toDate, dateErr := parseDateRangeParams(r)
		if dateErr != nil {
			http.Error(w, dateErr.Error(), http.StatusBadRequest)
			return
		}

		hideZero := r.URL.Query().Get("hide_zero") == "true"

		type rowItem struct {
			LedgerName     string `json:"ledger_name"`
			ParentGroup    string `json:"parent_group"`
			PrimaryGroup   string `json:"primary_group"`
			OpeningBalance string `json:"opening_balance"`
			TotalDebit     string `json:"total_debit"`
			TotalCredit    string `json:"total_credit"`
			ClosingBalance string `json:"closing_balance"`
		}

		var items []rowItem
		err = store.WithTenantTx(r.Context(), pool, companyID, func(tx pgx.Tx) error {
			var query string
			var args []any
			args = append(args, companyID)

			if fromDate == "" && toDate == "" {
				query = `
					SELECT 
						t.ledger_name, 
						t.parent_group, 
						COALESCE(gh.root_primary_group, t.parent_group) AS primary_group,
						t.opening_balance::text, 
						t.total_debit::text, 
						t.total_credit::text, 
						t.closing_balance::text
					FROM reports.trial_balance t
					LEFT JOIN reports.group_hierarchy gh ON gh.company_id = t.company_id AND gh.group_name = t.parent_group
					WHERE t.company_id = $1
					ORDER BY primary_group, t.parent_group, t.ledger_name
				`
			} else {
				// Construct dynamic date-filtered trial balance query
				fromCond := "TRUE"
				if fromDate != "" {
					args = append(args, fromDate)
					fromCond = fmt.Sprintf("v.vch_date < $%d::date", len(args))
				}
				toCond := "TRUE"
				if toDate != "" {
					args = append(args, toDate)
					toCond = fmt.Sprintf("v.vch_date <= $%d::date", len(args))
				}
				periodFromCond := "TRUE"
				if fromDate != "" {
					// find arg index for fromDate
					for idx, arg := range args {
						if str, ok := arg.(string); ok && str == fromDate {
							periodFromCond = fmt.Sprintf("v.vch_date >= $%d::date", idx+1)
							break
						}
					}
				}

				query = fmt.Sprintf(`
					SELECT
						l.ledger_name,
						l.parent_group,
						COALESCE(gh.root_primary_group, l.parent_group) AS primary_group,
						(l.opening_balance + COALESCE(SUM(CASE WHEN %s AND vl.side = 'debit' THEN vl.amount WHEN %s AND vl.side = 'credit' THEN -vl.amount ELSE 0 END), 0))::text AS opening_balance,
						COALESCE(SUM(CASE WHEN %s AND %s AND vl.side = 'debit' THEN vl.amount ELSE 0 END), 0)::text AS total_debit,
						COALESCE(SUM(CASE WHEN %s AND %s AND vl.side = 'credit' THEN vl.amount ELSE 0 END), 0)::text AS total_credit,
						(l.opening_balance + COALESCE(SUM(CASE WHEN %s AND vl.side = 'debit' THEN vl.amount WHEN %s AND vl.side = 'credit' THEN -vl.amount ELSE 0 END), 0))::text AS closing_balance
					FROM reports.ledgers_all l
					LEFT JOIN reports.group_hierarchy gh ON gh.company_id = l.company_id AND gh.group_name = l.parent_group
					LEFT JOIN tally.voucher_lines vl ON vl.company_id = l.company_id AND vl.ledger_guid = l.ledger_guid
					LEFT JOIN tally.vouchers v ON v.company_id = vl.company_id AND v.voucher_guid = vl.voucher_guid
					 AND NOT v.is_deleted AND NOT v.is_cancelled AND NOT v.is_optional AND NOT v.is_scenario AND NOT v.is_postdated
					WHERE l.company_id = $1 AND NOT l.is_deleted
					GROUP BY l.company_id, l.ledger_guid, l.ledger_name, l.parent_group, l.opening_balance, l.is_virtual, gh.root_primary_group

					UNION ALL

					SELECT ledger_name, parent_group, 'Current Assets' AS primary_group,
					       amount::text AS opening_balance, '0.00' AS total_debit, '0.00' AS total_credit, amount::text AS closing_balance
					FROM reports.stock_valuation_entries
					WHERE company_id = $1 AND primary_group = 'Trial Balance Stock'

					ORDER BY primary_group, parent_group, ledger_name
				`, fromCond, fromCond, periodFromCond, toCond, periodFromCond, toCond, toCond, toCond)
			}

			rows, err := tx.Query(r.Context(), query, args...)
			if err != nil {
				return err
			}
			defer rows.Close()

			for rows.Next() {
				var item rowItem
				if err := rows.Scan(&item.LedgerName, &item.ParentGroup, &item.PrimaryGroup, &item.OpeningBalance, &item.TotalDebit, &item.TotalCredit, &item.ClosingBalance); err != nil {
					return err
				}
				items = append(items, item)
			}
			return rows.Err()
		})

		if err != nil {
			log.Printf("[Trial Balance Query Error]: %v", err)
			http.Error(w, "Internal server error", http.StatusInternalServerError)
			return
		}

		type groupData struct {
			parentGroup    string
			openDec        apd.Decimal
			debitDec       apd.Decimal
			creditDec      apd.Decimal
			closeDec       apd.Decimal
			grossDebitDec  apd.Decimal
			grossCreditDec apd.Decimal
			children       []trialBalanceNodeDTO
		}

		groupMap := make(map[string]*groupData)
		var groupOrder []string
		var totalClosingDebitDec, totalClosingCreditDec apd.Decimal
		apdCtx := apd.BaseContext.WithPrecision(34)

		for _, item := range items {
			var openDec, debitDec, creditDec, closeDec apd.Decimal

			_, cond, err := openDec.SetString(item.OpeningBalance)
			if err != nil || cond.Any() {
				log.Printf("[TrialBalance Error] invalid opening_balance decimal string %q (cond: %v): %v", item.OpeningBalance, cond, err)
				http.Error(w, "Internal server error", http.StatusInternalServerError)
				return
			}
			_, cond, err = debitDec.SetString(item.TotalDebit)
			if err != nil || cond.Any() {
				log.Printf("[TrialBalance Error] invalid total_debit decimal string %q (cond: %v): %v", item.TotalDebit, cond, err)
				http.Error(w, "Internal server error", http.StatusInternalServerError)
				return
			}
			_, cond, err = creditDec.SetString(item.TotalCredit)
			if err != nil || cond.Any() {
				log.Printf("[TrialBalance Error] invalid total_credit decimal string %q (cond: %v): %v", item.TotalCredit, cond, err)
				http.Error(w, "Internal server error", http.StatusInternalServerError)
				return
			}
			_, cond, err = closeDec.SetString(item.ClosingBalance)
			if err != nil || cond.Any() {
				log.Printf("[TrialBalance Error] invalid closing_balance decimal string %q (cond: %v): %v", item.ClosingBalance, cond, err)
				http.Error(w, "Internal server error", http.StatusInternalServerError)
				return
			}

			if hideZero && openDec.IsZero() && debitDec.IsZero() && creditDec.IsZero() && closeDec.IsZero() {
				continue
			}

			openType := "Dr"
			openValDec := openDec
			if openDec.Sign() < 0 {
				openType = "Cr"
				openValDec.Abs(&openDec)
			}
			closeType := "Dr"
			closeValDec := closeDec
			if closeDec.Sign() < 0 {
				closeType = "Cr"
				closeValDec.Abs(&closeDec)
			}

			closeDebitStr := "0.00"
			closeCreditStr := "0.00"
			if closeDec.Sign() >= 0 {
				closeDebitStr = formatAmountDec(&closeValDec)
				resCond, resErr := apdCtx.Add(&totalClosingDebitDec, &totalClosingDebitDec, &closeValDec)
				if resErr != nil || resCond.Any() {
					log.Printf("[TrialBalance Error] debit addition overflow (cond: %v): %v", resCond, resErr)
					http.Error(w, "Internal server error", http.StatusInternalServerError)
					return
				}
			} else {
				closeCreditStr = formatAmountDec(&closeValDec)
				resCond, resErr := apdCtx.Add(&totalClosingCreditDec, &totalClosingCreditDec, &closeValDec)
				if resErr != nil || resCond.Any() {
					log.Printf("[TrialBalance Error] credit addition overflow (cond: %v): %v", resCond, resErr)
					http.Error(w, "Internal server error", http.StatusInternalServerError)
					return
				}
			}

			lNode := trialBalanceNodeDTO{
				ID:             item.LedgerName,
				Name:           item.LedgerName,
				Parent:         item.ParentGroup,
				IsLedger:       true,
				OpeningBalance: formatAmountDec(&openValDec),
				OpeningType:    openType,
				DebitTotal:     formatAmountDec(&debitDec),
				CreditTotal:    formatAmountDec(&creditDec),
				ClosingDebit:   closeDebitStr,
				ClosingCredit:  closeCreditStr,
				ClosingBalance: formatAmountDec(&closeValDec),
				ClosingType:    closeType,
			}

			pg := strings.TrimSpace(item.PrimaryGroup)
			if pg == "" {
				pg = "Primary"
			}

			g, exists := groupMap[pg]
			if !exists {
				g = &groupData{parentGroup: pg}
				groupMap[pg] = g
				groupOrder = append(groupOrder, pg)
			}
			g.children = append(g.children, lNode)
			resCond, resErr := apdCtx.Add(&g.openDec, &g.openDec, &openDec)
			if resErr != nil || resCond.Any() {
				log.Printf("[TrialBalance Error] group openDec addition overflow (cond: %v): %v", resCond, resErr)
				http.Error(w, "Internal server error", http.StatusInternalServerError)
				return
			}
			resCond, resErr = apdCtx.Add(&g.debitDec, &g.debitDec, &debitDec)
			if resErr != nil || resCond.Any() {
				log.Printf("[TrialBalance Error] group debitDec addition overflow (cond: %v): %v", resCond, resErr)
				http.Error(w, "Internal server error", http.StatusInternalServerError)
				return
			}
			resCond, resErr = apdCtx.Add(&g.creditDec, &g.creditDec, &creditDec)
			if resErr != nil || resCond.Any() {
				log.Printf("[TrialBalance Error] group creditDec addition overflow (cond: %v): %v", resCond, resErr)
				http.Error(w, "Internal server error", http.StatusInternalServerError)
				return
			}
			resCond, resErr = apdCtx.Add(&g.closeDec, &g.closeDec, &closeDec)
			if resErr != nil || resCond.Any() {
				log.Printf("[TrialBalance Error] group closeDec addition overflow (cond: %v): %v", resCond, resErr)
				http.Error(w, "Internal server error", http.StatusInternalServerError)
				return
			}

			if closeDec.Sign() >= 0 {
				resCond, resErr = apdCtx.Add(&g.grossDebitDec, &g.grossDebitDec, &closeValDec)
				if resErr != nil || resCond.Any() {
					log.Printf("[TrialBalance Error] group grossDebitDec addition overflow (cond: %v): %v", resCond, resErr)
					http.Error(w, "Internal server error", http.StatusInternalServerError)
					return
				}
			} else {
				resCond, resErr = apdCtx.Add(&g.grossCreditDec, &g.grossCreditDec, &closeValDec)
				if resErr != nil || resCond.Any() {
					log.Printf("[TrialBalance Error] group grossCreditDec addition overflow (cond: %v): %v", resCond, resErr)
					http.Error(w, "Internal server error", http.StatusInternalServerError)
					return
				}
			}
		}

		var nodes []trialBalanceNodeDTO
		for _, pgName := range groupOrder {
			g := groupMap[pgName]

			if hideZero && g.openDec.IsZero() && g.debitDec.IsZero() && g.creditDec.IsZero() && g.closeDec.IsZero() && g.grossDebitDec.IsZero() && g.grossCreditDec.IsZero() {
				continue
			}

			gOpenType := "Dr"
			gOpenVal := g.openDec
			if g.openDec.Sign() < 0 {
				gOpenType = "Cr"
				gOpenVal.Abs(&g.openDec)
			}

			gCloseType := "Dr"
			gCloseVal := g.closeDec
			if g.closeDec.Sign() < 0 {
				gCloseType = "Cr"
				gCloseVal.Abs(&g.closeDec)
			}

			gNode := trialBalanceNodeDTO{
				ID:             pgName,
				Name:           pgName,
				IsLedger:       false,
				OpeningBalance: formatAmountDec(&gOpenVal),
				OpeningType:    gOpenType,
				DebitTotal:     formatAmountDec(&g.debitDec),
				CreditTotal:    formatAmountDec(&g.creditDec),
				ClosingDebit:   formatAmountDec(&g.grossDebitDec),
				ClosingCredit:  formatAmountDec(&g.grossCreditDec),
				ClosingBalance: formatAmountDec(&gCloseVal),
				ClosingType:    gCloseType,
				Children:       g.children,
			}
			nodes = append(nodes, gNode)
		}

		if nodes == nil {
			nodes = []trialBalanceNodeDTO{}
		}

		var netDiffDec apd.Decimal
		subCond, subErr := apdCtx.Sub(&netDiffDec, &totalClosingDebitDec, &totalClosingCreditDec)
		if subErr != nil || subCond.Any() {
			log.Printf("[TrialBalance Error] subtraction failed (cond: %v): %v", subCond, subErr)
			http.Error(w, "Internal server error", http.StatusInternalServerError)
			return
		}
		if netDiffDec.Sign() < 0 {
			netDiffDec.Abs(&netDiffDec)
		}
		isBalanced := netDiffDec.IsZero()

		resp := trialBalanceResponseDTO{
			Nodes:              nodes,
			TotalClosingDebit:  formatAmountDec(&totalClosingDebitDec),
			TotalClosingCredit: formatAmountDec(&totalClosingCreditDec),
			NetDifference:      formatAmountDec(&netDiffDec),
			IsBalanced:         isBalanced,
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(resp)
	}
}

type pnlSectionItemDTO struct {
	Name        string `json:"name"`
	ParentGroup string `json:"parent_group,omitempty"`
	Amount      string `json:"amount"`
}

type pnlSectionDTO struct {
	SectionName string              `json:"section_name"`
	Total       string              `json:"total"`
	Items       []pnlSectionItemDTO `json:"items"`
}

type pnlReportResponseDTO struct {
	SalesRevenue     pnlSectionDTO `json:"sales_revenue"`
	CostOfGoodsSold  pnlSectionDTO `json:"cost_of_goods_sold"`
	GrossProfit      string        `json:"gross_profit"`
	IndirectExpenses pnlSectionDTO `json:"indirect_expenses"`
	NetProfit        string        `json:"net_profit"`
}

func PnL(pool *pgxpool.Pool) http.HandlerFunc {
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
		if err != nil {
			log.Printf("[Access Verify Error]: %v", err)
			http.Error(w, "Internal server error", http.StatusInternalServerError)
			return
		}
		if !hasAccess {
			http.Error(w, "Forbidden: user does not have access to company", http.StatusForbidden)
			return
		}

		fromDate, toDate, dateErr := parseDateRangeParams(r)
		if dateErr != nil {
			http.Error(w, dateErr.Error(), http.StatusBadRequest)
			return
		}

		type pnlItem struct {
			LedgerName   string `json:"ledger_name"`
			ParentGroup  string `json:"parent_group"`
			PrimaryGroup string `json:"primary_group"`
			NetAmount    string `json:"net_amount"`
		}

		var items []pnlItem
		err = store.WithTenantTx(r.Context(), pool, companyID, func(tx pgx.Tx) error {
			var query string
			var args []any
			args = append(args, companyID)

			if fromDate == "" && toDate == "" {
				query = `
					SELECT ledger_name, parent_group, primary_group, net_amount::text
					FROM reports.pnl
					WHERE company_id = $1
					ORDER BY primary_group, ledger_name
				`
			} else {
				periodFromCond := "TRUE"
				if fromDate != "" {
					args = append(args, fromDate)
					periodFromCond = fmt.Sprintf("v.vch_date >= $%d::date", len(args))
				}
				toCond := "TRUE"
				if toDate != "" {
					args = append(args, toDate)
					toCond = fmt.Sprintf("v.vch_date <= $%d::date", len(args))
				}

				query = fmt.Sprintf(`
					SELECT
						l.name AS ledger_name,
						l.parent_group,
						COALESCE(gh.root_primary_group, l.parent_group) AS primary_group,
						CASE
							WHEN COALESCE(gh.root_primary_group, l.parent_group) IN ('Sales Accounts', 'Direct Incomes', 'Indirect Incomes')
							THEN -l.opening_balance + COALESCE(SUM(CASE WHEN %s AND %s AND vl.side = 'credit' THEN vl.amount
																		WHEN %s AND %s AND vl.side = 'debit' THEN -vl.amount ELSE 0 END), 0)
							ELSE l.opening_balance + COALESCE(SUM(CASE WHEN %s AND %s AND vl.side = 'debit' THEN vl.amount
																	   WHEN %s AND %s AND vl.side = 'credit' THEN -vl.amount ELSE 0 END), 0)
						END::text AS net_amount
					FROM tally.ledgers l
					LEFT JOIN reports.group_hierarchy gh ON l.company_id = gh.company_id AND l.parent_group = gh.group_name
					LEFT JOIN tally.voucher_lines vl ON vl.company_id = l.company_id AND vl.ledger_guid = l.ledger_guid
					LEFT JOIN tally.vouchers v ON v.company_id = vl.company_id AND v.voucher_guid = vl.voucher_guid
					 AND NOT v.is_deleted AND NOT v.is_cancelled AND NOT v.is_optional AND NOT v.is_scenario AND NOT v.is_postdated
					WHERE l.company_id = $1 AND NOT l.is_deleted
					  AND (
						  COALESCE(gh.root_primary_group, l.parent_group) IN ('Sales Accounts', 'Purchase Accounts', 'Direct Expenses', 'Indirect Expenses', 'Direct Incomes', 'Indirect Incomes')
						  OR COALESCE(gh.is_revenue, FALSE) = TRUE
					  )
					GROUP BY l.company_id, l.ledger_guid, l.name, l.parent_group, COALESCE(gh.root_primary_group, l.parent_group), l.opening_balance

					UNION ALL

					SELECT ledger_name, parent_group, primary_group, amount::text AS net_amount
					FROM reports.stock_valuation_entries
					WHERE company_id = $1 AND primary_group = 'Direct Expenses'

					ORDER BY primary_group, ledger_name
				`, periodFromCond, toCond, periodFromCond, toCond, periodFromCond, toCond, periodFromCond, toCond)
			}

			rows, err := tx.Query(r.Context(), query, args...)
			if err != nil {
				return err
			}
			defer rows.Close()

			for rows.Next() {
				var item pnlItem
				if err := rows.Scan(&item.LedgerName, &item.ParentGroup, &item.PrimaryGroup, &item.NetAmount); err != nil {
					return err
				}
				items = append(items, item)
			}
			return rows.Err()
		})

		if err != nil {
			log.Printf("[PnL Query Error]: %v", err)
			http.Error(w, "Internal server error", http.StatusInternalServerError)
			return
		}

		salesItems := []pnlSectionItemDTO{}
		cogsItems := []pnlSectionItemDTO{}
		indirectItems := []pnlSectionItemDTO{}

		var salesTotalDec, cogsTotalDec, indirectTotalDec apd.Decimal
		apdCtx := apd.BaseContext.WithPrecision(34)

		for _, item := range items {
			var amtDec apd.Decimal
			_, cond, err := amtDec.SetString(item.NetAmount)
			if err != nil || cond.Any() {
				log.Printf("[PnL Error] invalid net_amount decimal string %q (cond: %v): %v", item.NetAmount, cond, err)
				http.Error(w, "Internal server error", http.StatusInternalServerError)
				return
			}
			pg := strings.TrimSpace(item.PrimaryGroup)

			switch pg {
			case "Sales Accounts", "Direct Incomes", "Indirect Incomes":
				salesItems = append(salesItems, pnlSectionItemDTO{Name: item.LedgerName, ParentGroup: item.ParentGroup, Amount: formatAmountDec(&amtDec)})
				resCond, resErr := apdCtx.Add(&salesTotalDec, &salesTotalDec, &amtDec)
				if resErr != nil || resCond.Any() {
					log.Printf("[PnL Error] sales total addition failed (cond: %v): %v", resCond, resErr)
					http.Error(w, "Internal server error", http.StatusInternalServerError)
					return
				}
			case "Purchase Accounts", "Direct Expenses":
				cogsItems = append(cogsItems, pnlSectionItemDTO{Name: item.LedgerName, ParentGroup: item.ParentGroup, Amount: formatAmountDec(&amtDec)})
				resCond, resErr := apdCtx.Add(&cogsTotalDec, &cogsTotalDec, &amtDec)
				if resErr != nil || resCond.Any() {
					log.Printf("[PnL Error] cogs total addition failed (cond: %v): %v", resCond, resErr)
					http.Error(w, "Internal server error", http.StatusInternalServerError)
					return
				}
			case "Indirect Expenses":
				indirectItems = append(indirectItems, pnlSectionItemDTO{Name: item.LedgerName, ParentGroup: item.ParentGroup, Amount: formatAmountDec(&amtDec)})
				resCond, resErr := apdCtx.Add(&indirectTotalDec, &indirectTotalDec, &amtDec)
				if resErr != nil || resCond.Any() {
					log.Printf("[PnL Error] indirect expense addition failed (cond: %v): %v", resCond, resErr)
					http.Error(w, "Internal server error", http.StatusInternalServerError)
					return
				}
			default:
				log.Printf("[PnL Warning] unrecognized primary_group %q for ledger %q — excluded from P&L, please investigate", pg, item.LedgerName)
			}
		}

		salesRev := pnlSectionDTO{SectionName: "Sales & Revenue", Total: formatAmountDec(&salesTotalDec), Items: salesItems}
		cogs := pnlSectionDTO{SectionName: "Cost of Goods Sold & Direct Expenses", Total: formatAmountDec(&cogsTotalDec), Items: cogsItems}
		indirectExp := pnlSectionDTO{SectionName: "Indirect Expenses", Total: formatAmountDec(&indirectTotalDec), Items: indirectItems}

		var grossProfitDec, netProfitDec apd.Decimal
		subCond1, subErr1 := apdCtx.Sub(&grossProfitDec, &salesTotalDec, &cogsTotalDec)
		if subErr1 != nil || sub1CondAny(subCond1) {
			log.Printf("[PnL Error] gross profit subtraction failed (cond: %v): %v", subCond1, subErr1)
			http.Error(w, "Internal server error", http.StatusInternalServerError)
			return
		}
		subCond2, subErr2 := apdCtx.Sub(&netProfitDec, &grossProfitDec, &indirectTotalDec)
		if subErr2 != nil || sub1CondAny(subCond2) {
			log.Printf("[PnL Error] net profit subtraction failed (cond: %v): %v", subCond2, subErr2)
			http.Error(w, "Internal server error", http.StatusInternalServerError)
			return
		}

		resp := pnlReportResponseDTO{
			SalesRevenue:     salesRev,
			CostOfGoodsSold:  cogs,
			GrossProfit:      formatAmountDec(&grossProfitDec),
			IndirectExpenses: indirectExp,
			NetProfit:        formatAmountDec(&netProfitDec),
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(resp)
	}
}

func sub1CondAny(cond apd.Condition) bool {
	return cond.Any()
}

type bsItemDTO struct {
	Name   string `json:"name"`
	Amount string `json:"amount"`
}

type balanceSheetResponseDTO struct {
	Assets           []bsItemDTO `json:"assets"`
	TotalAssets      string      `json:"total_assets"`
	Liabilities      []bsItemDTO `json:"liabilities"`
	TotalLiabilities string      `json:"total_liabilities"`
	WorkingCapital   string      `json:"working_capital"`
	IsBalanced       bool        `json:"is_balanced"`
	ImbalanceAmount  string      `json:"imbalance_amount"`
}

func BalanceSheet(pool *pgxpool.Pool) http.HandlerFunc {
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
		if err != nil {
			log.Printf("[Access Verify Error]: %v", err)
			http.Error(w, "Internal server error", http.StatusInternalServerError)
			return
		}
		if !hasAccess {
			http.Error(w, "Forbidden: user does not have access to company", http.StatusForbidden)
			return
		}

		fromDate, toDate, dateErr := parseDateRangeParams(r)
		if dateErr != nil {
			http.Error(w, dateErr.Error(), http.StatusBadRequest)
			return
		}

		type bsItem struct {
			LedgerName     string `json:"ledger_name"`
			ParentGroup    string `json:"parent_group"`
			PrimaryGroup   string `json:"primary_group"`
			ClosingBalance string `json:"closing_balance"`
		}

		var items []bsItem
		var totalRevenueStr, totalCOGSStr, totalIndirectStr string

		// Execute both Balance Sheet items query and Net Profit query inside a SINGLE store.WithTenantTx closure
		err = store.WithTenantTx(r.Context(), pool, companyID, func(tx pgx.Tx) error {
			var query string
			var args []any
			args = append(args, companyID)

			if toDate == "" {
				query = `
					SELECT ledger_name, parent_group, primary_group, closing_balance::text
					FROM reports.balance_sheet
					WHERE company_id = $1
					ORDER BY primary_group, ledger_name
				`
			} else {
				args = append(args, toDate)
				query = fmt.Sprintf(`
					SELECT
						l.name AS ledger_name,
						l.parent_group,
						COALESCE(gh.root_primary_group, l.parent_group) AS primary_group,
						(l.opening_balance + COALESCE(SUM(CASE WHEN v.vch_date <= $2::date AND vl.side = 'debit' THEN vl.amount
															   WHEN v.vch_date <= $2::date AND vl.side = 'credit' THEN -vl.amount ELSE 0 END), 0))::text AS closing_balance
					FROM tally.ledgers l
					LEFT JOIN reports.group_hierarchy gh ON l.company_id = gh.company_id AND l.parent_group = gh.group_name
					LEFT JOIN tally.voucher_lines vl ON vl.company_id = l.company_id AND vl.ledger_guid = l.ledger_guid
					LEFT JOIN tally.vouchers v ON v.company_id = vl.company_id AND v.voucher_guid = vl.voucher_guid
					 AND NOT v.is_deleted AND NOT v.is_cancelled AND NOT v.is_optional AND NOT v.is_scenario AND NOT v.is_postdated
					WHERE l.company_id = $1 AND NOT l.is_deleted
					  AND (
						  COALESCE(gh.root_primary_group, l.parent_group) NOT IN ('Sales Accounts', 'Purchase Accounts', 'Direct Expenses', 'Indirect Expenses', 'Direct Incomes', 'Indirect Incomes')
						  AND COALESCE(gh.is_revenue, FALSE) = FALSE
					  )
					GROUP BY l.company_id, l.ledger_guid, l.name, l.parent_group, COALESCE(gh.root_primary_group, l.parent_group), l.opening_balance

					UNION ALL

					SELECT ledger_name, parent_group, 'Current Assets' AS primary_group, amount::text AS closing_balance
					FROM reports.stock_valuation_entries
					WHERE company_id = $1 AND primary_group = 'Closing Stock Asset'

					ORDER BY primary_group, ledger_name
				`)
			}

			rows, err := tx.Query(r.Context(), query, args...)
			if err != nil {
				return err
			}
			defer rows.Close()

			for rows.Next() {
				var item bsItem
				if err := rows.Scan(&item.LedgerName, &item.ParentGroup, &item.PrimaryGroup, &item.ClosingBalance); err != nil {
					return err
				}
				items = append(items, item)
			}
			if err := rows.Err(); err != nil {
				return err
			}

			// P&L summary for period Net Profit calculation
			var pnlQuery string
			var pnlArgs []any
			pnlArgs = append(pnlArgs, companyID)

			if fromDate == "" && toDate == "" {
				pnlQuery = `
					SELECT
						COALESCE(SUM(CASE WHEN primary_group IN ('Sales Accounts','Direct Incomes','Indirect Incomes') THEN net_amount ELSE 0 END), 0)::text,
						COALESCE(SUM(CASE WHEN primary_group IN ('Purchase Accounts','Direct Expenses') THEN net_amount ELSE 0 END), 0)::text,
						COALESCE(SUM(CASE WHEN primary_group = 'Indirect Expenses' THEN net_amount ELSE 0 END), 0)::text
					FROM reports.pnl
					WHERE company_id = $1
				`
			} else {
				pnlFromCond := "TRUE"
				if fromDate != "" {
					pnlArgs = append(pnlArgs, fromDate)
					pnlFromCond = fmt.Sprintf("v.vch_date >= $%d::date", len(pnlArgs))
				}
				pnlToCond := "TRUE"
				if toDate != "" {
					pnlArgs = append(pnlArgs, toDate)
					pnlToCond = fmt.Sprintf("v.vch_date <= $%d::date", len(pnlArgs))
				}

				pnlQuery = fmt.Sprintf(`
					WITH pnl_computed AS (
						SELECT
							COALESCE(gh.root_primary_group, l.parent_group) AS primary_group,
							CASE
								WHEN COALESCE(gh.root_primary_group, l.parent_group) IN ('Sales Accounts', 'Direct Incomes', 'Indirect Incomes')
								THEN -l.opening_balance + COALESCE(SUM(CASE WHEN %s AND %s AND vl.side = 'credit' THEN vl.amount
																			WHEN %s AND %s AND vl.side = 'debit' THEN -vl.amount ELSE 0 END), 0)
								ELSE l.opening_balance + COALESCE(SUM(CASE WHEN %s AND %s AND vl.side = 'debit' THEN vl.amount
																		   WHEN %s AND %s AND vl.side = 'credit' THEN -vl.amount ELSE 0 END), 0)
							END AS net_amount
						FROM tally.ledgers l
						LEFT JOIN reports.group_hierarchy gh ON l.company_id = gh.company_id AND l.parent_group = gh.group_name
						LEFT JOIN tally.voucher_lines vl ON vl.company_id = l.company_id AND vl.ledger_guid = l.ledger_guid
						LEFT JOIN tally.vouchers v ON v.company_id = vl.company_id AND v.voucher_guid = vl.voucher_guid
						 AND NOT v.is_deleted AND NOT v.is_cancelled AND NOT v.is_optional AND NOT v.is_scenario AND NOT v.is_postdated
						WHERE l.company_id = $1 AND NOT l.is_deleted
						  AND (
							  COALESCE(gh.root_primary_group, l.parent_group) IN ('Sales Accounts', 'Purchase Accounts', 'Direct Expenses', 'Indirect Expenses', 'Direct Incomes', 'Indirect Incomes')
							  OR COALESCE(gh.is_revenue, FALSE) = TRUE
						  )
						GROUP BY l.company_id, l.ledger_guid, l.name, l.parent_group, COALESCE(gh.root_primary_group, l.parent_group), l.opening_balance

						UNION ALL

						SELECT primary_group, amount AS net_amount
						FROM reports.stock_valuation_entries
						WHERE company_id = $1 AND primary_group = 'Direct Expenses'
					)
					SELECT
						COALESCE(SUM(CASE WHEN primary_group IN ('Sales Accounts','Direct Incomes','Indirect Incomes') THEN net_amount ELSE 0 END), 0)::text,
						COALESCE(SUM(CASE WHEN primary_group IN ('Purchase Accounts','Direct Expenses') THEN net_amount ELSE 0 END), 0)::text,
						COALESCE(SUM(CASE WHEN primary_group = 'Indirect Expenses' THEN net_amount ELSE 0 END), 0)::text
					FROM pnl_computed
				`, pnlFromCond, pnlToCond, pnlFromCond, pnlToCond, pnlFromCond, pnlToCond, pnlFromCond, pnlToCond)
			}

			return tx.QueryRow(r.Context(), pnlQuery, pnlArgs...).Scan(&totalRevenueStr, &totalCOGSStr, &totalIndirectStr)
		})

		if err != nil {
			log.Printf("[Balance Sheet Query Error]: %v", err)
			http.Error(w, "Internal server error", http.StatusInternalServerError)
			return
		}

		var revDec, cogsDec, indDec, netProfitDec apd.Decimal
		_, cond, err := revDec.SetString(totalRevenueStr)
		if err != nil || cond.Any() {
			log.Printf("[Balance Sheet Error] invalid revenue string %q (cond: %v): %v", totalRevenueStr, cond, err)
			http.Error(w, "Internal server error", http.StatusInternalServerError)
			return
		}
		_, cond, err = cogsDec.SetString(totalCOGSStr)
		if err != nil || cond.Any() {
			log.Printf("[Balance Sheet Error] invalid cogs string %q (cond: %v): %v", totalCOGSStr, cond, err)
			http.Error(w, "Internal server error", http.StatusInternalServerError)
			return
		}
		_, cond, err = indDec.SetString(totalIndirectStr)
		if err != nil || cond.Any() {
			log.Printf("[Balance Sheet Error] invalid indirect expense string %q (cond: %v): %v", totalIndirectStr, cond, err)
			http.Error(w, "Internal server error", http.StatusInternalServerError)
			return
		}

		assets := []bsItemDTO{}
		liabilities := []bsItemDTO{}
		var totalAssetsDec, totalLiabilitiesDec apd.Decimal
		var currentAssetsDec, currentLiabilitiesDec apd.Decimal
		apdCtx := apd.BaseContext.WithPrecision(34)

		for _, item := range items {
			var amtDec apd.Decimal
			_, cond, err := amtDec.SetString(item.ClosingBalance)
			if err != nil || cond.Any() {
				log.Printf("[Balance Sheet Error] invalid closing_balance decimal string %q (cond: %v): %v", item.ClosingBalance, cond, err)
				http.Error(w, "Internal server error", http.StatusInternalServerError)
				return
			}
			pg := strings.TrimSpace(item.PrimaryGroup)

			// Deterministic Primary Group classification
			isAsset := pg == "Current Assets" || pg == "Fixed Assets" || pg == "Investments" ||
				pg == "Bank Accounts" || pg == "Cash-in-hand" || pg == "Stock-in-hand" ||
				pg == "Loans & Advances (Asset)" || pg == "Sundry Debtors" || pg == "Deposits (Asset)" ||
				pg == "Misc. Expenses (ASSET)" || pg == "Branch / Divisions"

			isLiability := pg == "Capital Account" || pg == "Current Liabilities" ||
				pg == "Loans (Liability)" || pg == "Sundry Creditors" || pg == "Duties & Taxes" ||
				pg == "Provisions" || pg == "Secured Loans" || pg == "Unsecured Loans" ||
				pg == "Bank OD A/c" || pg == "Bank OCC A/c" || pg == "Reserves & Surplus" ||
				pg == "Primary" || pg == "Profit & Loss A/c" || pg == "Suspense A/c"

			isCurrentAsset := pg == "Current Assets" || pg == "Bank Accounts" || pg == "Cash-in-hand" ||
				pg == "Stock-in-hand" || pg == "Sundry Debtors" || pg == "Loans & Advances (Asset)" || pg == "Deposits (Asset)"

			isCurrentLiability := pg == "Current Liabilities" || pg == "Sundry Creditors" ||
				pg == "Duties & Taxes" || pg == "Provisions" || pg == "Bank OD A/c" || pg == "Bank OCC A/c"

			if !isAsset && !isLiability {
				log.Printf("[Balance Sheet Warning] unrecognized primary_group %q for ledger %q — defaulting to Asset", pg, item.LedgerName)
				isAsset = true
			}

			if isLiability {
				var liabAmt apd.Decimal
				liabAmt.Neg(&amtDec)
				liabilities = append(liabilities, bsItemDTO{Name: item.LedgerName, Amount: formatAmountDec(&liabAmt)})
				_, _ = apdCtx.Add(&totalLiabilitiesDec, &totalLiabilitiesDec, &liabAmt)
				if isCurrentLiability {
					_, _ = apdCtx.Add(&currentLiabilitiesDec, &currentLiabilitiesDec, &liabAmt)
				}
			} else {
				assets = append(assets, bsItemDTO{Name: item.LedgerName, Amount: formatAmountDec(&amtDec)})
				_, _ = apdCtx.Add(&totalAssetsDec, &totalAssetsDec, &amtDec)
				if isCurrentAsset {
					_, _ = apdCtx.Add(&currentAssetsDec, &currentAssetsDec, &amtDec)
				}
			}
		}

		var grossDec apd.Decimal
		_, _ = apdCtx.Sub(&grossDec, &revDec, &cogsDec)
		_, _ = apdCtx.Sub(&netProfitDec, &grossDec, &indDec)

		// Net Profit flows to Liabilities
		liabilities = append(liabilities, bsItemDTO{Name: "Profit & Loss A/c (Current Period)", Amount: formatAmountDec(&netProfitDec)})
		_, _ = apdCtx.Add(&totalLiabilitiesDec, &totalLiabilitiesDec, &netProfitDec)

		var workingCapitalDec, diffDec apd.Decimal
		// Working Capital = Current Assets - Current Liabilities
		_, _ = apdCtx.Sub(&workingCapitalDec, &currentAssetsDec, &currentLiabilitiesDec)
		// Imbalance Amount = Total Assets - Total Liabilities
		_, _ = apdCtx.Sub(&diffDec, &totalAssetsDec, &totalLiabilitiesDec)
		isBalanced := diffDec.IsZero()

		resp := balanceSheetResponseDTO{
			Assets:           assets,
			TotalAssets:      formatAmountDec(&totalAssetsDec),
			Liabilities:      liabilities,
			TotalLiabilities: formatAmountDec(&totalLiabilitiesDec),
			WorkingCapital:   formatAmountDec(&workingCapitalDec),
			IsBalanced:       isBalanced,
			ImbalanceAmount:  formatAmountDec(&diffDec),
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(resp)
	}
}
