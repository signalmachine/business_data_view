# Implementation Plan: Codebase Improvements Phase 2 — Reports, Analytics & AI Agent Integration

This document outlines the detailed technical design, backend refactoring, route restructuring, and frontend page implementation plan for expanding statutory reporting, splitting analytics from reports, creating a dedicated **AI Agent** tab, and standardizing file and directory naming conventions to **snake_case**.

---

## 1. Naming Convention Requirement
To maintain consistency across the codebase:
- All new and refactored backend files, frontend route directories, and components MUST use **snake_case** for directory and file names.
- Examples:
  - Frontend routes: `/reports/day_book`, `/reports/cash_bank_books`, `/reports/sales_register`, `/reports/purchase_register`, `/reports/balance_sheet`, `/reports/trial_balance`, `/analytics/statutory`, `/ai_agent/digest`, `/admin/sync_runs`
  - Backend handlers: `reports_financial.go`, `reports_registers.go`, `reports_ledgers.go`, `analytics_compliance.go`, `analytics_anomalies.go`, `ai_agent.go`

---

## 2. Top-Bar Navigation Architecture (`+layout.svelte`)

The application navigation will be expanded into **5 top-bar tabs**:

```
[ Dashboard ]   [ Reports ]   [ Analytics ]   [ AI Agent ]   [ Admin ]
```

### Navigation Specification:

1. **Dashboard (`/dashboard/...`)**
   - Executive Overview (`/dashboard/overview`)
   - System Readiness (`/dashboard/readiness`)

2. **Reports (`/reports/...`)**
   - *Financial Statements:*
     - Trial Balance (`/reports/trial_balance`)
     - Profit & Loss (`/reports/pnl`)
     - Balance Sheet (`/reports/balance_sheet`)
   - *Statutory Registers:*
     - Day Book (`/reports/day_book`)
     - Cash & Bank Books (`/reports/cash_bank_books`)
     - Sales Register (`/reports/sales_register`)
     - Purchase Register (`/reports/purchase_register`)
   - *Ledgers & Vouchers:*
     - Ledger Explorer (`/reports/ledgers`)
     - Ledger Voucher Card (`/reports/ledger_vouchers`)
     - Voucher List (`/reports/vouchers`)

3. **Analytics (`/analytics/...`)**
   - Anomaly Feed (`/analytics/anomalies`)
   - GST & TDS Compliance Audit (`/analytics/statutory`)
   - Benford & Pattern Audits (`/analytics/patterns`)

4. **AI Agent (`/ai_agent/...`) — *New Dedicated Tab***
   - AI Executive Digest (`/ai_agent/digest`) — Vertex AI / OpenAI summary generator
   - AI Risk & Audit Insights (`/ai_agent/insights`) — Narrative financial risk analysis

5. **Admin (`/admin/...`)**
   - Company Access (`/admin/companies`)
   - Sync Runs (`/admin/sync_runs`)
   - System Logs (`/admin/system_logs`)

---

## 3. Backend Refactoring & Endpoint Expansion

### 3.1 Handler Package Restructuring (`internal/handler/`)
Refactor the monolithic `reports.go` and `analytics.go` into domain-focused files within package `handler`:

- `internal/handler/reports_financial.go`
  - `TrialBalance` (queries `reports.trial_balance`)
  - `PnL` (queries `reports.pnl`)
  - `BalanceSheet` (queries `reports.balance_sheet`)
- `internal/handler/reports_registers.go`
  - `DayBook` (queries `reports.daybook`)
  - `CashBankBooks` (queries `reports.cash_bank_books`)
  - `SalesRegister` (queries `reports.sales_register`)
  - `PurchaseRegister` (queries `reports.purchase_register`)
- `internal/handler/reports_ledgers.go`
  - `GetLedgers` (queries `tally.ledgers` + `reports.trial_balance`)
  - `LedgerVouchers` (queries `reports.ledger_vouchers`)
  - `GetVouchers` (queries `tally.vouchers`)
- `internal/handler/analytics_compliance.go`
  - `Anomalies` (aggregates `analytics.gst_tax_mismatch`, `analytics.tds_no_pan_violations`, `analytics.cash_threshold_violations`, `analytics.related_party_proxies`)
  - `StatutoryAudit` (summarizes CGST, SGST, IGST output/ITC and TDS 26Q sections)
- `internal/handler/analytics_anomalies.go`
  - `PatternAudits` (queries `analytics.benfords_law_check`, `analytics.same_day_reversals`, `analytics.structured_payments`)
- `internal/handler/ai_agent.go`
  - `AIDigest` (invokes OpenAI/Vertex AI agent for anomaly JSON summary)
  - `AIInsights` (generates narrative audit commentary)

### 3.2 HTTP Router Registration (`cmd/server/main.go`)
Register all new API endpoints under `jwtAuth` middleware:
- `GET /api/v1/reports/daybook` -> `handler.DayBook`
- `GET /api/v1/reports/cash-bank-books` -> `handler.CashBankBooks`
- `GET /api/v1/reports/sales-register` -> `handler.SalesRegister`
- `GET /api/v1/reports/purchase-register` -> `handler.PurchaseRegister`
- `GET /api/v1/reports/ledger-vouchers` -> `handler.LedgerVouchers`
- `GET /api/v1/analytics/patterns` -> `handler.PatternAudits`
- `POST /api/v1/ai/digest` -> `handler.AIDigest`
- `POST /api/v1/ai/insights` -> `handler.AIInsights`

---

## 4. Frontend Implementation

### 4.1 TypeScript Types & API Client (`web/server/src/lib/`)
- Update `lib/types.ts` with explicit interfaces for `DayBookEntry`, `CashBankEntry`, `RegisterEntry`, `LedgerVoucherEntry`, and `PatternAuditResponse`.
- Update `lib/api.ts` to expose typed methods:
  - `api.reports.dayBook(companyId)`
  - `api.reports.cashBankBooks(companyId)`
  - `api.reports.salesRegister(companyId)`
  - `api.reports.purchaseRegister(companyId)`
  - `api.reports.ledgerVouchers(companyId, ledgerGuid)`
  - `api.analytics.patterns(companyId)`
  - `api.aiAgent.digest(companyId, anomalyJson)`
  - `api.aiAgent.insights(companyId)`

### 4.2 Route Directory Structure (Snake Case)
Create/rename route directories under `web/server/src/routes/`:
- `routes/reports/trial_balance/+page.svelte`
- `routes/reports/pnl/+page.svelte`
- `routes/reports/balance_sheet/+page.svelte`
- `routes/reports/day_book/+page.svelte`
- `routes/reports/cash_bank_books/+page.svelte`
- `routes/reports/sales_register/+page.svelte`
- `routes/reports/purchase_register/+page.svelte`
- `routes/reports/ledger_vouchers/+page.svelte`
- `routes/reports/ledgers/+page.svelte`
- `routes/reports/vouchers/+page.svelte`
- `routes/analytics/anomalies/+page.svelte`
- `routes/analytics/statutory/+page.svelte`
- `routes/analytics/patterns/+page.svelte`
- `routes/ai_agent/digest/+page.svelte`
- `routes/ai_agent/insights/+page.svelte`
- `routes/admin/companies/+page.svelte`
- `routes/admin/sync_runs/+page.svelte`
- `routes/admin/system_logs/+page.svelte`

### 4.3 Route Completeness Triad Compliance (Rule 21)
Every page MUST implement:
1. **Context-guarded `$effect` block:** `if (!companyId) return;` calling the typed API endpoint.
2. **Loading State:** Skeleton/spinner UI rendered while `loading = true`.
3. **Error State:** Inline diagnostic error panel rendered on request failure.

---

## 5. Verification & Testing Strategy

1. **Backend Tests:**
   - Execute `go test -v ./internal/handler/...` to verify handler endpoints.
   - Run `go test -race ./...` to guarantee race detector compliance (Rule 23).
2. **Frontend Validation:**
   - Build Svelte app via `npm run build` inside `web/server/`.
   - Verify zero lint/type errors.
3. **End-to-End Routing Check:**
   - Verify that session redirects retain proper `base` path (Rule 19).
   - Test top-bar navigation across all 5 tabs (`Dashboard`, `Reports`, `Analytics`, `AI Agent`, `Admin`).
