package handler

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"strings"

	"business_data_view/internal/auth"
	"business_data_view/internal/store"

	"github.com/cockroachdb/apd/v3"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func formatAmountDec(d *apd.Decimal) string {
	if d == nil {
		return "0.00"
	}
	var q apd.Decimal
	cond := apd.BaseContext.WithPrecision(34)
	_, _ = cond.Quantize(&q, d, -2)
	return q.Text('f')
}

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
	Nodes       []trialBalanceNodeDTO `json:"nodes"`
	TotalDebit  string                `json:"total_debit"`
	TotalCredit string                `json:"total_credit"`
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

		type rowItem struct {
			LedgerName     string `json:"ledger_name"`
			ParentGroup    string `json:"parent_group"`
			OpeningBalance string `json:"opening_balance"`
			TotalDebit     string `json:"total_debit"`
			TotalCredit    string `json:"total_credit"`
			ClosingBalance string `json:"closing_balance"`
		}

		var items []rowItem
		err = store.WithTenantTx(r.Context(), pool, companyID, func(tx pgx.Tx) error {
			rows, err := tx.Query(r.Context(), `
				SELECT ledger_name, parent_group, opening_balance::text, total_debit::text, total_credit::text, closing_balance::text
				FROM reports.trial_balance
				WHERE company_id = $1
				ORDER BY parent_group, ledger_name
			`, companyID)
			if err != nil {
				return err
			}
			defer rows.Close()

			for rows.Next() {
				var item rowItem
				if err := rows.Scan(&item.LedgerName, &item.ParentGroup, &item.OpeningBalance, &item.TotalDebit, &item.TotalCredit, &item.ClosingBalance); err != nil {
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
			parentGroup string
			openDec     apd.Decimal
			debitDec    apd.Decimal
			creditDec   apd.Decimal
			closeDec    apd.Decimal
			children    []trialBalanceNodeDTO
		}

		groupMap := make(map[string]*groupData)
		var groupOrder []string
		var totalDebitDec, totalCreditDec apd.Decimal
		apdCtx := apd.BaseContext.WithPrecision(34)

		for _, item := range items {
			var openDec, debitDec, creditDec, closeDec apd.Decimal

			if d, cond, err := apd.NewFromString(item.OpeningBalance); err == nil && !cond.Any() {
				openDec = *d
			}
			if d, cond, err := apd.NewFromString(item.TotalDebit); err == nil && !cond.Any() {
				debitDec = *d
			}
			if d, cond, err := apd.NewFromString(item.TotalCredit); err == nil && !cond.Any() {
				creditDec = *d
			}
			if d, cond, err := apd.NewFromString(item.ClosingBalance); err == nil && !cond.Any() {
				closeDec = *d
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
			} else {
				closeCreditStr = formatAmountDec(&closeValDec)
			}

			_, _ = apdCtx.Add(&totalDebitDec, &totalDebitDec, &debitDec)
			_, _ = apdCtx.Add(&totalCreditDec, &totalCreditDec, &creditDec)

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

			pg := strings.TrimSpace(item.ParentGroup)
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
			_, _ = apdCtx.Add(&g.openDec, &g.openDec, &openDec)
			_, _ = apdCtx.Add(&g.debitDec, &g.debitDec, &debitDec)
			_, _ = apdCtx.Add(&g.creditDec, &g.creditDec, &creditDec)
			_, _ = apdCtx.Add(&g.closeDec, &g.closeDec, &closeDec)
		}

		var nodes []trialBalanceNodeDTO
		for _, pgName := range groupOrder {
			g := groupMap[pgName]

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

			gCloseDebitStr := "0.00"
			gCloseCreditStr := "0.00"
			if g.closeDec.Sign() >= 0 {
				gCloseDebitStr = formatAmountDec(&gCloseVal)
			} else {
				gCloseCreditStr = formatAmountDec(&gCloseVal)
			}

			gNode := trialBalanceNodeDTO{
				ID:             pgName,
				Name:           pgName,
				IsLedger:       false,
				OpeningBalance: formatAmountDec(&gOpenVal),
				OpeningType:    gOpenType,
				DebitTotal:     formatAmountDec(&g.debitDec),
				CreditTotal:    formatAmountDec(&g.creditDec),
				ClosingDebit:   gCloseDebitStr,
				ClosingCredit:  gCloseCreditStr,
				ClosingBalance: formatAmountDec(&gCloseVal),
				ClosingType:    gCloseType,
				Children:       g.children,
			}
			nodes = append(nodes, gNode)
		}

		if nodes == nil {
			nodes = []trialBalanceNodeDTO{}
		}

		resp := trialBalanceResponseDTO{
			Nodes:       nodes,
			TotalDebit:  formatAmountDec(&totalDebitDec),
			TotalCredit: formatAmountDec(&totalCreditDec),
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

		type pnlItem struct {
			LedgerName   string `json:"ledger_name"`
			ParentGroup  string `json:"parent_group"`
			PrimaryGroup string `json:"primary_group"`
			NetAmount    string `json:"net_amount"`
		}

		var items []pnlItem
		err = store.WithTenantTx(r.Context(), pool, companyID, func(tx pgx.Tx) error {
			rows, err := tx.Query(r.Context(), `
				SELECT ledger_name, parent_group, primary_group, net_amount::text
				FROM reports.pnl
				WHERE company_id = $1
				ORDER BY primary_group, ledger_name
			`, companyID)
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
			if d, cond, err := apd.NewFromString(item.NetAmount); err == nil && !cond.Any() {
				amtDec = *d
			}
			pg := strings.TrimSpace(item.PrimaryGroup)

			switch {
			case pg == "Sales Accounts" || pg == "Direct Incomes" || pg == "Indirect Incomes" || strings.Contains(strings.ToLower(pg), "sales") || strings.Contains(strings.ToLower(pg), "income"):
				salesItems = append(salesItems, pnlSectionItemDTO{Name: item.LedgerName, ParentGroup: item.ParentGroup, Amount: formatAmountDec(&amtDec)})
				_, _ = apdCtx.Add(&salesTotalDec, &salesTotalDec, &amtDec)
			case pg == "Purchase Accounts" || pg == "Direct Expenses" || strings.Contains(strings.ToLower(pg), "purchase") || strings.Contains(strings.ToLower(pg), "direct expense"):
				cogsItems = append(cogsItems, pnlSectionItemDTO{Name: item.LedgerName, ParentGroup: item.ParentGroup, Amount: formatAmountDec(&amtDec)})
				_, _ = apdCtx.Add(&cogsTotalDec, &cogsTotalDec, &amtDec)
			case pg == "Indirect Expenses" || strings.Contains(strings.ToLower(pg), "indirect expense"):
				indirectItems = append(indirectItems, pnlSectionItemDTO{Name: item.LedgerName, ParentGroup: item.ParentGroup, Amount: formatAmountDec(&amtDec)})
				_, _ = apdCtx.Add(&indirectTotalDec, &indirectTotalDec, &amtDec)
			default:
				if amtDec.Sign() >= 0 {
					salesItems = append(salesItems, pnlSectionItemDTO{Name: item.LedgerName, ParentGroup: item.ParentGroup, Amount: formatAmountDec(&amtDec)})
					_, _ = apdCtx.Add(&salesTotalDec, &salesTotalDec, &amtDec)
				} else {
					absAmt := apd.New(0, 0)
					absAmt.Abs(&amtDec)
					indirectItems = append(indirectItems, pnlSectionItemDTO{Name: item.LedgerName, ParentGroup: item.ParentGroup, Amount: formatAmountDec(absAmt)})
					_, _ = apdCtx.Add(&indirectTotalDec, &indirectTotalDec, absAmt)
				}
			}
		}

		salesRev := pnlSectionDTO{SectionName: "Sales & Revenue", Total: formatAmountDec(&salesTotalDec), Items: salesItems}
		cogs := pnlSectionDTO{SectionName: "Cost of Goods Sold & Direct Expenses", Total: formatAmountDec(&cogsTotalDec), Items: cogsItems}
		indirectExp := pnlSectionDTO{SectionName: "Indirect Expenses", Total: formatAmountDec(&indirectTotalDec), Items: indirectItems}

		var grossProfitDec, netProfitDec apd.Decimal
		_, _ = apdCtx.Sub(&grossProfitDec, &salesTotalDec, &cogsTotalDec)
		_, _ = apdCtx.Sub(&netProfitDec, &grossProfitDec, &indirectTotalDec)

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

		type bsItem struct {
			LedgerName     string `json:"ledger_name"`
			ParentGroup    string `json:"parent_group"`
			PrimaryGroup   string `json:"primary_group"`
			ClosingBalance string `json:"closing_balance"`
		}

		var items []bsItem
		err = store.WithTenantTx(r.Context(), pool, companyID, func(tx pgx.Tx) error {
			rows, err := tx.Query(r.Context(), `
				SELECT ledger_name, parent_group, primary_group, closing_balance::text
				FROM reports.balance_sheet
				WHERE company_id = $1
				ORDER BY primary_group, ledger_name
			`, companyID)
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
			return rows.Err()
		})

		if err != nil {
			log.Printf("[Balance Sheet Query Error]: %v", err)
			http.Error(w, "Internal server error", http.StatusInternalServerError)
			return
		}

		assets := []bsItemDTO{}
		liabilities := []bsItemDTO{}
		var totalAssetsDec, totalLiabilitiesDec apd.Decimal
		apdCtx := apd.BaseContext.WithPrecision(34)

		for _, item := range items {
			var amtDec apd.Decimal
			if d, cond, err := apd.NewFromString(item.ClosingBalance); err == nil && !cond.Any() {
				amtDec = *d
			}
			pg := strings.TrimSpace(item.PrimaryGroup)
			parent := strings.TrimSpace(item.ParentGroup)
			pgLower := strings.ToLower(pg)
			parentLower := strings.ToLower(parent)

			isAsset := pg == "Current Assets" || pg == "Fixed Assets" || pg == "Investments" || pg == "Bank Accounts" || pg == "Cash-in-hand" || pg == "Stock-in-hand" || pg == "Loans & Advances (Asset)" || pg == "Sundry Debtors" || pg == "Deposits (Asset)" || pg == "Misc. Expenses (ASSET)" || pg == "Branch / Divisions" ||
				strings.Contains(pgLower, "asset") || strings.Contains(pgLower, "bank") || strings.Contains(pgLower, "cash") || strings.Contains(pgLower, "investment") || strings.Contains(pgLower, "debtor") || strings.Contains(pgLower, "deposit") || strings.Contains(pgLower, "stock") ||
				strings.Contains(parentLower, "asset") || strings.Contains(parentLower, "bank") || strings.Contains(parentLower, "cash") || strings.Contains(parentLower, "investment") || strings.Contains(parentLower, "debtor") || strings.Contains(parentLower, "deposit") || strings.Contains(parentLower, "stock")

			isExplicitLiability := pg == "Capital Account" || pg == "Current Liabilities" || pg == "Loans (Liability)" || pg == "Sundry Creditors" || pg == "Duties & Taxes" || pg == "Provisions" || pg == "Secured Loans" || pg == "Unsecured Loans" || pg == "Bank OD A/c" || pg == "Bank OCC A/c" || strings.Contains(pgLower, "creditor") || strings.Contains(pgLower, "liability")

			if !isAsset && !isExplicitLiability && amtDec.Sign() > 0 {
				isAsset = true
			}

			absAmt := apd.New(0, 0)
			absAmt.Abs(&amtDec)
			if isAsset {
				assets = append(assets, bsItemDTO{Name: item.LedgerName, Amount: formatAmountDec(absAmt)})
				_, _ = apdCtx.Add(&totalAssetsDec, &totalAssetsDec, absAmt)
			} else {
				liabilities = append(liabilities, bsItemDTO{Name: item.LedgerName, Amount: formatAmountDec(absAmt)})
				_, _ = apdCtx.Add(&totalLiabilitiesDec, &totalLiabilitiesDec, absAmt)
			}
		}

		var workingCapitalDec, diffDec apd.Decimal
		_, _ = apdCtx.Sub(&workingCapitalDec, &totalAssetsDec, &totalLiabilitiesDec)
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
				WHERE company_id = $1 AND is_deleted = FALSE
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
			"sales_revenue":    formatAmountDec(&salesDec),
			"gross_margin":     grossMarginVal,
			"net_profit":       formatAmountDec(&netDec),
			"anomalies_count":  anomaliesCount,
			"recent_vouchers":  recentVouchers,
		})
	}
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

		type ledgerDTO struct {
			Name           string `json:"name"`
			Parent         string `json:"parent"`
			PAN            string `json:"pan"`
			OpeningBalance string `json:"opening_balance"`
			ClosingBalance string `json:"closing_balance"`
		}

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
		json.NewEncoder(w).Encode(map[string]any{
			"data": items,
		})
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

		type voucherDTO struct {
			Date            string `json:"date"`
			VoucherType     string `json:"voucher_type"`
			VoucherNumber   string `json:"voucher_number"`
			PartyLedgerName string `json:"party_ledger_name"`
			Amount          string `json:"amount"`
			Narration       string `json:"narration"`
		}

		var items []voucherDTO
		err = store.WithTenantTx(r.Context(), pool, companyID, func(tx pgx.Tx) error {
			rows, queryErr := tx.Query(r.Context(), `
				SELECT vch_date::text, voucher_type, voucher_number, COALESCE(party_ledger, 'Unspecified'), amount::text, COALESCE(narration, '')
				FROM tally.vouchers
				WHERE company_id = $1 AND is_deleted = FALSE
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
		json.NewEncoder(w).Encode(map[string]any{
			"data": items,
		})
	}
}
