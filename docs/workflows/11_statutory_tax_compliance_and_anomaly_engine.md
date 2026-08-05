# Workflow 11: Statutory Tax Compliance, Anomaly & Pattern Audit Engine

## 1. Metadata & Classification

| Property | Value |
| :--- | :--- |
| **Workflow ID** | `11_statutory_tax_compliance_and_anomaly_engine` |
| **Title** | Statutory Tax Compliance, Anomaly & Pattern Audit Engine |
| **Tier** | **Tier 1** (Audit Reporting, Tax Compliance Verification, Statistical Pattern Analytics) |
| **Primary Category** | Compliance & Audits |
| **Last Reviewed Date** | 2026-08-05 |
| **Covered Code Base Tags** | `// workflow: statutory-analytics` |

---

## 2. Intent & Contract

### 2.1 Purpose & Intent
This workflow scans tenant accounting data for statutory tax compliance violations (GST rate mismatches, Section 40A(3) cash payment threshold violations $> ₹10,000$, TDS no-PAN higher rate deductions), statistical anomalies (Benford's Law first-digit distribution check), and suspicious operational patterns (same-day voucher reversals, structured sub-threshold payments, related-party proxies).

### 2.2 Triggers
- User visits the Statutory Audits or Anomaly Detection pages ([`web/server/src/routes/analytics/anomalies/+page.svelte`](file:///D:/TALLY_PROJECTS/business_data_view/web/server/src/routes/analytics/anomalies/+page.svelte)).
- API GET requests to `/api/v1/analytics/anomalies`, `/api/v1/analytics/statutory`, or `/api/v1/analytics/patterns`.

### 2.3 Expected End State
1. Dynamic SQL queries execute against `analytics.*` database views under tenant RLS transaction (`store.WithTenantTx`).
2. JSON payload returns structured anomaly lists and tax risk flags.
3. UI renders audit panels with risk badges and detailed transaction drill-downs.

---

## 3. Ordered Execution Trace

```mermaid
sequenceDiagram
    autonumber
    participant UI as web/server/src/routes/analytics/anomalies/+page.svelte
    participant API as web/server/src/lib/api.ts
    participant Server as cmd/server/main.go
    participant JWT as internal/auth/jwt_auth.go
    participant Handler as internal/handler/analytics_compliance.go
    participant Store as internal/store/tenant.go
    participant DB as PostgreSQL (analytics.* views)

    UI->>UI: $effect context guard (if (!companyId) return)
    UI->>API: getAnomalies(companyId)
    API->>Server: GET /api/v1/analytics/anomalies?company_id=<uuid>
    Server->>JWT: JWTAuthMiddleware
    JWT->>Handler: Anomalies(pool)
    Handler->>Store: ValidateUserCompanyAccess(r.Context(), pool, userID, companyID)
    Handler->>Store: WithTenantTx(r.Context(), pool, companyID, txFunc)
    Store->>DB: BEGIN + SET LOCAL app.company_id = '<uuid>'
    
    par Parallel Analytics View Queries
        Handler->>DB: SELECT * FROM analytics.gst_tax_mismatch WHERE company_id = $1
        Handler->>DB: SELECT * FROM analytics.cash_threshold_violations WHERE company_id = $1
        Handler->>DB: SELECT * FROM analytics.tds_no_pan_violations WHERE company_id = $1
        Handler->>DB: SELECT * FROM analytics.structured_payments WHERE company_id = $1
        Handler->>DB: SELECT * FROM analytics.same_day_reversals WHERE company_id = $1
        Handler->>DB: SELECT * FROM analytics.benfords_law_check WHERE company_id = $1
    end

    DB-->>Handler: Return SQL Result Sets
    Handler-->>API: 200 OK JSON { gst_mismatches, cash_violations, tds_violations, benford_anomalies }
    API-->>UI: Update reactive audit dashboard state
```

### 3.1 Step-by-Step Activity Across Files

1. **[`web/server/src/routes/analytics/anomalies/+page.svelte`](file:///D:/TALLY_PROJECTS/business_data_view/web/server/src/routes/analytics/anomalies/+page.svelte)**
   - Initializes context-guarded `$effect` calling `api.analytics.anomalies(companyId)`.

2. **[`cmd/server/main.go`](file:///D:/TALLY_PROJECTS/business_data_view/cmd/server/main.go)**
   - Routes request to `handler.Anomalies(pool)`, `handler.StatutoryAudit(pool)`, or `handler.PatternAudits(pool)`.

3. **[`internal/handler/analytics_compliance.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/handler/analytics_compliance.go#L40-L344)**
   - Validates user company access via [`store.ValidateUserCompanyAccess`](file:///D:/TALLY_PROJECTS/business_data_view/internal/store/tenant.go#L37-L63).
   - Runs SQL queries inside [`store.WithTenantTx`](file:///D:/TALLY_PROJECTS/business_data_view/internal/store/tenant.go#L14-L33) setting `app.company_id`:
     - **GST Mismatches**: `SELECT party_ledger, mismatch_reason FROM analytics.gst_tax_mismatch WHERE company_id = $1`.
     - **Section 40A(3) Cash Violations**: `SELECT party_name, total_cash_paid_today::text FROM analytics.cash_threshold_violations WHERE company_id = $1`.
     - **TDS No-PAN Violations**: `SELECT vendor_name, effective_tds_rate::text FROM analytics.tds_no_pan_violations WHERE company_id = $1`.
     - **Benford's Law Check**: `SELECT ledger_name, first_digit, occurrence_percentage::text FROM analytics.benfords_law_check WHERE company_id = $1 AND (first_digit = 1 AND occurrence_percentage < 15.0 OR first_digit = 9 AND occurrence_percentage > 20.0)`.

4. **[`internal/handler/analytics_anomalies.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/handler/analytics_anomalies.go#L48-L142)**
   - `PatternAudits(pool)` queries `analytics.same_day_reversals`, `analytics.structured_payments`, and `analytics.related_party_proxies`.

---

## 4. Data Touched & Relational Schema

### 4.1 PostgreSQL Analytics Views
- **`analytics.gst_tax_mismatch`**: Compares ledger GST rates against invoice tax line calculations.
- **`analytics.cash_threshold_violations`**: Aggregates daily cash payments per party $> ₹10,000$.
- **`analytics.tds_no_pan_violations`**: Identifies vendors lacking PAN deducted at rates $< 20\%$.
- **`analytics.benfords_law_check`**: Computes leading digit frequency distribution per ledger against Benford's theoretical curve ($P(d) = \log_{10}(1 + 1/d)$).
- **`analytics.same_day_reversals`**: Detects matching debit and credit vouchers on the same date.
- **`analytics.structured_payments`**: Identifies split transactions near threshold limits.

---

## 5. Transactions, Concurrency & Security

1. **Payload Pre-Validation (Rule 4)**:
   - Handler functions accepting raw JSON audit parameters MUST validate payload structure via `json.Valid()` before triggering analytical query pipelines.
2. **RLS Context Safety (Rule 1)**:
   - All `analytics.*` views enforce Row-Level Security. Handlers MUST execute inside `store.WithTenantTx` to prevent returning empty analytics sets.

---

## 6. Known Weak Points & Edge Cases

1. **Legitimate Cash Disbursements**:
   - Section 40A(3) violations flag all party cash payments $> ₹10,000$ in a day. Rule 36 exceptions (e.g. payments to banks/cultivators) require manual audit tagging in the UI.

---

## 7. Tests & Verification

- **Analytics Integration Tests**: [`internal/store/anomalies_integration_test.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/store/anomalies_integration_test.go) (`TestAnalytics_CashThresholdViolations`).

---

## 8. Related Workflows

- **[`03_double_entry_voucher_ingestion.md`](file:///D:/TALLY_PROJECTS/business_data_view/docs/workflows/03_double_entry_voucher_ingestion.md)**: Supplies transactional vouchers analyzed by compliance views.
- **[`12_ai_agent_executive_audit_digest.md`](file:///D:/TALLY_PROJECTS/business_data_view/docs/workflows/12_ai_agent_executive_audit_digest.md)**: Consumes anomaly feeds generated by this engine to produce AI executive audit digests.
