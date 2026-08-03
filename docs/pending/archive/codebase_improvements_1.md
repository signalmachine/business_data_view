# Codebase Improvements & Review Validation Report (`codebase_improvements_1.md`)

**Date:** 2026-08-03  
**Target Codebase:** `business_data_view` (Tally Prime Core Mirror & Financial Analytics Platform)  
**Author:** Antigravity AI Pair Programmer  
**Status:** Pending Engineering Remediation  

---

## 📋 Executive Summary

This document presents a comprehensive, item-by-item validation and engineering review of [`docs/reviews/code_review_8.md`](file:///D:/TALLY_PROJECTS/business_data_view/docs/reviews/code_review_8.md). Every single finding—totaling **31 distinct items** across core database store routines, HTTP handlers, connector daemons, auth middleware, and SQL reporting views—has been verified against the live codebase.

### Audit Summary Overview

- **🔴 9 Critical Severity Findings:** Hard data corruption, monetary precision violations (`float64` in financial reports), multi-tenant access leaks, non-functional GST compliance checks, un-registered synthetic ledgers, and unauthenticated administrative operations.
- **🟠 9 High Severity Findings:** Incomplete observability audit logs (`tally.sync_runs`), missing master-entity tombstone sweeps, dead/unwired trial balance reconciliation service, and un-persisted voucher metadata.
- **🟡 10 Medium Severity Findings:** Inconsistent `alter_id` monotonicity overrides, GUID collision risks on empty identifiers, flat Trial Balance JSON DTOs, unverified Balance Sheet accounting invariants, and delayed credential revocation caching.
- **⚪ 3 Roadmap & Verified Correct Items:** Full-text vector search roadmap confirmation, verification that `tally.company_access` is actively used in multi-tenant authorization, and confirmation of watermark monotonicity invariants.

---

## 🗂️ Consolidated Findings Matrix

| # | Finding / Title | Severity | Affected Files | Status |
| :- | :--- | :--- | :--- | :--- |
| 1 | Silent Auto-Balancing & Imbalanced Line Dropping | 🔴 Critical | [`internal/store/voucher.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/store/voucher.go#L120-L166) | Confirmed |
| 2 | Unsafe Owner Resolution Fallback (`LIMIT 1`) | 🔴 Critical | [`internal/handler/ingestion.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/handler/ingestion.go#L397-L413) | Confirmed |
| 3 | Non-Tally Multisource Ledgers Missing Master Registration | 🔴 Critical | [`internal/multisource/multisource.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/multisource/multisource.go#L30-L184), [`migrations/0002_reporting_views.up.sql`](file:///D:/TALLY_PROJECTS/business_data_view/migrations/0002_reporting_views.up.sql) | Confirmed |
| 4 | Monetary `float64` Usage in Statutory Financial Reports | 🔴 Critical | [`internal/handler/reports.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/handler/reports.go#L20-L38) | Confirmed |
| 5 | `GetLedgers` Hardcodes `ClosingBalance = OpeningBalance` | 🔴 Critical | [`internal/handler/reports.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/handler/reports.go#L555-L586) | Confirmed |
| 6 | Connector Omits Ledger State Field (GST View Non-Functional) | 🔴 Critical | [`cmd/tally_connector/main.go`](file:///D:/TALLY_PROJECTS/business_data_view/cmd/tally_connector/main.go#L429-L467), [`internal/store/ledger.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/store/ledger.go#L38-L55) | Confirmed |
| 7 | `ALLOW_DEMO_MODE` Grants Unscoped Read Access to All Companies | 🔴 Critical | [`internal/store/tenant.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/store/tenant.go#L38-L45), [`internal/handler/admin.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/handler/admin.go#L47-L58) | Confirmed |
| 8 | Missing Role-Based Access Control on Admin Endpoints | 🔴 Critical | [`internal/handler/admin.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/handler/admin.go#L248-L298), [`internal/auth/jwt_auth.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/auth/jwt_auth.go#L25-L78) | Confirmed |
| 9 | `AIDigest` Returns Static "Clean Audit" Summaries on Errors | 🔴 Critical | [`internal/handler/analytics.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/handler/analytics.go#L234-L271) | Confirmed |
| 10 | Master Entity Ingestions Omit `sync_runs` Audit Telemetry | 🟠 High | [`internal/handler/ingestion.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/handler/ingestion.go#L177-L371) | Confirmed |
| 11 | Tombstone Sweep Scoped Exclusively to Vouchers | 🟠 High | [`cmd/tally_connector/main.go`](file:///D:/TALLY_PROJECTS/business_data_view/cmd/tally_connector/main.go#L205-L297) | Confirmed |
| 12 | Tombstone Sweep Only Verifies Current Fiscal Year | 🟠 High | [`cmd/tally_connector/main.go`](file:///D:/TALLY_PROJECTS/business_data_view/cmd/tally_connector/main.go#L206-L218) | Confirmed |
| 13 | `ReconcileService` Unwired & Silently Matches Missing Data | 🟠 High | [`internal/service/reconcile.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/service/reconcile.go#L37-L123) | Confirmed |
| 14 | `VoucherEntry.Metadata` Dropped During Ingestion | 🟠 High | [`internal/store/voucher.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/store/voucher.go#L69-L85) | Confirmed |
| 15 | Inconsistent Non-Tally `alter_id` Monotonicity Bypass | 🟠 High | [`internal/store/ledger.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/store/ledger.go#L51-L150) | Confirmed |
| 16 | P&L Go-Side Fallback Bucketing Misclassifies Revenues | 🟠 High | [`internal/handler/reports.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/handler/reports.go#L258-L266) | Confirmed |
| 17 | Connector Credential Cache Delays Key Revocation (60s) | 🟠 High | [`internal/auth/connector_auth.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/auth/connector_auth.go#L48-L57) | Confirmed |
| 18 | Pre-Discovery Connector Credentials Exposure Risk | 🟠 High | [`internal/handler/ingestion.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/handler/ingestion.go#L397-L413) | Confirmed |
| 19 | GUID Collision Risk on Empty `TallyGUID` in Groups/Godowns | 🟡 Medium | [`internal/store/ledger.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/store/ledger.go#L121,L141) | Confirmed |
| 20 | Unparsed Opening Balance Fallback in `IngestStockItem` | 🟡 Medium | [`internal/store/ledger.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/store/ledger.go#L80,L96) | Confirmed |
| 21 | Cross-Source "Suspense Account" GUID Fragmentation | 🟡 Medium | [`internal/store/voucher.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/store/voucher.go#L31) | Confirmed |
| 22 | Flat JSON Payload for Tree-Structured Trial Balance DTO | 🟡 Medium | [`internal/handler/reports.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/handler/reports.go#L99-L144) | Confirmed |
| 23 | Balance Sheet Assets=Liabilities Invariant Unverified | 🟡 Medium | [`internal/handler/reports.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/handler/reports.go#L367-L376) | Confirmed |
| 24 | Dashboard Anomaly Indicator Omits 4 of 7 Categories | 🟡 Medium | [`internal/handler/reports.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/handler/reports.go#L450-L456) | Confirmed |
| 25 | Inconsistent Auth Guard Check Pattern Across Handlers | 🟡 Medium | [`internal/handler/reports.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/handler/reports.go#L49,L401) | Confirmed |
| 26 | Undocumented Stripe Cents Pre-Conversion Contract | 🟡 Medium | [`internal/multisource/multisource.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/multisource/multisource.go#L14-L18) | Confirmed |
| 27 | Historical Fiscal-Year Sync State Schema Unused in Daemon | 🟡 Medium | [`migrations/0003_compliance_view_fixes.up.sql`](file:///D:/TALLY_PROJECTS/business_data_view/migrations/0003_compliance_view_fixes.up.sql) | Confirmed |
| 28 | `AdminSyncRuns` Status Conflation (`"No Changes"`) | 🟡 Medium | [`internal/handler/admin.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/handler/admin.go#L86-L93) | Confirmed |
| 29 | Full-Text & Vector Search Roadmap Gap | ⚪ Roadmap | Architectural Survey | Confirmed Gap |
| 30 | `tally.company_access` Active Authorization Table Verification | ⚪ Verification | [`internal/store/tenant.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/store/tenant.go#L48-L53) | Verified Active |
| 31 | Sync Watermarks & `LEFT JOIN` Report View Verification | ⚪ Verification | Database Views DDL | Verified Correct |

---

## 🔴 Detailed Analysis: Critical Issues

### Issue 1: Silent Auto-Balancing of Imbalanced Vouchers
- **Affected File:** [`internal/store/voucher.go:L120-L166`](file:///D:/TALLY_PROJECTS/business_data_view/internal/store/voucher.go#L120-L166)
- **Problem Statement:** After checking `ValidateDoubleEntry` (which is bypassed entirely for cancelled vouchers), `IngestVoucher` parses line amounts. If `apd.NewFromString` encounters an error or sets condition flags, the line amount is silently skipped during debit/credit summation. If the calculated debit and credit totals do not match, `IngestVoucher` appends a synthetic ledger line (`"Party Account"` or `"Suspense Account"`) to force the imbalance to zero, logging only a `log.Printf` warning.
- **Code Evidence:**
  ```go
  for _, l := range v.Lines {
      dAmt, condLine, parseErr := apd.NewFromString(l.Amount)
      if parseErr == nil && !condLine.Any() { // <-- Silent skip on parse error!
          if l.Side == "debit" {
              _, _ = apdCtx.Add(&totalDebits, &totalDebits, dAmt)
          } else {
              _, _ = apdCtx.Add(&totalCredits, &totalCredits, dAmt)
          }
      }
  }
  if !diff.IsZero() && len(v.Lines) > 0 {
      log.Printf("[Voucher Warning] Imbalanced voucher GUID %s auto-balanced with synthetic line...", voucherGUID)
      v.Lines = append(v.Lines, tallywire.LedgerLine{ LedgerName: partyName, Amount: diff.String(), Side: "credit" })
  }
  ```
- **Rule Violations:**
  - **Rule 5 (Paisa-Precision Arithmetic):** *"Checking `apd` condition flags inside an `if err == nil && !cond.Any()` guard and silently skipping the failing line... is an equally prohibited form of error swallowing."*
  - **Rule 10 (Double-Entry Balance Invariants):** Violates fundamental financial accounting ledger balance integrity by inventing fake ledger lines.
- **Recommended Action:**
  1. Return an immediate error if any line's decimal amount fails `apd.NewFromString` or sets condition flags.
  2. Remove auto-balancing line synthesis entirely. Imbalanced vouchers must be rejected during ingestion and recorded in the response `rejected[]` list.

---

### Issue 2: Dangerous Fallback Query in `PostCompanies` Owner Resolution
- **Affected File:** [`internal/handler/ingestion.go:L397-L413`](file:///D:/TALLY_PROJECTS/business_data_view/internal/handler/ingestion.go#L397-L413)
- **Problem Statement:** When `PostCompanies` attempts to resolve the `owner_user_id` for a newly discovered Tally company, if both the tenant context (`CompanyIDKey`) and context user (`UserIDKey`) return `uuid.Nil`, the handler executes an arbitrary fallback query: `SELECT id FROM tally.users ORDER BY created_at ASC LIMIT 1`.
- **Code Evidence:**
  ```go
  if ownerUserID == uuid.Nil {
      _ = pool.QueryRow(ctx, `SELECT id FROM tally.users ORDER BY created_at ASC LIMIT 1`).Scan(&ownerUserID)
  }
  ```
- **Rule Violations:**
  - **Rule 2 (Multi-Tenant Isolation & Owner Scoping):** *"Never use `LIMIT 1` arbitrary fallback queries (e.g. `SELECT id FROM tally.users LIMIT 1`) to resolve tenant owners in HTTP handlers."*
  - **Rule 2 Pre-Binding Credential Window:** *"Silently falling through to `SELECT id FROM tally.users ORDER BY created_at ASC LIMIT 1` and assigning the discovered company to a random user is strictly forbidden."*
- **Recommended Action:**
  Delete the fallback query. If `ownerUserID == uuid.Nil`, fail closed by returning `HTTP 401 Unauthorized` with an error message instructing the connector to complete owner credential binding first.

---

### Issue 3: Multisource Ledgers Omitted from Ledger Master Tables
- **Affected Files:** [`internal/multisource/multisource.go:L30-L184`](file:///D:/TALLY_PROJECTS/business_data_view/internal/multisource/multisource.go#L30-L184), [`internal/store/voucher.go:L168-L214`](file:///D:/TALLY_PROJECTS/business_data_view/internal/store/voucher.go#L168-L214), [`migrations/0002_reporting_views.up.sql:L1-L75`](file:///D:/TALLY_PROJECTS/business_data_view/migrations/0002_reporting_views.up.sql#L1-L75)
- **Problem Statement:** `multisource.go` constructs vouchers referencing synthetic integration ledgers (e.g., `"Stripe Clearing Account"`, `"Sales - Stripe Online Revenue"`, `"Shopify Payments Clearing"`). However, neither `multisource.go` nor `IngestVoucher` calls `store.IngestLedger` to insert corresponding rows into `tally.ledgers`. SQL reporting views (`reports.trial_balance`, `reports.pnl`, `reports.balance_sheet`) are constructed via `FROM tally.ledgers l LEFT JOIN tally.voucher_lines vl ON l.ledger_guid = vl.ledger_guid`.
- **Impact:** Any `voucher_lines` row whose `ledger_guid` lacks a master record in `tally.ledgers` is **completely excluded** from Trial Balance, P&L, and Balance Sheet reports, rendering Stripe, Shopify, and bank feed transactions invisible in statutory financial summaries.
- **Recommended Action:**
  1. Update `multisource.go` builders to explicitly invoke `store.IngestLedger` for all synthetic ledgers before inserting vouchers.
  2. Modify `reports.trial_balance` DDL to perform a `FULL OUTER JOIN` or `UNION` against distinct `ledger_guid` values present in `tally.voucher_lines` to protect against orphan lines.

---

### Issue 4: Binary `float64` Usage in Statutory Financial Report DTOs
- **Affected File:** [`internal/handler/reports.go:L20-L38,L161-L178,L285-L296`](file:///D:/TALLY_PROJECTS/business_data_view/internal/handler/reports.go#L20-L38)
- **Problem Statement:** `trialBalanceNodeDTO`, `pnlSectionItemDTO`, and `bsItemDTO` define monetary balance fields as primitive Go `float64` types. The handlers parse database numeric strings into `apd.Decimal` and then explicitly invoke `.Float64()`.
- **Code Evidence:**
  ```go
  type trialBalanceNodeDTO struct {
      OpeningBalance float64 `json:"opening_balance"`
      DebitTotal     float64 `json:"debit_total"`
      CreditTotal    float64 `json:"credit_total"`
      ClosingBalance float64 `json:"closing_balance"`
  }
  // In handler body:
  if d, cond, err := apd.NewFromString(item.OpeningBalance); err == nil && !cond.Any() {
      openVal, _ = d.Float64()
  }
  ```
- **Rule Violations:**
  - **Rule 5 (No Floating-Point Money Storage):** *"Never use `float32` or `float64` for accounting arithmetic."*
  - **Doc 04 §1 Directive:** Binary floating-point types are strictly forbidden anywhere in the codebase for monetary figures.
- **Recommended Action:** Refactor `trialBalanceNodeDTO`, `pnlSectionItemDTO`, `pnlReportResponseDTO`, `bsItemDTO`, and `balanceSheetResponseDTO` to hold `string` fields, formatted via `apd.Decimal.Text('f')`.

---

### Issue 5: `GetLedgers` Hardcodes `ClosingBalance = OpeningBalance`
- **Affected File:** [`internal/handler/reports.go:L555-L586`](file:///D:/TALLY_PROJECTS/business_data_view/internal/handler/reports.go#L555-L586)
- **Problem Statement:** The `GetLedgers` HTTP handler (`GET /api/v1/reports/ledgers`) queries `opening_balance::text` from `tally.ledgers` without joining movement data or reading from `reports.trial_balance`.
- **Code Evidence:**
  ```go
  SELECT name, COALESCE(parent_group, ''), COALESCE(pan, ''), opening_balance::text
  FROM tally.ledgers WHERE company_id = $1 AND is_deleted = FALSE
  // ...
  item.OpeningBalance = opDec.Text('f')
  item.ClosingBalance = opDec.Text('f') // Assigns opening balance directly to closing balance!
  ```
- **Impact:** Every ledger returned by the endpoint displays a closing balance identical to its opening balance, completely ignoring historical transactions.
- **Recommended Action:** Modify the query in `GetLedgers` to join `reports.trial_balance` (or `tally.voucher_lines`) to calculate and populate the true closing balance.

---

### Issue 6: Connector Omits Ledger State Field (GST View Non-Functional)
- **Affected Files:** [`cmd/tally_connector/main.go:L429-L467`](file:///D:/TALLY_PROJECTS/business_data_view/cmd/tally_connector/main.go#L429-L467), [`internal/store/ledger.go:L38-L55`](file:///D:/TALLY_PROJECTS/business_data_view/internal/store/ledger.go#L38-L55), [`migrations/0002_reporting_views.up.sql:L77-L115`](file:///D:/TALLY_PROJECTS/business_data_view/migrations/0002_reporting_views.up.sql#L77-L115)
- **Problem Statement:** The connector's `tallyLedgerXML` struct omits the Tally TDL state tag (`<LEDSTATENAME>`). As a result, `tallywire.LedgerEntry.State` is never populated, and `IngestLedger` writes `state = ''` for all party ledgers.
- **Impact:** The SQL view `analytics.gst_tax_mismatch` compares party state against company state (`ps.party_state != ps.company_state`). Because party state is always empty, the view evaluates to true for almost all transactions, generating near-universal false-positive compliance warnings.
- **Recommended Action:**
  1. Add `State string xml:"LEDSTATENAME"` to `tallyLedgerXML` in `cmd/tally_connector/main.go`.
  2. Map `State` to `tallywire.LedgerEntry.State` during master sync.

---

### Issue 7: Unscoped Read Access in `ALLOW_DEMO_MODE`
- **Affected Files:** [`internal/store/tenant.go:L38-L45`](file:///D:/TALLY_PROJECTS/business_data_view/internal/store/tenant.go#L38-L45), [`internal/handler/admin.go:L47-L58`](file:///D:/TALLY_PROJECTS/business_data_view/internal/handler/admin.go#L47-L58)
- **Problem Statement:** When `ALLOW_DEMO_MODE=true` is set in the environment, `ValidateUserCompanyAccess` returns `true, nil` for unauthenticated requests (`userID == uuid.Nil`) across **any** `companyID` passed to report handlers.
- **Code Evidence:**
  ```go
  if userID == uuid.Nil {
      if os.Getenv("ALLOW_DEV_ANONYMOUS") == "true" || os.Getenv("ALLOW_DEMO_MODE") == "true" {
          return true, nil // Blanket access granted for any requested companyID!
      }
      return false, nil
  }
  ```
- **Impact:** Turning on demo mode in a shared production database exposes all real tenant data to unauthenticated public visitors.
- **Recommended Action:**
  1. Add a `is_demo_visible BOOLEAN NOT NULL DEFAULT FALSE` column to `tally.companies`.
  2. Update `ValidateUserCompanyAccess` to verify `is_demo_visible = TRUE` when handling unauthenticated demo requests.

---

### Issue 8: Missing Role-Based Access Control on Administrative Endpoints
- **Affected Files:** [`internal/handler/admin.go:L248-L298`](file:///D:/TALLY_PROJECTS/business_data_view/internal/handler/admin.go#L248-L298), [`internal/auth/jwt_auth.go:L25-L78`](file:///D:/TALLY_PROJECTS/business_data_view/internal/auth/jwt_auth.go#L25-L78)
- **Problem Statement:** Administrative handlers (`PostAdminCreateUser`, `PostAdminCredentials`, `AdminHealthExtended`) verify only that a valid JWT exists (`userID != uuid.Nil`). The schema lacks a `role` or `is_admin` column on `tally.users`.
- **Impact:** Any standard customer account can execute administrative commands, including creating new platform users or minting connector keys.
- **Recommended Action:**
  1. Add an `is_admin BOOLEAN NOT NULL DEFAULT FALSE` column to `tally.users`.
  2. Include `is_admin` in JWT claims and enforce `is_admin == true` in administrative handlers.

---

### Issue 9: AI Digest Fabricates Clean Audit Summaries on Failure
- **Affected File:** [`internal/handler/analytics.go:L234-L271`](file:///D:/TALLY_PROJECTS/business_data_view/internal/handler/analytics.go#L234-L271)
- **Problem Statement:** If Vertex AI is unconfigured (`cfg.Project == ""`), or if agent execution fails, `AIDigest()` responds with `HTTP 200 OK` and returns hardcoded markdown claiming: `"Status: All accounting invariants balanced. Recommendation: No high-risk compliance flags detected."`
- **Rule Violations:** Violates general system integrity by masking errors and fabricating clean compliance reports when verification fails.
- **Recommended Action:** Return `HTTP 503 Service Unavailable` or an explicit error payload when AI execution is disabled or encounters an error.

---

## 🟠 Detailed Analysis: High Severity Issues

### Issue 10: Master Ingestions Omit `sync_runs` Telemetry
- **Affected File:** [`internal/handler/ingestion.go:L177-L371`](file:///D:/TALLY_PROJECTS/business_data_view/internal/handler/ingestion.go#L177-L371)
- **Problem Statement:** `PostVouchers` and `PostTombstones` record telemetry rows in `tally.sync_runs`, but `PostLedgers`, `PostStockItems`, `PostGroups`, and `PostGodowns` do not.
- **Rule Violations:**
  - **Rule 8 (Observability & Sync Run Telemetry):** All sync execution paths must log run telemetry and update statuses cleanly to `'committed'` or `'failed'`.

---

### Issue 11: Master Entity Tombstone Sweep Unimplemented in Connector
- **Affected File:** [`cmd/tally_connector/main.go:L205-L297`](file:///D:/TALLY_PROJECTS/business_data_view/cmd/tally_connector/main.go#L205-L297)
- **Problem Statement:** `syncTombstones` hardcodes `"record_type": "voucher"` and queries Tally exclusively for voucher GUIDs. Master entities (`ledger`, `stock_item`, `group`, `godown`) are never swept for deletions.

---

### Issue 12: Tombstone Sweep Scoped Exclusively to Current Fiscal Year
- **Affected File:** [`cmd/tally_connector/main.go:L206-L218`](file:///D:/TALLY_PROJECTS/business_data_view/cmd/tally_connector/main.go#L206-L218)
- **Problem Statement:** `syncTombstones` calculates `fromDate` and `toDate` strictly for the current India FY (`FY2026-FY2027`). Historical vouchers deleted in Tally from prior financial years are never detected.

---

### Issue 13: `ReconcileService` Unwired & Silently Matches Missing Data
- **Affected File:** [`internal/service/reconcile.go:L37-L123`](file:///D:/TALLY_PROJECTS/business_data_view/internal/service/reconcile.go#L37-L123)
- **Problem Statement:** If `FetchTallyMonthlyTotals` returns empty strings or `s.client == nil`, `ReconcileMonth` executes:
  ```go
  if tallyDebitStr == "" { tallyDebitStr = localDebitStr }
  if tallyCreditStr == "" { tallyCreditStr = localCreditStr }
  ```
  This forces a false "matched" result when Tally data is missing. Furthermore, the service computes monthly movements rather than cumulative Trial Balance closing balances and is not wired to any HTTP router or scheduled worker.

---

### Issue 14: `VoucherEntry.Metadata` Dropped During Ingestion
- **Affected Files:** [`internal/store/voucher.go:L69-L85`](file:///D:/TALLY_PROJECTS/business_data_view/internal/store/voucher.go#L69-L85), [`internal/multisource/multisource.go:L45-L49`](file:///D:/TALLY_PROJECTS/business_data_view/internal/multisource/multisource.go#L45-L49)
- **Problem Statement:** `multisource.go` populates `VoucherEntry.Metadata` (`gateway`, `source_event`, `external_id`), but `IngestVoucher` omits `metadata` from its `INSERT INTO tally.vouchers` statement. Provenance metadata is lost upon ingest.

---

### Issue 15: Inconsistent Non-Tally `alter_id` Monotonicity Bypass
- **Affected File:** [`internal/store/ledger.go:L51-L150`](file:///D:/TALLY_PROJECTS/business_data_view/internal/store/ledger.go#L51-L150)
- **Problem Statement:** `IngestLedger` includes `OR (EXCLUDED.data_source != 'tally')` in its `ON CONFLICT DO UPDATE` clause. `IngestStockItem`, `IngestGroup`, and `IngestGodown` lack this bypass, causing non-Tally master updates with `alter_id = 0` to be rejected after initial insertion.

---

### Issue 16: P&L Go-Side Fallback Bucketing Misclassifies Revenues
- **Affected File:** [`internal/handler/reports.go:L258-L266`](file:///D:/TALLY_PROJECTS/business_data_view/internal/handler/reports.go#L258-L266)
- **Problem Statement:** In `PnL()`, non-standard primary group names fall into `default: if amt >= 0 { salesRev... } else { indirectExp... }`. For custom revenue groups calculated via debit-deemed SQL formulas, negative amounts get mislabeled as Indirect Expenses.

---

### Issue 17: Connector Credential Revocation Latency (60s Window)
- **Affected File:** [`internal/auth/connector_auth.go:L48-L57`](file:///D:/TALLY_PROJECTS/business_data_view/internal/auth/connector_auth.go#L48-L57)
- **Problem Statement:** `keyCache` stores validated API keys in memory for 60 seconds without re-verifying `is_active = TRUE` in PostgreSQL. Revoked credentials remain operational until cache expiration.

---

### Issue 18: Pre-Discovery Connector Credentials Exposure Risk
- **Affected File:** [`internal/handler/ingestion.go:L397-L413`](file:///D:/TALLY_PROJECTS/business_data_view/internal/handler/ingestion.go#L397-L413)
- **Problem Statement:** Ingestion of pre-discovery connector credentials lacking a bound `company_id` triggers the arbitrary user lookup fallback (see Issue 2).

---

## 🟡 Detailed Analysis: Medium Severity Issues

### Issue 19: GUID Collision Risk on Empty `TallyGUID` in Groups/Godowns
- **Affected File:** [`internal/store/ledger.go:L121,L141`](file:///D:/TALLY_PROJECTS/business_data_view/internal/store/ledger.go#L121)
- **Problem Statement:** `IngestGroup` and `IngestGodown` execute `ResolveUUID(dataSource, g.TallyGUID)` directly without the `ExternalID -> Name` fallback present in `IngestLedger`. Empty GUID strings resolve to identical deterministic UUIDs, overwriting existing records.

---

### Issue 20: Unparsed Opening Balance Fallback in `IngestStockItem`
- **Affected File:** [`internal/store/ledger.go:L80,L96`](file:///D:/TALLY_PROJECTS/business_data_view/internal/store/ledger.go#L80)
- **Problem Statement:** If `apd.NewFromString` fails on stock item opening balance/value strings, the code logs a warning and falls back to using the raw `parts[0]` string. Violates **Rule 5** (Strict Decimal Parse Error Propagation).

---

### Issue 21: Cross-Source "Suspense Account" GUID Fragmentation
- **Affected Files:** [`internal/store/voucher.go:L31`](file:///D:/TALLY_PROJECTS/business_data_view/internal/store/voucher.go#L31), [`internal/multisource/multisource.go:L184`](file:///D:/TALLY_PROJECTS/business_data_view/internal/multisource/multisource.go#L184)
- **Problem Statement:** `ResolveUUID` hashes `dataSource + ":" + rawID`. As a result, `"Suspense Account"` ledgers receive distinct UUIDs under `tally`, `bank_feed`, and `stripe` namespaces, fragmenting suspense balances in consolidated reports.

---

### Issue 22: Flat JSON Payload for Tree-Structured Trial Balance DTO
- **Affected File:** [`internal/handler/reports.go:L99-L144`](file:///D:/TALLY_PROJECTS/business_data_view/internal/handler/reports.go#L99-L144)
- **Problem Statement:** `trialBalanceNodeDTO` defines `Children []trialBalanceNodeDTO` and `IsLedger bool`. However, `TrialBalance()` returns a flat array of nodes with `IsLedger = true` always, never building group hierarchy trees.

---

### Issue 23: Balance Sheet Assets=Liabilities Invariant Unverified
- **Affected File:** [`internal/handler/reports.go:L367-L376`](file:///D:/TALLY_PROJECTS/business_data_view/internal/handler/reports.go#L367-L376)
- **Problem Statement:** `BalanceSheet()` separates amounts into only two buckets (`assets` and `liabilities`), merging equity into liabilities. It applies `math.Abs()` to all items and does not verify whether `Assets == Liabilities + Equity`.

---

### Issue 24: Dashboard Anomaly Indicator Omits 4 of 7 Categories
- **Affected File:** [`internal/handler/reports.go:L450-L456`](file:///D:/TALLY_PROJECTS/business_data_view/internal/handler/reports.go#L450-L456)
- **Problem Statement:** The dashboard overview query sums counts from 3 anomaly views (`gst_tax_mismatch`, `cash_threshold_violations`, `tds_no_pan_violations`), omitting `structured_payments`, `related_party_proxies`, `same_day_reversals`, and `benfords_law_check`.

---

### Issue 25: Inconsistent Context Auth Guard Check Pattern
- **Affected File:** [`internal/handler/reports.go:L49,L401`](file:///D:/TALLY_PROJECTS/business_data_view/internal/handler/reports.go#L49)
- **Problem Statement:** `TrialBalance`, `PnL`, and `BalanceSheet` cast context user IDs using `userID, _ := r.Context().Value(auth.UserIDKey).(uuid.UUID)` (ignoring `ok`), whereas `DashboardOverview`, `GetLedgers`, and `GetVouchers` explicitly check `!ok || userID == uuid.Nil`.

---

### Issue 26: Undocumented Stripe Cents Pre-Conversion Contract
- **Affected File:** [`internal/multisource/multisource.go:L14-L18`](file:///D:/TALLY_PROJECTS/business_data_view/internal/multisource/multisource.go#L14-L18)
- **Problem Statement:** `BuildStripeChargeVoucher` accepts `grossAmtStr string` directly, assuming the webhook caller converted integer cents (e.g. `1050`) to string decimals (`"10.50"`). Webhook receivers must be audited to verify strict conversion compliance.

---

### Issue 27: Historical Fiscal-Year Sync State Schema Unused in Daemon
- **Affected File:** [`migrations/0003_compliance_view_fixes.up.sql`](file:///D:/TALLY_PROJECTS/business_data_view/migrations/0003_compliance_view_fixes.up.sql)
- **Problem Statement:** DDL migration 0003 creates `fiscal_year_sync_state` tables. However, connector sync loops do not iterate or update historical fiscal year sync states.

---

### Issue 28: `AdminSyncRuns` Status Conflation (`"No Changes"`)
- **Affected File:** [`internal/handler/admin.go:L86-L93`](file:///D:/TALLY_PROJECTS/business_data_view/internal/handler/admin.go#L86-L93)
- **Problem Statement:** `AdminSyncRuns` maps `switch strings.ToLower(rawStatus)` with cases for `"committed"`/`"completed"` and `"failed"`, sending all other statuses (including `"running"`, `"reconciling"`, and `"guard_tripped"`) to a default label of `"No Changes"`.

---

## ⚪ Roadmap Items & Architectural Verifications

### Issue 29: Full-Text & Vector Search (`pgvector`)
- **Status:** Verified Roadmap Item. The codebase currently contains no `pgvector` extension declarations, vector indexes, or embedding pipeline routines.

### Issue 30: `tally.company_access` Active Authorization Verification
- **Status:** **VERIFIED ACTIVE.** Contrary to initial dead-schema concerns, [`internal/store/tenant.go:L48-L53`](file:///D:/TALLY_PROJECTS/business_data_view/internal/store/tenant.go#L48-L53) explicitly performs `UNION SELECT 1 FROM tally.company_access` inside `ValidateUserCompanyAccess`.

### Issue 31: Sync Watermarks & `LEFT JOIN` Report View Verification
- **Status:** **VERIFIED CORRECT.** Incremental sync watermarks in `cursor.go` and the `LEFT JOIN` filtering pattern in `reports.trial_balance` adhere strictly to PostgreSQL standards.

---

## 🛠️ Step-by-Step Engineering Action Plan

### Phase 1: Critical Security & Financial Correctness (Immediate)
1. **Migration 0007:**
   Create `migrations/0007_security_and_scoping.up.sql` to add:
   - `ALTER TABLE tally.companies ADD COLUMN is_demo_visible BOOLEAN NOT NULL DEFAULT FALSE;`
   - `ALTER TABLE tally.users ADD COLUMN is_admin BOOLEAN NOT NULL DEFAULT FALSE;`
2. **Fix `IngestVoucher` (Issue 1 & 14):**
   - Fail hard on `apd.NewFromString` line parse errors.
   - Remove synthetic auto-balancing lines; add imbalanced vouchers to `rejected[]`.
   - Update `INSERT INTO tally.vouchers` to persist `v.Metadata` as JSONB.
3. **Fix Owner Resolution Fallback (Issue 2 & 18):**
   - Remove `SELECT id FROM tally.users LIMIT 1` in `PostCompanies`. Return `HTTP 401 Unauthorized` if owner cannot be resolved.
4. **Fix Financial Report Data Types (Issue 4 & 5):**
   - Refactor DTOs in `reports.go` to use `string` fields formatted via `apd.Decimal.Text('f')`.
   - Update `GetLedgers` to join `reports.trial_balance` for real closing balances.
5. **Fix Multisource Master Ingestion (Issue 3):**
   - Automatically ingest synthetic ledgers during multisource voucher creation or perform defensive `FULL OUTER JOIN` in `reports.trial_balance`.
6. **Fix Connector State Parsing (Issue 6):**
   - Add `<LEDSTATENAME>` to connector XML parsing to populate `tallywire.LedgerEntry.State`.

### Phase 2: High Severity Observability & Sync Integrity
1. **Add `sync_runs` Telemetry to Master Ingestion Handlers (Issue 10):**
   - Update `PostLedgers`, `PostStockItems`, `PostGroups`, and `PostGodowns` to insert and update `tally.sync_runs` rows.
2. **Extend Tombstone Sweep (Issue 11 & 12):**
   - Update connector `syncTombstones` to sweep master entities (`ledger`, `stock_item`, `group`, `godown`) and iterate past fiscal years.
3. **Fix `ReconcileService` (Issue 13):**
   - Return explicit error state when Tally monthly totals are missing rather than copying local totals. Wire service into an administrative HTTP handler.

### Phase 3: Medium Severity Consistency & Polish
1. **Standardize `alter_id` Monotonicity Override (Issue 15):**
   - Add `OR (EXCLUDED.data_source != 'tally')` to `IngestStockItem`, `IngestGroup`, and `IngestGodown`.
2. **Defensive GUID Generation (Issue 19):**
   - Add `ExternalID -> Name` fallback to `IngestGroup` and `IngestGodown` before calling `ResolveUUID`.
3. **Fix `AdminSyncRuns` Status Mapping (Issue 28):**
   - Explicitly map `"running"`, `"reconciling"`, and `"guard_tripped"` to distinct status labels in response DTOs.
