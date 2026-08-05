# Signed Amount Convention, Schema Consolidation & Balance Sheet Fixes — Implementation Plan

> [!IMPORTANT]
> **DRAFT / NOT FINAL**: This implementation plan is a preliminary proposal for future refactoring. Immediate fixes and improvements will first be applied to the existing migration files and current codebase. This document will be revised and finalized after the current codebase stabilization phase is complete before the actual refactoring begins.

## Executive Summary

This plan details the end-to-end refactoring of the application to adopt a **Signed Amount Convention** (+ve for Debit, -ve for Credit) across database tables, triggers, SQL reporting views, backend Go handlers, and frontend UI components. 

Additionally, this plan consolidates 13 historical database migrations into 2 clean migration files while safely archiving all previous migrations into `migrations/archive/`. It resolves all identified accounting and precision issues in the **Balance Sheet Report**, including strict Rule 5 (`apd/v3`) error propagation, Working Capital calculation accuracy, period date filtering, and frontend imbalance status visibility.

---

## Architectural Objectives

1. **Migration Archival & Consolidation**:
   - Move all 13 existing migration files (`0001` through `0013` `.up.sql` and `.down.sql`) into a dedicated `migrations/archive/` folder.
   - Create a clean 2-file migration setup in `migrations/`:
     - `0001_init.up.sql` / `0001_init.down.sql` (Native signed table schemas, RLS, triggers)
     - `0002_reporting_views.up.sql` / `0002_reporting_views.down.sql` (Clean, branchless signed SQL views)
2. **Native Signed Amount Convention**:
   - Store line item amounts as a single signed `NUMERIC(28,10)` column on `tally.voucher_lines` (+ for Debit, - for Credit).
   - Simplify double-entry database triggers to enforce `SUM(amount) = 0`.
   - Streamline `reports.trial_balance`, `reports.pnl`, and `reports.balance_sheet` views without conditional `CASE WHEN side = 'debit'...` branching.
3. **Strict Rule 5 Compliance (`apd/v3`)**:
   - Eliminate all conditional error-swallowing guards (`if err == nil && !cond.Any()`) across [`internal/handler/reports_financial.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/handler/reports_financial.go) and ensure decimal parse errors and condition flags are explicitly checked and returned.
4. **Balance Sheet Accounting & Period Filter Fixes**:
   - Correct Working Capital formula to $\text{Current Assets} - \text{Current Liabilities}$.
   - Add date/period parameter support (`from`, `to`, `period`) to the Balance Sheet backend handler and SQL view filters.
   - Surface imbalance warnings and status badges on the frontend [`balance_sheet/+page.svelte`](file:///D:/TALLY_PROJECTS/business_data_view/web/server/src/routes/reports/balance_sheet/+page.svelte) UI when `!is_balanced`.

---

## Detailed Action Plan

### Phase 1: Migration Archival & Fresh Schema Consolidation

#### Step 1.1: Move Existing Migrations to Archive
- Move all files matching `migrations/00*.sql` into `migrations/archive/`.
- Ensure directory structure:
  ```
  migrations/
  ├── archive/
  │   ├── 0001_init.up.sql
  │   ├── 0001_init.down.sql
  │   ├── ...
  │   └── 0013_stock_trading_account_and_closing_stock_asset.up.sql
  ├── 0001_init.up.sql
  ├── 0001_init.down.sql
  ├── 0002_reporting_views.up.sql
  └── 0002_reporting_views.down.sql
  ```

#### Step 1.2: Construct Fresh `0001_init.up.sql`
- Define `tally.users`, `tally.companies`, `tally.ledgers`, `tally.vouchers`, `tally.voucher_lines`, `tally.stock_items`, `tally.connector_credentials`, `tally.sync_runs`, `tally.sync_cursors`.
- Define `tally.voucher_lines`:
  ```sql
  CREATE TABLE tally.voucher_lines (
      line_id      UUID PRIMARY KEY DEFAULT gen_random_uuid(),
      company_id   UUID NOT NULL REFERENCES tally.companies(company_id) ON DELETE CASCADE,
      voucher_guid UUID NOT NULL REFERENCES tally.vouchers(voucher_guid) ON DELETE CASCADE,
      ledger_guid  UUID NOT NULL REFERENCES tally.ledgers(ledger_guid),
      amount       NUMERIC(28,10) NOT NULL, -- Signed: +ve = Debit, -ve = Credit
      created_at   TIMESTAMPTZ NOT NULL DEFAULT NOW()
  );
  ```
- Define `trg_voucher_balance_check` trigger enforcing $\sum \text{amount} = 0$ per statement.
- Enable RLS policies on all tenant tables using `app.company_id`.

#### Step 1.3: Construct Fresh `0002_reporting_views.up.sql`
- **`reports.group_hierarchy`**: Recursive CTE for primary group resolution.
- **`reports.trial_balance`**:
  ```sql
  SELECT
      l.company_id, l.ledger_guid, l.name AS ledger_name, l.parent_group,
      l.opening_balance,
      COALESCE(SUM(CASE WHEN vl.amount > 0 THEN vl.amount ELSE 0 END), 0) AS total_debit,
      COALESCE(SUM(CASE WHEN vl.amount < 0 THEN ABS(vl.amount) ELSE 0 END), 0) AS total_credit,
      l.opening_balance + COALESCE(SUM(vl.amount), 0) AS closing_balance
  FROM tally.ledgers l ...
  ```
- **`reports.pnl`**:
  Group-aware net amount aggregation:
  ```sql
  CASE 
      WHEN primary_group IN ('Sales Accounts', 'Direct Incomes', 'Indirect Incomes')
      THEN -l.opening_balance - COALESCE(SUM(vl.amount), 0)
      ELSE l.opening_balance + COALESCE(SUM(vl.amount), 0)
  END AS net_amount
  ```
  Plus Opening Stock and Closing Stock virtual rows from `tally.stock_items`.
- **`reports.balance_sheet`**:
  Signed closing balance aggregation for non-revenue ledgers + Closing Stock virtual row.

---

### Phase 2: Backend Ingestion & Store Updates (`internal/store/`)

#### Step 2.1: Ingestion Sign Mapping
- In [`internal/store/`](file:///D:/TALLY_PROJECTS/business_data_view/internal/store/) (or `tallyxml`/ingestion pipeline), map raw Tally voucher line entries to signed amounts:
  ```go
  if line.Side == "credit" {
      line.Amount.Neg(&line.Amount)
  }
  ```
- Ensure `maxAlterID` watermarking, tombstone reconciliation, and sync cursor advancing remain unaffected.

#### Step 2.2: RLS Tenant Tx Compliance
- Ensure all store read queries against RLS views (`reports.balance_sheet`, `reports.pnl`, `reports.trial_balance`) use `store.WithTenantTx` per Rule 1.

---

### Phase 3: Backend Handler Refactoring (`internal/handler/`)

#### Step 3.1: Enforce Strict Rule 5 (`apd/v3` Error Propagation)
- Update [`internal/handler/reports_financial.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/handler/reports_financial.go) to replace all `if err == nil && !cond.Any()` guards with strict error checks:
  ```go
  d, cond, err := apd.NewFromString(totalRevenueStr)
  if err != nil || cond.Any() {
      log.Printf("[Balance Sheet Error] Revenue string parse failure %q: err=%v, cond=%v", totalRevenueStr, err, cond)
      http.Error(w, "Internal server error", http.StatusInternalServerError)
      return
  }
  revDec = *d
  ```

#### Step 3.2: Balance Sheet Working Capital & As-of Date Filtering
- **Working Capital Calculation**:
  Track `currentAssetsDec` (Current Assets, Bank, Cash, Stock, Debtors) and `currentLiabilitiesDec` (Current Liabilities, Creditors, Provisions, Duties & Taxes) during the item classification loop:
  $$\text{Working Capital} = \text{Current Assets} - \text{Current Liabilities}$$
- **As-of Date Query Parameters**:
  Parse `from` and `to` query parameters in `BalanceSheet` handler (`r.URL.Query().Get("to")`). Filter `v.voucher_date <= $2` so statement reflects as-of date balances.

---

### Phase 4: Frontend UI Updates (`web/server/src/`)

#### Step 4.1: API Client Date Filtering
- Update [`web/server/src/lib/api.ts`](file:///D:/TALLY_PROJECTS/business_data_view/web/server/src/lib/api.ts#L105-L106):
  ```typescript
  balanceSheet: (companyId?: string, period?: string) =>
      request<BalanceSheetReport>(`/v1/reports/balance-sheet?company_id=${companyId || ''}${period ? `&period=${encodeURIComponent(period)}` : ''}`),
  ```

#### Step 4.2: Balance Sheet Imbalance UI Banner
- Update [`web/server/src/routes/reports/balance_sheet/+page.svelte`](file:///D:/TALLY_PROJECTS/business_data_view/web/server/src/routes/reports/balance_sheet/+page.svelte):
  - Pass selected period to `api.reports.balanceSheet`.
  - Render an imbalance diagnostic alert banner when `bsData && !bsData.is_balanced`:
    ```svelte
    {#if bsData && !bsData.is_balanced}
        <div class="alert-banner warning">
            <Badge variant="warning">Difference in Opening Balances</Badge>
            <span>The Balance Sheet is out of balance by <strong>₹{formatNum(bsData.imbalance_amount)}</strong>. Please verify opening ledger balances in Tally.</span>
        </div>
    {/if}
    ```

---

### Phase 5: Verification & Testing Workflow

1. **Database Reset**:
   Drop and re-create local PostgreSQL database: `dropdb business_data_view && createdb business_data_view`.
2. **Apply Migrations**:
   Run embedded migration files via Go binary or `golang-migrate`.
3. **Go Test Suite Execution**:
   Run `go test -race ./...` to verify all unit, integration, and race detector checks pass cleanly.
4. **Balance Sheet E2E Verification**:
   Verify `GET /api/v1/reports/balance-sheet` with sample test dataset:
   - Check `is_balanced` boolean and `imbalance_amount`.
   - Verify `working_capital` equals `Current Assets - Current Liabilities`.
   - Verify zero swallowed `apd` errors or warnings.

---

## File Modification Index

| File Path | Action | Description |
|---|---|---|
| [`migrations/archive/0001..0013_*.sql`](file:///D:/TALLY_PROJECTS/business_data_view/migrations/archive/) | Move | Archive existing 13 migration files |
| [`migrations/0001_init.up.sql`](file:///D:/TALLY_PROJECTS/business_data_view/migrations/0001_init.up.sql) | Create | Fresh core schema with signed `tally.voucher_lines.amount` |
| [`migrations/0002_reporting_views.up.sql`](file:///D:/TALLY_PROJECTS/business_data_view/migrations/0002_reporting_views.up.sql) | Create | Fresh vectorized reporting views using signed amounts |
| [`internal/store/vouchers.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/store/vouchers.go) | Update | Map incoming Tally voucher lines to signed `apd.Decimal` |
| [`internal/handler/reports_financial.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/handler/reports_financial.go) | Update | Enforce Rule 5 `apd` checks, correct Working Capital, add date filter |
| [`web/server/src/lib/api.ts`](file:///D:/TALLY_PROJECTS/business_data_view/web/server/src/lib/api.ts) | Update | Support period query params in `balanceSheet` API wrapper |
| [`web/server/src/routes/reports/balance_sheet/+page.svelte`](file:///D:/TALLY_PROJECTS/business_data_view/web/server/src/routes/reports/balance_sheet/+page.svelte) | Update | Pass period picker state to API and render imbalance alert banner |
