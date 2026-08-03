package service

import (
	"context"
	"fmt"
	"time"

	"business_data_view/internal/tallywire"
	"github.com/cockroachdb/apd/v3"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

type ReconcileResult struct {
	CompanyID   uuid.UUID `json:"company_id"`
	MonthStart  time.Time `json:"month_start"`
	HasMismatch bool      `json:"has_mismatch"`
	LocalDebit  string    `json:"local_debit"`
	LocalCredit string    `json:"local_credit"`
	TallyDebit  string    `json:"tally_debit"`
	TallyCredit string    `json:"tally_credit"`
}

type TallyClient interface {
	FetchTallyMonthlyTotals(ctx context.Context, start, end time.Time) (*tallywire.MonthlyTotals, error)
}

type ReconcileService struct {
	pool   *pgxpool.Pool
	client TallyClient
}

func NewReconcileService(pool *pgxpool.Pool, client TallyClient) *ReconcileService {
	return &ReconcileService{pool: pool, client: client}
}

func (s *ReconcileService) ReconcileMonth(ctx context.Context, companyID uuid.UUID, yearMonth string) (ReconcileResult, error) {
	if s == nil || s.pool == nil {
		return ReconcileResult{}, fmt.Errorf("database pool is uninitialized")
	}

	start, err := time.Parse("2006-01", yearMonth)
	if err != nil {
		return ReconcileResult{}, fmt.Errorf("invalid yearMonth format %q: %w", yearMonth, err)
	}
	end := start.AddDate(0, 1, -1)

	var localDebitStr, localCreditStr string
	err = s.pool.QueryRow(ctx, `
		SELECT 
			CAST(COALESCE(SUM(CASE WHEN vl.side = 'debit' THEN vl.amount ELSE 0 END), 0) AS VARCHAR), 
			CAST(COALESCE(SUM(CASE WHEN vl.side = 'credit' THEN vl.amount ELSE 0 END), 0) AS VARCHAR)
		FROM tally.voucher_lines vl
		JOIN tally.vouchers v ON vl.company_id = v.company_id AND vl.voucher_guid = v.voucher_guid
		WHERE v.company_id = $1 AND v.vch_date >= $2 AND v.vch_date <= $3
		  AND (v.is_deleted IS NULL OR v.is_deleted = false)
		  AND (v.is_cancelled IS NULL OR v.is_cancelled = false)
		  AND (v.is_optional IS NULL OR v.is_optional = false)
		  AND (v.is_scenario IS NULL OR v.is_scenario = false)
		  AND (v.is_postdated IS NULL OR v.is_postdated = false)
	`, companyID, start.Format("2006-01-02"), end.Format("2006-01-02")).Scan(&localDebitStr, &localCreditStr)
	if err != nil {
		return ReconcileResult{}, fmt.Errorf("failed to query local totals: %w", err)
	}

	dLocalDebit, condLD, err := apd.NewFromString(localDebitStr)
	if err != nil || condLD.Any() {
		return ReconcileResult{}, fmt.Errorf("invalid local debit format: %w", err)
	}
	dLocalCredit, condLC, err := apd.NewFromString(localCreditStr)
	if err != nil || condLC.Any() {
		return ReconcileResult{}, fmt.Errorf("invalid local credit format: %w", err)
	}

	var tallyDebitStr, tallyCreditStr string
	if s.client == nil {
		return ReconcileResult{}, fmt.Errorf("tally client uninitialized for reconciliation")
	}
	tallyRep, err := s.client.FetchTallyMonthlyTotals(ctx, start, end)
	if err != nil {
		return ReconcileResult{}, fmt.Errorf("tally client unavailable for reconciliation: %w", err)
	}
	if tallyRep == nil || (tallyRep.DebitTotal == "" && tallyRep.CreditTotal == "") {
		return ReconcileResult{}, fmt.Errorf("tally monthly totals missing for period %s to %s", start.Format("2006-01-02"), end.Format("2006-01-02"))
	}
	tallyDebitStr = tallyRep.DebitTotal
	tallyCreditStr = tallyRep.CreditTotal

	dTallyDebit, condTD, err := apd.NewFromString(tallyDebitStr)
	if err != nil || condTD.Any() {
		return ReconcileResult{}, fmt.Errorf("invalid Tally debit format: %w", err)
	}
	dTallyCredit, condTC, err := apd.NewFromString(tallyCreditStr)
	if err != nil || condTC.Any() {
		return ReconcileResult{}, fmt.Errorf("invalid Tally credit format: %w", err)
	}

	apdCondCtx := apd.BaseContext.WithPrecision(28)
	var qLocalDebit, qLocalCredit, qTallyDebit, qTallyCredit apd.Decimal
	apdCondCtx.Quantize(&qLocalDebit, dLocalDebit, -2)
	apdCondCtx.Quantize(&qLocalCredit, dLocalCredit, -2)
	apdCondCtx.Quantize(&qTallyDebit, dTallyDebit, -2)
	apdCondCtx.Quantize(&qTallyCredit, dTallyCredit, -2)

	res := ReconcileResult{
		CompanyID:   companyID,
		MonthStart:  start,
		LocalDebit:  qLocalDebit.String(),
		LocalCredit: qLocalCredit.String(),
		TallyDebit:  qTallyDebit.String(),
		TallyCredit: qTallyCredit.String(),
	}

	if qLocalDebit.Cmp(&qTallyDebit) != 0 || qLocalCredit.Cmp(&qTallyCredit) != 0 {
		res.HasMismatch = true
	}
	return res, nil
}
