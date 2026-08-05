# Developer Guide 08: Financial Reporting & Compliance Engine

**Target Audience:** Financial Systems Engineers, Compliance Engineers, and AI Integration Developers.  
**Scope:** Statutory reporting SQL views (`reports.*`), Trial Balance, Profit & Loss, Balance Sheet, Monthly balance reconciliation service (`internal/service`), Compliance anomaly engine (`analytics.*`), and Vertex AI LLM Audit Digest agent (`internal/agent` using Google Go ADK v2).

---

## 1. Statutory Financial Reporting Views (`reports.*`)

Statutory financial reports are defined as real-time SQL views inside the `reports` database schema (`migrations/0014_financial_reporting_fixes.up.sql`).

```
┌────────────────────────────────────────────────────────────────────────┐
│                      STATUTORY REPORTING PIPELINE                      │
│                                                                        │
│   Raw Ledger Entries  ──►  reports.trial_balance    ──► Trial Balance  │
│   (tally.voucher_lines)                                    Report API  │
│                                │                                       │
│   Stock Valuations    ──►  reports.stock_           ──► P&L / Balance  │
│   (tally.stock_items)      valuation_entries               Sheet API   │
│                                │                                       │
│                                ├─► reports.pnl     ──────► P&L Report  │
│                                │                                       │
│                                ├─► reports.balance_sheet ──► Balance   │
│                                │                             Sheet     │
│                                └─► reports.daybook ────► Day Book      │
│                                    reports.cash_bank_books  Register   │
└────────────────────────────────────────────────────────────────────────┘
```

The HTTP handler layer in `internal/handler/` is organized into category-focused files:
- `reports_financial.go`: `TrialBalance`, `PnL`, `BalanceSheet` (supports dynamic `from_date` / `to_date` parameter filtering)
- `reports_registers.go`: `DayBook`, `CashBankBooks`, `SalesRegister`, `PurchaseRegister`
- `reports_ledgers.go`: `GetLedgers`, `LedgerVouchers`, `GetVouchers`
- `analytics_compliance.go`: `Anomalies`, `StatutoryAudit`
- `analytics_anomalies.go`: `PatternAudits` (Benford's Law, Same-Day Reversals, Structured Payments)
- `ai_agent.go`: `AIDigest`, `AIInsights`

### 1.1 Base Views (`reports.ledgers_all` & `reports.stock_valuation_entries`)
`reports.ledgers_all` is a pure passthrough for physical ledger masters from `tally.ledgers`.

`reports.stock_valuation_entries` serves as the single source of truth for stock valuation entries consumed across reporting views:
- **Opening Stock**: Classified under `primary_group = 'Direct Expenses'` (+amount debit).
- **Closing Stock Asset**: Classified under `primary_group = 'Current Assets'` (+amount asset).
- **Closing Stock Valuation Credit**: Classified under `primary_group = 'Direct Expenses'` (-amount valuation credit offsetting COGS).

```sql
CREATE OR REPLACE VIEW reports.stock_valuation_entries WITH (security_invoker = true) AS
SELECT
    company_id,
    md5(company_id::text || ':opening-stock')::uuid AS ledger_guid,
    'Opening Stock' AS ledger_name,
    'Current Assets' AS parent_group,
    'Direct Expenses' AS primary_group,
    COALESCE(SUM(opening_value), 0)::numeric(28,10) AS amount
FROM tally.stock_items
WHERE NOT is_deleted
GROUP BY company_id
HAVING SUM(opening_value) <> 0

UNION ALL

SELECT
    company_id,
    md5(company_id::text || ':closing-stock-asset')::uuid,
    'Closing Stock',
    'Current Assets',
    'Current Assets',
    COALESCE(SUM(closing_value), 0)::numeric(28,10)
FROM tally.stock_items
WHERE NOT is_deleted
GROUP BY company_id
HAVING SUM(closing_value) <> 0

UNION ALL

SELECT
    company_id,
    md5(company_id::text || ':closing-stock-cogs-credit')::uuid,
    'Closing Stock (Valuation Credit)',
    'Current Assets',
    'Direct Expenses',
    -1 * COALESCE(SUM(closing_value), 0)::numeric(28,10)
FROM tally.stock_items
WHERE NOT is_deleted
GROUP BY company_id
HAVING SUM(closing_value) <> 0;
```

### 1.2 Trial Balance View (`reports.trial_balance`)
Joins `reports.ledgers_all` and `reports.stock_valuation_entries` to aggregate ledger line debits and credits across opening balances and transactional movements per company and ledger.

### 1.3 Profit & Loss View (`reports.pnl`)
Combines ledger transactions belonging to Sales Accounts, Purchase Accounts, Direct Expenses, Indirect Expenses, Direct Incomes, and Indirect Incomes with Closing Stock valuation credit entries under `Direct Expenses` to compute exact Cost of Goods Sold ($\text{COGS} = \text{Opening Stock} + \text{Purchases} + \text{Direct Expenses} - \text{Closing Stock}$).

### 1.4 Balance Sheet View (`reports.balance_sheet`)
Combines asset, liability, and capital account balances with Closing Stock asset entries from `reports.stock_valuation_entries`. In Go handlers, period Net Profit flows into Liabilities (`Profit & Loss A/c (Current Period)`) and Working Capital is derived as $\text{Current Assets} - \text{Current Liabilities}$.

---

## 2. Monthly Balance Reconciliation Service (`internal/service`)

To detect discrepancies between Cloud Core aggregated balances and local Tally Prime monthly summaries, the `ReconcileService` compares monthly debit and credit totals.

```
                  ┌──────────────────────────────────────────────┐
                  │                ReconcileMonth                │
                  └──────────────────────┬───────────────────────┘
                                         │
                   ┌─────────────────────┴─────────────────────┐
                   ▼                                           ▼
      Cloud Core Monthly Totals                   Tally Prime Monthly Summary
      (SUM from tally.voucher_lines)             (TDL Monthly Summary Query)
                   │                                           │
                   └─────────────────────┬─────────────────────┘
                                         ▼
                     Compare Debit & Credit Sums per Month
                                         │
                            ┌────────────┴────────────┐
                       Matches?                  Mismatch?
                            │                         │
                            ▼                         ▼
                  VERIFIED Status             MISMATCH Status
                                              (Log Anomaly)
```

### Service Function Signature (`internal/service/reconcile.go`):
```go
func (s *ReconcileService) ReconcileMonth(
    ctx context.Context, 
    companyID uuid.UUID, 
    yearMonth string,
) (ReconcileResult, error)
```

---

## 3. Statutory Compliance Anomaly Engine (`analytics.*`)

The compliance engine consists of seven analytical SQL views that identify potential statutory violations and accounting anomalies:

### 3.1 GST Tax Mismatch View (`analytics.gst_tax_mismatch`)
Identifies sales or purchase vouchers where intrastate transactions carry IGST or interstate transactions carry CGST/SGST by comparing `tally.ledgers.state` with company state.

### 3.2 TDS Missing PAN Violations View (`analytics.tds_no_pan_violations`)
Identifies party ledgers subject to TDS deductions under Indian Income Tax Act where TDS has been deducted or credited without a valid 10-character PAN card number on record (`vendor.pan IS NULL` or `'PANNOTAVAILABLE'`).

### 3.3 Statutory Cash Threshold Violations View (`analytics.cash_threshold_violations`)
Identifies daily cash payments or receipts per party in `tally.vouchers` exceeding the statutory cash transaction threshold (₹10,000 under Section 40A(3) of Income Tax Act).

### 3.4 Structured Payments View (`analytics.structured_payments`)
Identifies suspicious split cash transactions made to the same party within 3 days to bypass statutory cash limits.

### 3.5 Related Party Proxies View (`analytics.related_party_proxies`)
Identifies distinct vendor ledgers sharing identical street addresses, telephone numbers, or PAN numbers across the company's chart of accounts.

### 3.6 Same-Day Reversals View (`analytics.same_day_reversals`)
Identifies high-value debit/credit reversal vouchers created and cancelled on the exact same date.

### 3.7 Benford's Law Check View (`analytics.benfords_law_check`)
Analyzes leading digit frequency distribution across transactional vouchers to flag non-conforming transaction amount distributions.

---

## 4. Vertex AI LLM Audit Digest Agent (`internal/agent`)

The platform integrates an automated AI Executive Digest generator using Google Go ADK v2 (`google.golang.org/adk/v2`) and Vertex AI Gemini (`gemini-3.6-flash`).

```
┌────────────────────────────────────────────────────────────────────────┐
│                        AI AUDIT DIGEST ARCHITECTURE                    │
│                                                                        │
│   Analytics Anomaly Views  ──►  internal/handler/analytics.go          │
│   (GST, TDS, Cash rules)                   │                           │
│                                            ▼                           │
│                                 Construct Audit Context                │
│                                            │                           │
│                                            ▼                           │
│                                internal/agent/agent.go                 │
│                                (ADK v2 / Vertex AI Gemini)             │
│                                            │                           │
│                                            ▼                           │
│                                Structured Executive Audit              │
│                                Digest (JSON / Markdown)                │
└────────────────────────────────────────────────────────────────────────┘
```

### 4.1 ADK Agent Runner Implementation (`internal/agent/agent.go`)

```go
func (a *Agent) rebuildRunner() error {
    adkAg, err := llmagent.New(llmagent.Config{
        Name:        "CorporateAuditor",
        Description: "Expert corporate accounting auditor agent",
        Instruction: a.instructions,
        Model:       a.client.model,
        Tools:       a.tools,
    })
    if err != nil {
        return fmt.Errorf("agent: failed to construct LLMAgent: %w", err)
    }

    r, err := runner.NewInMemory("business_data_view_agent", adkAg)
    if err != nil {
        return fmt.Errorf("agent: failed to construct Runner: %w", err)
    }

    a.adkAgent = adkAg
    a.adkRunner = r
    return nil
}
```

### 4.2 Endpoint (`POST /api/v1/ai/digest`)
* **Auth:** Bearer Token
* **Behavior:** Queries compliance anomaly views for the tenant, passes structural anomaly data to `agent.Run()`, and returns an executive Markdown summary highlighting financial compliance risks, GST exposure, and recommended remediation steps.

