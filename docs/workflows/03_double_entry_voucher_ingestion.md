# Workflow 03: Double-Entry Voucher Ingestion & Trigger Balance Validation

## 1. Metadata & Classification

| Property | Value |
| :--- | :--- |
| **Workflow ID** | `03_double_entry_voucher_ingestion` |
| **Title** | Double-Entry Voucher Ingestion & Trigger Balance Validation |
| **Tier** | **Tier 2** (High Risk: Paisa Precision `apd/v3`, PostgreSQL Statement Balance Triggers, Financial Audit Log) |
| **Primary Category** | Accounting & Ingestion Pipeline |
| **Last Reviewed Date** | 2026-08-05 |
| **Covered Code Base Tags** | `// workflow: voucher-ingestion` |

---

## 2. Intent & Contract

### 2.1 Purpose & Intent
This workflow streams double-entry accounting vouchers from Tally Prime XML or multi-source APIs into PostgreSQL. It validates double-entry balance invariants ($\sum \text{Debits} - \sum \text{Credits} = 0$), parses exact numeric representations using CockroachDB [`apd/v3`](file:///D:/TALLY_PROJECTS/business_data_view/internal/store/voucher.go#L159-L162) (inspecting `cond.Any()` condition flags), inserts lines using a single multi-row `INSERT` statement to satisfy PostgreSQL `AFTER STATEMENT` balance check triggers, and logs voucher amount alterations.

### 2.2 Triggers
- Desktop courier voucher daemon ticker in [`cmd/tally_connector/main.go`](file:///D:/TALLY_PROJECTS/business_data_view/cmd/tally_connector/main.go#L765-L891).
- HTTP POST request to `/api/v1/vouchers` with header `X-Connector-API-Key`.

### 2.3 Expected End State
1. Voucher header stored in `tally.vouchers` (`amount` as `NUMERIC(28,10)`).
2. All line items inserted into `tally.voucher_lines` in a single SQL statement.
3. PostgreSQL balance check trigger (`trg_voucher_balance_check_insert`) succeeds without raising an exception.
4. Bill allocations, cost centers, and inventory items written to `tally.voucher_bill_allocations`, `tally.voucher_cost_centers`, and `tally.voucher_inventory_lines`.
5. Telemetry updated in `tally.sync_runs` (`status = 'committed'`). If execution fails, `tally.sync_runs` is updated to `'failed'` outside transaction rollback.

---

## 3. Ordered Execution Trace

```mermaid
sequenceDiagram
    autonumber
    participant Courier as cmd/tally_connector
    participant Server as cmd/server
    participant Auth as internal/auth/connector_auth.go
    participant Handler as internal/handler/ingestion.go
    participant Store as internal/store/voucher.go
    participant APD as cockroachdb/apd/v3
    participant DB as PostgreSQL

    Courier->>Server: POST /api/v1/vouchers (JSON Payload 32MB max)
    Server->>Auth: ConnectorAuthMiddleware
    Auth->>Handler: PostVouchers(pool)
    Handler->>DB: INSERT INTO tally.sync_runs (status='running') -> syncRunID
    Handler->>DB: tx.Begin() + set_config('app.company_id', companyID)
    
    loop For Each Voucher Entry
        Handler->>Store: ValidateDoubleEntry(v.Lines)
        alt Unbalanced
            Handler->>Handler: Mark rejected: "double-entry imbalance"
        else Balanced
            Handler->>Store: IngestVoucher(ctx, tx, companyID, v)
            Store->>DB: SELECT alter_id, amount FROM tally.vouchers WHERE voucher_guid = $1
            Store->>DB: INSERT INTO tally.vouchers ON CONFLICT DO UPDATE
            Store->>APD: NewFromString(line.Amount) -> Check parseErr & cond.Any()
            Store->>DB: DELETE FROM tally.voucher_lines WHERE voucher_guid = $1
            Store->>DB: INSERT INTO tally.voucher_lines VALUES ($1..$9), ($10..$18)... (Single Statement Batch)
            DB->>DB: PostgreSQL Trigger: trg_voucher_balance_check_insert
            Store->>DB: INSERT INTO tally.voucher_bill_allocations & voucher_cost_centers
        end
    end

    Handler->>Store: SetCursor(ctx, tx, companyID, "voucher", maxAlterID)
    alt Parent Commit Success
        Handler->>DB: tx.Commit()
        Handler->>DB: UPDATE tally.sync_runs SET status='committed', finished_at=now()
    else Commit Failure / Panic
        Handler->>DB: tx.Rollback()
        Handler->>DB: UPDATE tally.sync_runs SET status='failed', finished_at=now() (Direct Pool Exec)
    end
```

### 3.1 Step-by-Step Activity Across Files

1. **[`internal/handler/ingestion.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/handler/ingestion.go#L20-L198)**
   - `PostVouchers(pool)` handler wraps body with `http.MaxBytesReader(w, r.Body, 32<<20)` (Rule 4).
   - Inserts sync run tracking record into `tally.sync_runs` outside the data transaction. Defines closure `failSyncRun(errDetail)` to update `tally.sync_runs SET status = 'failed'` directly via `pool.Exec` on error (Rule 8).
   - Starts parent transaction `tx, err := pool.Begin(ctx)`.
   - Sets RLS session context `SELECT set_config('app.company_id', $1, true)`.

2. **[`internal/store/balance.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/store/balance.go#L12-L43)**
   - `ValidateDoubleEntry(lines)` calculates running debit and credit sums using `apd.Decimal`:
     - Checks `cond.Any()` flags on line amounts.
     - Confirms $\sum \text{Debits} - \sum \text{Credits} = 0$. Rejects unbalanced vouchers prior to database execution.

3. **[`internal/store/voucher.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/store/voucher.go#L34-L321)**
   - `IngestVoucher(ctx, db, companyID, v)`:
     - Resolves GUID via [`ResolveUUID(dataSource, rawID)`](file:///D:/TALLY_PROJECTS/business_data_view/internal/store/voucher.go#L25-L32) (supports real UUIDs or deterministic SHA-1 UUID v5 for external IDs).
     - Queries previous voucher snapshot to check if amount changed. If modified, logs alteration record in `tally.voucher_alteration_log` via [`logAlteration`](file:///D:/TALLY_PROJECTS/business_data_view/internal/store/voucher.go#L323-L329).
     - Upserts header into `tally.vouchers` (`ON CONFLICT (company_id, voucher_guid) DO UPDATE`).
     - Clears old line items (`DELETE FROM tally.voucher_lines` and `DELETE FROM tally.voucher_inventory_lines`).
     - Parses line amounts with `apd.NewFromString(line.Amount)` and explicitly validates condition flags: `if parseErr != nil || cond.Any() { return error }` (Rule 5).
     - **Single-Statement Batching (Rule 10)**: Constructs a single SQL query string `INSERT INTO tally.voucher_lines (...) VALUES ($1..$9), ($10..$18), ...` and executes it via `db.Exec`.

4. **PostgreSQL Schema Trigger**:
   - `AFTER STATEMENT` trigger `trg_voucher_balance_check_insert` fires immediately after the single multi-row `INSERT` statement finishes, evaluating $\sum \text{amount} = 0$ for that `voucher_guid`. Because all lines were inserted in one statement, the trigger finds the complete voucher balanced and passes.

---

## 4. Data Touched & Relational Schema

### 4.1 PostgreSQL Tables & Triggers
- **`tally.vouchers`**: `voucher_guid` (UUID PK), `company_id` (FK), `amount` (`NUMERIC(28,10)`), `voucher_type`, `vch_date`, `is_cancelled` (BOOL), `alter_id`.
- **`tally.voucher_lines`**: `company_id`, `voucher_guid`, `line_order`, `ledger_guid`, `ledger_name`, `amount` (`NUMERIC(28,10)`), `is_deemed_positive` (BOOL), `side` (`'debit'`/`'credit'`).
- **`tally.voucher_inventory_lines`**: Inventory allocations (`item_guid`, `godown_guid`, `quantity`, `rate`, `amount`).
- **`tally.voucher_alteration_log`**: `company_id`, `voucher_guid`, `alter_id_before`, `alter_id_after`, `field_changed`, `old_value`, `new_value`.
- **Triggers**:
  - `trg_voucher_balance_check_insert` (`AFTER INSERT ON tally.voucher_lines FOR EACH STATEMENT`).
  - `trg_voucher_balance_check_update` (`AFTER UPDATE ON tally.voucher_lines FOR EACH STATEMENT`).

---

## 5. Transactions, Concurrency & Security

1. **Paisa Precision & `apd/v3` Condition Flag Inspection (Rule 5)**:
   - Floating point arithmetic (`float32`/`float64`) is prohibited.
   - Every decimal parse call (`apd.NewFromString` / `dec.SetString`) MUST inspect condition flags (`cond.Any()`). If `Inexact`, `Overflow`, `Underflow`, `NaN`, or `InvalidOperation` occurs, the error is returned immediately.
2. **Single-Statement Batching Requirement (Rule 10)**:
   - PostgreSQL triggers run `AFTER STATEMENT`. Inserting lines via per-row `Exec` loops causes immediate trigger failure on line 1. Single-statement multi-row `INSERT` is mandatory.
3. **Telemetry Rollback Survival (Rule 8)**:
   - If `tx.Commit()` fails or a processing error occurs, `failSyncRun` writes `status = 'failed'` directly to `pool` outside the rolled-back transaction so failed runs never show as orphaned `'running'` status on monitoring dashboards.

---

## 6. Known Weak Points & Edge Cases

1. **Per-Row Exec Loop Anti-Pattern**:
   - Refactoring line insertion to loop over `db.Exec` per line will trip `trg_voucher_balance_check_insert` on the first debit line. Line insertion must remain batched in a single statement.
2. **Cancelled Vouchers**:
   - Cancelled vouchers (`is_cancelled = TRUE`) bypass double-entry line balance checks as lines are zeroed or omitted.

---

## 7. Tests & Verification

- **Voucher Store Tests**: [`internal/store/voucher_test.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/store/voucher_test.go) (`TestValidateDoubleEntry`, `TestIngestVoucher_DoubleEntryBalance`).
- **Integration Tests**: [`internal/store/store_integration_test.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/store/store_integration_test.go#L84-L154) (`TestIngestVoucher_InsertAndUpdate`).

---

## 8. Related Workflows

- **[`02_incremental_master_entity_sync.md`](file:///D:/TALLY_PROJECTS/business_data_view/docs/workflows/02_incremental_master_entity_sync.md)**: Synchronizes master ledgers required by line items.
- **[`04_multi_fy_voucher_and_tombstone_sweep.md`](file:///D:/TALLY_PROJECTS/business_data_view/docs/workflows/04_multi_fy_voucher_and_tombstone_sweep.md)**: Reconciles deleted vouchers across fiscal years.
- **[`05_multi_source_financial_ingestion.md`](file:///D:/TALLY_PROJECTS/business_data_view/docs/workflows/05_multi_source_financial_ingestion.md)**: Generates synthetic double-entry vouchers submitted to this ingestion pipeline.
- **[`08_financial_statement_reporting.md`](file:///D:/TALLY_PROJECTS/business_data_view/docs/workflows/08_financial_statement_reporting.md)**: Aggregates ingested vouchers into Trial Balance, P&L, and Balance Sheet reports.
- **[`10_monthly_balance_reconciliation_service.md`](file:///D:/TALLY_PROJECTS/business_data_view/docs/workflows/10_monthly_balance_reconciliation_service.md)**: Reconciles monthly sums of ingested vouchers against Tally Prime.
