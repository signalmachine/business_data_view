# Workflow 10: Monthly Balance Reconciliation Service

## 1. Metadata & Classification

| Property | Value |
| :--- | :--- |
| **Workflow ID** | `10_monthly_balance_reconciliation_service` |
| **Title** | Monthly Balance Reconciliation Service |
| **Tier** | **Tier 2** (Financial Data Integrity, Multi-System Comparison, `apd/v3` Quantize Operations) |
| **Primary Category** | Accounting & Integrity Verification |
| **Last Reviewed Date** | 2026-08-05 |
| **Covered Code Base Tags** | `// workflow: balance-reconciliation` |

---

## 2. Intent & Contract

### 2.1 Purpose & Intent
This workflow verifies monthly cumulative debit and credit ledger totals in Cloud Core against active monthly voucher totals in Tally Prime XML HTTP. It uses CockroachDB [`apd/v3`](file:///D:/TALLY_PROJECTS/business_data_view/internal/service/reconcile.go#L14) to quantize local and remote debit/credit totals to 2 decimal places (`Quantize(&q, d, -2)`), flags any balance drift (`HasMismatch = true`), and alerts administrators to synchronization gaps or altered vouchers across fiscal periods.

### 2.2 Triggers
- Admin API call `POST /api/v1/admin/reconcile?company_id=<uuid>&year_month=2026-04`.
- Scheduled background balance reconciliation task.

### 2.3 Expected End State
1. Service computes sum of active, non-deleted, non-cancelled voucher line debits and credits for target month in PostgreSQL.
2. Service queries Tally Prime XML for monthly totals (`MonthlyVoucherTotals` TDL collection).
3. `apd/v3` quantizes both values to 2 decimal places and performs exact comparison `qLocal.Cmp(&qTally)`.
4. Returns structured `ReconcileResult` JSON (`has_mismatch`, `local_debit`, `tally_debit`, `local_credit`, `tally_credit`).

---

## 3. Ordered Execution Trace

```mermaid
sequenceDiagram
    autonumber
    participant Admin as Admin API Caller
    participant Handler as internal/handler/admin.go
    participant Service as internal/service/reconcile.go
    participant APD as cockroachdb/apd/v3
    participant TallyClient as internal/service (HTTPTallyClient)
    participant DB as PostgreSQL (tally.voucher_lines)

    Admin->>Handler: POST /api/v1/admin/reconcile?company_id=<uuid>&year_month=2026-04
    Handler->>Handler: Validate admin role (is_admin = TRUE)
    Handler->>Service: ReconcileMonth(ctx, companyID, "2026-04")
    Service->>DB: SELECT SUM(debit), SUM(credit) FROM tally.voucher_lines WHERE vch_date in range
    DB-->>Service: Return localDebitStr & localCreditStr
    Service->>APD: apd.NewFromString(localDebitStr) -> Validate condLD.Any()
    Service->>TallyClient: FetchTallyMonthlyTotals(ctx, start, end)
    TallyClient->>TallyPrime: HTTP POST XML (Collection MonthlyVoucherTotals)
    TallyPrime-->>TallyClient: Return XML Vouchers Amount & IsDeemedPositive
    TallyClient->>APD: Sum debits & credits using apd.BaseContext.WithPrecision(34)
    TallyClient-->>Service: Return tallywire.MonthlyTotals
    Service->>APD: apd.BaseContext.WithPrecision(28).Quantize(&qLocal, dLocal, -2)
    Service->>APD: Compare qLocalDebit.Cmp(&qTallyDebit) & qLocalCredit.Cmp(&qTallyCredit)
    Service-->>Handler: Return ReconcileResult { has_mismatch, ... }
    Handler-->>Admin: 200 OK Response JSON
```

### 3.1 Step-by-Step Activity Across Files

1. **[`internal/handler/admin.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/handler/admin.go#L280-L330)**
   - `PostReconcile` verifies request context claim `auth.IsAdminKey` (`is_admin = TRUE`). Fails with HTTP 403 if unauthorized.
   - Extracts `company_id` and `year_month` parameters.

2. **[`internal/service/reconcile.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/service/reconcile.go#L134-L215)**
   - `ReconcileMonth(ctx, companyID, yearMonth)`:
     - Parses month string `2006-01` to determine `start` and `end` dates.
     - Queries local PostgreSQL totals:
       `SELECT CAST(COALESCE(SUM(CASE WHEN vl.side = 'debit' THEN vl.amount ELSE 0 END), 0) AS VARCHAR), CAST(...) FROM tally.voucher_lines vl JOIN tally.vouchers v ON vl.company_id = v.company_id AND vl.voucher_guid = v.voucher_guid WHERE v.company_id = $1 AND v.vch_date >= $2 AND v.vch_date <= $3 AND NOT v.is_deleted AND NOT v.is_cancelled`.
     - Scans strings into `apd.Decimal` and validates condition flags (`!condLD.Any()`) (Rule 5).
     - Invokes `client.FetchTallyMonthlyTotals(ctx, start, end)`.

3. **[`internal/service/reconcile.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/service/reconcile.go#L23-L109)**
   - `FetchTallyMonthlyTotals`:
     - Posts TDL XML request envelope for `MonthlyVoucherTotals` to Tally Prime.
     - Streams XML response into `env` struct.
     - Accumulates debits and credits using `apd.BaseContext.WithPrecision(34).Add()`.

4. **[`internal/service/reconcile.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/service/reconcile.go#L195-L214)**
   - Quantizes local and remote amounts: `apdCondCtx.Quantize(&qLocalDebit, dLocalDebit, -2)`.
   - Compares: `if qLocalDebit.Cmp(&qTallyDebit) != 0 || qLocalCredit.Cmp(&qTallyCredit) != 0 { res.HasMismatch = true }`.

---

## 4. Data Touched & Relational Schema

### 4.1 PostgreSQL Tables
- **`tally.voucher_lines`**: Joined with `tally.vouchers` filtered by tenant `company_id`, date range, `is_deleted = false`, `is_cancelled = false`.

---

## 5. Transactions, Concurrency & Security

1. **Exact Paisa Precision Comparison (Rule 5)**:
   - Floating point equality (`==`) is strictly forbidden for financial balances. `apd.Decimal.Cmp()` after `Quantize(..., -2)` ensures exact paisa-level precision without rounding artifacts.
2. **Admin Privilege Guard**:
   - Only platform administrators (`is_admin = TRUE`) can invoke the reconciliation service.

---

## 6. Known Weak Points & Edge Cases

1. **Tally Prime Offline During Reconciliation**:
   - If Tally Prime HTTP `:9000` is offline or unreachable, `FetchTallyMonthlyTotals` returns an explicit error (`"tally client unavailable for reconciliation: ..."`). The service does NOT invent fictitious fallback totals or report false balance matches.

---

## 7. Tests & Verification

- **Reconcile Unit Tests**: [`internal/service/reconcile_test.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/service/reconcile_test.go) (`TestReconcileMonth_MatchingTotals`, `TestReconcileMonth_MismatchDetected`).
- **Reconcile Integration Tests**: [`internal/service/reconcile_integration_test.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/service/reconcile_integration_test.go) (`TestReconcileMonth_LiveDB`).

---

## 8. Related Workflows

- **[`03_double_entry_voucher_ingestion.md`](file:///D:/TALLY_PROJECTS/business_data_view/docs/workflows/03_double_entry_voucher_ingestion.md)**: Ingests vouchers whose monthly cumulative totals are reconciled here.
- **[`08_financial_statement_reporting.md`](file:///D:/TALLY_PROJECTS/business_data_view/docs/workflows/08_financial_statement_reporting.md)**: Relies on monthly balance integrity verified by this service.
