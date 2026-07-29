# Phase 4 Addendum: Statutory & Compliance Queries

This document defines the technical specifications, SQL views, and Go logic for building the standard financial registers, financial statements (P&L and Balance Sheet), and anomaly compliance reports.

Following the project's multi-application architecture, these reports are partitioned into two distinct layers:
1. **Tally Sync Layer (First Application - Connector/Ingestion Core):** Responsible for ensuring data parity. It directly retrieves standard reports from Tally XML (Trial Balance, active GUID keys) to run monthly reconciliation checks, and mirrors Tally-native state (Bank Reconciliation clearing dates and Post-Dated Cheque flags).
2. **Analytics/Application Layer (Second Application - Cloud Reporting Core):** Responsible for executing statutory accounting reports (`reports.*` namespace) and value-added audits (`analytics.*` namespace) natively inside PostgreSQL using `pgx/v5`.

---

## 1. Tally Sync Layer (First Application)

The sync layer's role is verification and direct state mirroring from Tally.

### 1.1 Direct Tally Report Extraction (TDL/XML)
To perform validation audits, the Connector queries Tally for its native Trial Balance.

```xml
<ENVELOPE>
    <HEADER>
        <VERSION>1</VERSION>
        <TALLYREQUEST>Export Data</TALLYREQUEST>
        <TYPE>Collection</TYPE>
        <ID>NativeTrialBalanceExport</ID>
    </HEADER>
    <BODY>
        <DESC>
            <STATICVARIABLES>
                <SVCOMPANYNAME>Demo Company</SVCOMPANYNAME>
                <SVFROMDATE>2026-04-01</SVFROMDATE>
                <SVTODATE>2026-04-30</SVTODATE>
            </STATICVARIABLES>
            <TDL>
                <TDLUSERDEF Type="Collection" Name="NativeTrialBalanceExport">
                    <TYPE>Ledger</TYPE>
                    <FETCH>NAME, PARENT, OPENINGBALANCE, DEBITAMT, CREDITAMT, CLOSINGBALANCE</FETCH>
                    <!-- Exclude ledgers with zero balances across opening, closing, and transactions -->
                    <FILTER>NonZeroBalances</FILTER>
                </TDLUSERDEF>
                <TDLUSERDEF Type="System" Name="Formula">
                    <Name>NonZeroBalances</Name>
                    <Formula>not $$IsEmpty:$$ClosingBalance and not $$IsZero:$$ClosingBalance</Formula>
                </TDLUSERDEF>
            </TDL>
        </DESC>
    </BODY>
</ENVELOPE>
```

### 1.2 Monthly Reconciliation Harness (Go-Side / Native pgx/v5)
The `ReconcileService` (running inside `finance_server` during integration runs) compares the local Postgres sums against the live Tally Trial Balance month-by-month. When a balance discrepancy is found, it automatically schedules a targeted, monthly backfill for that specific month instead of pulling the entire year.

```go
package service

import (
	"context"
	"fmt"
	"time"

	"github.com/cockroachdb/apd"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

type ReconcileResult struct {
	CompanyID   uuid.UUID
	MonthStart  time.Time
	HasMismatch bool
	LocalDebit  string
	LocalCredit string
	TallyDebit  string
	TallyCredit string
}

type ReconcileService struct {
	pool   *pgxpool.Pool
	client TallyClient
}

func (s *ReconcileService) ReconcileMonth(ctx context.Context, companyID uuid.UUID, yearMonth string) (ReconcileResult, error) {
	// Parse date boundaries (e.g. "2026-04")
	start, _ := time.Parse("2006-01", yearMonth)
	end := start.AddDate(0, 1, -1)

	var localDebitStr, localCreditStr string
	err := s.pool.QueryRow(ctx, `
		SELECT 
			CAST(COALESCE(SUM(CASE WHEN vl.side = 'debit' THEN vl.amount ELSE 0 END), 0) AS VARCHAR), 
			CAST(COALESCE(SUM(CASE WHEN vl.side = 'credit' THEN vl.amount ELSE 0 END), 0) AS VARCHAR)
		FROM tally.voucher_lines vl
		JOIN tally.vouchers v ON vl.voucher_guid = v.voucher_guid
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

	// 2. Fetch monthly totals directly from Tally XML
	tallyRep, err := s.client.FetchTallyMonthlyTotals(ctx, start, end)
	if err != nil {
		return ReconcileResult{}, err
	}

	// 3. Parse and compare using high-precision APD arithmetic
	dLocalDebit, _, err := apd.NewFromString(localDebitStr)
	if err != nil {
		return ReconcileResult{}, fmt.Errorf("invalid local debit format: %w", err)
	}
	dLocalCredit, _, err := apd.NewFromString(localCreditStr)
	if err != nil {
		return ReconcileResult{}, fmt.Errorf("invalid local credit format: %w", err)
	}
	dTallyDebit, _, err := apd.NewFromString(tallyRep.DebitTotal)
	if err != nil {
		return ReconcileResult{}, fmt.Errorf("invalid Tally debit format: %w", err)
	}
	dTallyCredit, _, err := apd.NewFromString(tallyRep.CreditTotal)
	if err != nil {
		return ReconcileResult{}, fmt.Errorf("invalid Tally credit format: %w", err)
	}

	res := ReconcileResult{
		CompanyID:   companyID,
		MonthStart:  start,
		LocalDebit:  dLocalDebit.Text('f'),
		LocalCredit: dLocalCredit.Text('f'),
		TallyDebit:  dTallyDebit.Text('f'),
		TallyCredit: dTallyCredit.Text('f'),
	}

	if dLocalDebit.Cmp(dTallyDebit) != 0 || dLocalCredit.Cmp(dTallyCredit) != 0 {
		res.HasMismatch = true
	}
	return res, nil
}
```

---

## 2. Analytics/Application Layer Statutory Views (`reports.*`)

These views execute inside PostgreSQL, mirroring Tally's standard statutory screens and financial statements.

### 2.1 Day Book View
Registers all active accounting vouchers chronologically.

```sql
CREATE OR REPLACE VIEW reports.daybook AS
SELECT 
    v.company_id,
    v.voucher_guid,
    v.vch_date,
    v.voucher_number,
    v.voucher_type,
    v.party_ledger,
    v.party_ledger_guid,
    v.amount,
    v.narration
FROM tally.vouchers v
WHERE NOT v.is_deleted 
  AND NOT v.is_cancelled 
  AND NOT v.is_optional
  AND NOT v.is_scenario
  AND NOT v.is_postdated
ORDER BY v.company_id, v.vch_date, v.voucher_number;
```

### 2.2 Cash & Bank Books View
Retrieves transactions specifically affecting Bank or Cash ledgers.

```sql
CREATE OR REPLACE VIEW reports.cash_bank_books AS
SELECT 
    v.company_id,
    vl.voucher_guid,
    v.vch_date,
    v.voucher_number,
    v.voucher_type,
    l.name AS bank_cash_ledger,
    -- Invert signs: in double-entry, a Debit to Cash/Bank is a positive cash flow
    CASE WHEN vl.side = 'debit' THEN vl.amount ELSE -vl.amount END AS cash_flow_amount,
    vl.narration AS line_narration
FROM tally.voucher_lines vl
JOIN tally.vouchers v ON vl.company_id = v.company_id AND vl.voucher_guid = v.voucher_guid
JOIN tally.ledgers l ON vl.company_id = l.company_id AND vl.ledger_guid = l.ledger_guid
WHERE NOT v.is_deleted AND NOT v.is_cancelled AND NOT v.is_optional AND NOT v.is_scenario AND NOT v.is_postdated
  AND (l.parent_group = 'Bank Accounts' OR l.parent_group = 'Cash-in-hand');
```

### 2.3 Sales & Purchase Registers
Provides transactional sales and purchase details.

```sql
CREATE OR REPLACE VIEW reports.sales_register AS
SELECT * FROM reports.daybook WHERE voucher_type = 'Sales';

CREATE OR REPLACE VIEW reports.purchase_register AS
SELECT * FROM reports.daybook WHERE voucher_type = 'Purchase';
```

### 2.4 Ledger Vouchers Report (Transaction Ledger Cards)
Generates the chronological running balance for any individual ledger.

```sql
CREATE OR REPLACE VIEW reports.ledger_vouchers AS
SELECT 
    vl.company_id,
    vl.ledger_guid,
    vl.ledger_name,
    v.vch_date,
    v.voucher_number,
    v.voucher_type,
    v.party_ledger,
    v.party_ledger_guid,
    CASE WHEN vl.side = 'debit' THEN vl.amount ELSE 0.00 END AS debit_amount,
    CASE WHEN vl.side = 'credit' THEN vl.amount ELSE 0.00 END AS credit_amount,
    vl.narration
FROM tally.voucher_lines vl
JOIN tally.vouchers v ON vl.company_id = v.company_id AND vl.voucher_guid = v.voucher_guid
WHERE NOT v.is_deleted AND NOT v.is_cancelled AND NOT v.is_optional AND NOT v.is_scenario AND NOT v.is_postdated
ORDER BY vl.company_id, vl.ledger_guid, v.vch_date, v.voucher_number;
```

### 2.5 Trial Balance View
Generates summary debit, credit, and closing balances per ledger per tenant company.
*(Note: `tally.ledgers.opening_balance` follows signed double-entry conventions—Debit balances are stored as positive values `$+$`, Credit balances as negative values `$-$`. This guarantees that `SUM(closing_balance)` across all ledgers for any company equals exactly `0.00`).*

```sql
CREATE OR REPLACE VIEW reports.trial_balance AS
SELECT
    l.company_id,
    l.ledger_guid,
    l.name AS ledger_name,
    l.parent_group,
    l.opening_balance,
    COALESCE(SUM(CASE WHEN v.voucher_guid IS NOT NULL AND vl.side = 'debit' THEN vl.amount ELSE 0 END), 0) AS total_debit,
    COALESCE(SUM(CASE WHEN v.voucher_guid IS NOT NULL AND vl.side = 'credit' THEN vl.amount ELSE 0 END), 0) AS total_credit,
    l.opening_balance
      + COALESCE(SUM(CASE WHEN v.voucher_guid IS NOT NULL AND vl.side = 'debit' THEN vl.amount 
                          WHEN v.voucher_guid IS NOT NULL AND vl.side = 'credit' THEN -vl.amount ELSE 0 END), 0) AS closing_balance
FROM tally.ledgers l
LEFT JOIN tally.voucher_lines vl
  ON vl.company_id = l.company_id AND vl.ledger_guid = l.ledger_guid
LEFT JOIN tally.vouchers v
  ON v.company_id = vl.company_id AND v.voucher_guid = vl.voucher_guid
 AND NOT v.is_deleted AND NOT v.is_cancelled AND NOT v.is_optional AND NOT v.is_scenario AND NOT v.is_postdated
WHERE NOT l.is_deleted
GROUP BY l.company_id, l.ledger_guid, l.name, l.parent_group, l.opening_balance;
```

### 2.6 Profit & Loss (P&L) Statement View
Aggregates net income and expense ledger transactions by primary group hierarchy.

```sql
CREATE OR REPLACE VIEW reports.pnl AS
SELECT
    l.company_id,
    l.ledger_guid,
    l.name AS ledger_name,
    l.parent_group,
    COALESCE(g.primary_group, l.parent_group) AS primary_group,
    COALESCE(SUM(CASE WHEN v.voucher_guid IS NOT NULL AND vl.side = 'debit' THEN vl.amount 
                        WHEN v.voucher_guid IS NOT NULL AND vl.side = 'credit' THEN -vl.amount ELSE 0 END), 0) AS net_amount
FROM tally.ledgers l
LEFT JOIN tally.groups g ON l.company_id = g.company_id AND l.parent_group = g.name
LEFT JOIN tally.voucher_lines vl ON vl.company_id = l.company_id AND vl.ledger_guid = l.ledger_guid
LEFT JOIN tally.vouchers v ON v.company_id = vl.company_id AND v.voucher_guid = vl.voucher_guid
 AND NOT v.is_deleted AND NOT v.is_cancelled AND NOT v.is_optional AND NOT v.is_scenario AND NOT v.is_postdated
WHERE NOT l.is_deleted
  AND (
      COALESCE(g.primary_group, l.parent_group) IN ('Sales Accounts', 'Purchase Accounts', 'Direct Expenses', 'Indirect Expenses', 'Direct Incomes', 'Indirect Incomes')
      OR COALESCE(g.is_revenue, FALSE) = TRUE
  )
GROUP BY l.company_id, l.ledger_guid, l.name, l.parent_group, COALESCE(g.primary_group, l.parent_group);
```

### 2.7 Balance Sheet View
Aggregates asset, liability, and equity ledger balances by primary group hierarchy.

```sql
CREATE OR REPLACE VIEW reports.balance_sheet AS
SELECT
    l.company_id,
    l.ledger_guid,
    l.name AS ledger_name,
    l.parent_group,
    COALESCE(g.primary_group, l.parent_group) AS primary_group,
    l.opening_balance
      + COALESCE(SUM(CASE WHEN v.voucher_guid IS NOT NULL AND vl.side = 'debit' THEN vl.amount 
                          WHEN v.voucher_guid IS NOT NULL AND vl.side = 'credit' THEN -vl.amount ELSE 0 END), 0) AS closing_balance
FROM tally.ledgers l
LEFT JOIN tally.groups g ON l.company_id = g.company_id AND l.parent_group = g.name
LEFT JOIN tally.voucher_lines vl ON vl.company_id = l.company_id AND vl.ledger_guid = l.ledger_guid
LEFT JOIN tally.vouchers v ON v.company_id = vl.company_id AND v.voucher_guid = vl.voucher_guid
 AND NOT v.is_deleted AND NOT v.is_cancelled AND NOT v.is_optional AND NOT v.is_scenario AND NOT v.is_postdated
WHERE NOT l.is_deleted
  AND (
      COALESCE(g.primary_group, l.parent_group) NOT IN ('Sales Accounts', 'Purchase Accounts', 'Direct Expenses', 'Indirect Expenses', 'Direct Incomes', 'Indirect Incomes')
      AND COALESCE(g.is_revenue, FALSE) = FALSE
  )
GROUP BY l.company_id, l.ledger_guid, l.name, l.parent_group, COALESCE(g.primary_group, l.parent_group), l.opening_balance;
```

---

## 3. Analytics/Application Layer Compliance Views (`analytics.*`)

These queries audit the synced ledger entries to identify compliance risks, anomalies, and pattern infractions.

### 3.1 Place of Supply vs. Tax Type Mismatch (GST Module 4.2)
Flags transactions where CGST/SGST is applied on interstate trades, or IGST is applied on intrastate trades (joined on stable `party_ledger_guid`).

```sql
CREATE OR REPLACE VIEW analytics.gst_tax_mismatch AS
WITH party_states AS (
    SELECT 
        l.company_id,
        l.ledger_guid,
        l.name AS party_name,
        l.state AS party_state,
        c.state AS company_state
    FROM tally.ledgers l
    JOIN tally.companies c ON l.company_id = c.company_id
    WHERE l.party_type IN ('Regular', 'Composition')
),
gst_vouchers AS (
    SELECT 
        vl.company_id,
        vl.voucher_guid,
        MAX(CASE WHEN l.tax_subtype IN ('gst_cgst','gst_sgst') OR (l.tax_subtype IS NULL AND (l.name LIKE '%CGST%' OR l.name LIKE '%SGST%')) THEN 1 ELSE 0 END) AS has_intra_tax,
        MAX(CASE WHEN l.tax_subtype = 'gst_igst' OR (l.tax_subtype IS NULL AND l.name LIKE '%IGST%') THEN 1 ELSE 0 END) AS has_inter_tax
    FROM tally.voucher_lines vl
    JOIN tally.ledgers l ON vl.company_id = l.company_id AND vl.ledger_guid = l.ledger_guid
    GROUP BY vl.company_id, vl.voucher_guid
)
SELECT 
    v.company_id,
    v.voucher_guid,
    v.voucher_number,
    v.vch_date,
    v.party_ledger,
    ps.party_state,
    ps.company_state,
    CASE 
        WHEN ps.party_state = ps.company_state AND gv.has_inter_tax = 1 THEN 'IGST applied on Intrastate transaction'
        WHEN ps.party_state != ps.company_state AND gv.has_intra_tax = 1 THEN 'CGST/SGST applied on Interstate transaction'
        ELSE NULL
    END AS mismatch_reason
FROM tally.vouchers v
JOIN party_states ps ON v.company_id = ps.company_id AND v.party_ledger_guid = ps.ledger_guid
JOIN gst_vouchers gv ON v.company_id = gv.company_id AND v.voucher_guid = gv.voucher_guid
WHERE mismatch_reason IS NOT NULL;
```

### 3.2 No-PAN Higher Rate Deduction Check (TDS Module 5.3)
Flags vendors where TDS is deducted at standard lower rates despite missing a PAN (joined on stable `party_ledger_guid`).

```sql
CREATE OR REPLACE VIEW analytics.tds_no_pan_violations AS
WITH base_expenses AS (
    SELECT vl_base.company_id, vl_base.voucher_guid, SUM(vl_base.amount) AS base_amount
    FROM tally.voucher_lines vl_base
    WHERE vl_base.side = 'debit'
    GROUP BY vl_base.company_id, vl_base.voucher_guid
)
SELECT 
    v.company_id,
    v.voucher_guid,
    v.voucher_number,
    v.vch_date,
    v.party_ledger AS vendor_name,
    vendor.pan AS vendor_pan,
    vl.amount AS tds_deduction_amount,
    -- Compute effective rate based on debit expense lines ratio rather than total voucher header
    (vl.amount / NULLIF(be.base_amount, 0)) * 100 AS effective_tds_rate
FROM tally.voucher_lines vl
JOIN tally.vouchers v ON vl.company_id = v.company_id AND vl.voucher_guid = v.voucher_guid
JOIN tally.ledgers l ON vl.company_id = l.company_id AND vl.ledger_guid = l.ledger_guid -- TDS tax ledger
JOIN tally.ledgers vendor ON v.company_id = vendor.company_id AND v.party_ledger_guid = vendor.ledger_guid -- Vendor ledger
LEFT JOIN base_expenses be ON v.company_id = be.company_id AND v.voucher_guid = be.voucher_guid
WHERE l.parent_group = 'Duties & Taxes'
  AND (l.tax_subtype = 'tds' OR l.name LIKE '%TDS%' OR l.name LIKE '%Withholding%')
  AND v.voucher_type = 'Journal'
  AND (vendor.pan IS NULL OR vendor.pan = '' OR vendor.pan = 'PANNOTAVAILABLE')
  AND (vl.amount / NULLIF(be.base_amount, 0)) * 100 < 20.00;
```

### 3.3 Related-Party Proxy Address Detection (Statutory Module 6.4)
Identifies distinct vendor accounts that share duplicate contact numbers or addresses, signaling potential related-party/proxy transaction channels.

```sql
CREATE OR REPLACE VIEW analytics.related_party_proxies AS
SELECT 
    l1.company_id,
    l1.name AS vendor_a,
    l2.name AS vendor_b,
    l1.address,
    l1.phone,
    l1.pan
FROM tally.ledgers l1
JOIN tally.ledgers l2 ON l1.company_id = l2.company_id 
  AND l1.ledger_guid < l2.ledger_guid -- Prevent self-joining and duplicate swap pairs
WHERE NOT l1.is_deleted AND NOT l2.is_deleted
  AND (
      (l1.address = l2.address AND l1.address IS NOT NULL AND l1.address != '')
      OR (l1.phone = l2.phone AND l1.phone IS NOT NULL AND l1.phone != '')
      OR (l1.pan = l2.pan AND l1.pan IS NOT NULL AND l1.pan != '')
  );
```

### 3.4 Cash Payment Statutory Threshold Warning (Statutory Module 6.1)
Flags single-day aggregate cash payments made to a single party crossing the statutory tax disallowance limit (e.g. ₹10,000 in India).

```sql
CREATE OR REPLACE VIEW analytics.cash_threshold_violations AS
SELECT 
    v.company_id,
    v.vch_date,
    v.party_ledger_guid,
    v.party_ledger AS party_name,
    SUM(vl.amount) AS total_cash_paid_today
FROM tally.voucher_lines vl
JOIN tally.vouchers v ON vl.company_id = v.company_id AND vl.voucher_guid = v.voucher_guid
JOIN tally.ledgers l ON vl.company_id = l.company_id AND vl.ledger_guid = l.ledger_guid
WHERE vl.side = 'credit' -- Cash leaving our books
  AND v.party_ledger_guid IS NOT NULL
  AND l.parent_group = 'Cash-in-hand' -- Paid out of any Cash-in-Hand ledger
GROUP BY v.company_id, v.vch_date, v.party_ledger_guid, v.party_ledger
HAVING SUM(vl.amount) > 10000.00;
```

### 3.5 Benford's Law First-Digit Extraction (Anomaly Module 7.2)
Calculates first-digit frequency distribution on variable ledgers (grouped by stable `ledger_guid`) to detect manual manipulation anomalies, truncating to whole integer amounts $\ge 1$ to prevent decimal formatting skew.

```sql
CREATE OR REPLACE VIEW analytics.benfords_law_check AS
WITH first_digits AS (
    SELECT 
        company_id,
        ledger_guid,
        ledger_name,
        -- Extract first significant digit from the whole-integer part of amounts >= 1
        substring(trunc(abs(amount))::text FROM '^[1-9]') AS first_digit
    FROM tally.voucher_lines
    WHERE amount >= 1.00
)
SELECT 
    company_id,
    ledger_guid,
    ledger_name,
    first_digit::integer AS first_digit,
    COUNT(*) AS digit_occurrence,
    (COUNT(*)::numeric / NULLIF(SUM(COUNT(*)) OVER (PARTITION BY company_id, ledger_guid), 0)) * 100.0 AS occurrence_percentage
FROM first_digits
WHERE first_digit IS NOT NULL
GROUP BY company_id, ledger_guid, ledger_name, first_digit
ORDER BY company_id, ledger_name, first_digit;
```

### 3.6 Same-Day Reversals (Pattern Module 9.1)
Identifies same-day offsetting entries for the same amount on the same account, indicating rapid corrections or potential audit hiding.

```sql
CREATE OR REPLACE VIEW analytics.same_day_reversals AS
SELECT 
    vl1.company_id,
    vl1.voucher_guid AS original_voucher_guid,
    vl2.voucher_guid AS reversal_voucher_guid,
    v1.vch_date,
    vl1.ledger_guid,
    vl1.ledger_name,
    vl1.amount
FROM tally.voucher_lines vl1
JOIN tally.voucher_lines vl2 ON vl1.company_id = vl2.company_id
  AND vl1.ledger_guid = vl2.ledger_guid
  AND vl1.amount = vl2.amount
  AND vl1.side = 'debit' AND vl2.side = 'credit'
JOIN tally.vouchers v1 ON vl1.company_id = v1.company_id AND vl1.voucher_guid = v1.voucher_guid
JOIN tally.vouchers v2 ON vl2.company_id = v2.company_id AND vl2.voucher_guid = v2.voucher_guid
WHERE v1.vch_date = v2.vch_date
  AND vl1.voucher_guid < vl2.voucher_guid; -- Avoid duplicate matching pairs
```

### 3.7 Transaction Structuring / Limit Splitting Warnings (Pattern Module 9.2)
Detects multiple cash transactions created for the same party within a 3-day window that individually fall just under a statutory cash limit (e.g. ₹9,000–₹9,999 to avoid ₹10,000 cash limits under Section 40A(3)).

```sql
CREATE OR REPLACE VIEW analytics.structured_payments AS
WITH cash_vouchers AS (
    SELECT DISTINCT vl.company_id, vl.voucher_guid
    FROM tally.voucher_lines vl
    JOIN tally.ledgers l ON vl.company_id = l.company_id AND vl.ledger_guid = l.ledger_guid
    WHERE l.parent_group = 'Cash-in-hand'
)
SELECT 
    v1.company_id,
    v1.voucher_guid AS voucher_a,
    v2.voucher_guid AS voucher_b,
    v1.vch_date AS date_a,
    v2.vch_date AS date_b,
    v1.party_ledger_guid,
    v1.party_ledger,
    v1.amount AS amount_a,
    v2.amount AS amount_b,
    (v1.amount + v2.amount) AS aggregate_amount
FROM tally.vouchers v1
JOIN tally.vouchers v2 ON v1.company_id = v2.company_id
  AND v1.party_ledger_guid = v2.party_ledger_guid
  AND v1.voucher_guid < v2.voucher_guid
JOIN cash_vouchers cv1 ON v1.company_id = cv1.company_id AND v1.voucher_guid = cv1.voucher_guid
JOIN cash_vouchers cv2 ON v2.company_id = cv2.company_id AND v2.voucher_guid = cv2.voucher_guid
WHERE abs(v1.vch_date - v2.vch_date) <= 3
  -- Individual transactions are just below statutory cash limit (between 9,000 and 9,999)
  AND v1.amount >= 9000.00 AND v1.amount < 10000.00
  AND v2.amount >= 9000.00 AND v2.amount < 10000.00;
```
