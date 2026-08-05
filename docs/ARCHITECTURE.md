# Technical Architecture Specification: Business Data View

This document provides a comprehensive technical reference for the **Business Data View** unified accounting ledger monorepo.

---

## 1. System Philosophy & Stack Constraints

1. **Schema-First Relational Model:** The PostgreSQL relational schema in `tally` is the primary domain representation. Application logic is built around PostgreSQL views, indexes, and constraint triggers.
2. **Raw SQL & Native `pgx/v5`:** No ORM, no repository pattern, no DDD wrappers. Interactivity uses native `github.com/jackc/pgx/v5` (`*pgxpool.Pool` and `pgx.Tx`) over binary protocol with `DBTX` interface abstraction.
3. **Paisa-Precision Arithmetic:** All monetary amounts are stored in PostgreSQL as `NUMERIC(28,10)` and processed in Go using `github.com/cockroachdb/apd/v3` with precision 34 to eliminate floating-point rounding errors.
4. **Database-Level Double-Entry Enforcement:** Invariant $\sum \text{Debits} - \sum \text{Credits} = 0$ is guaranteed per statement by PostgreSQL `AFTER STATEMENT` triggers (`trg_voucher_balance_check_insert`, `trg_voucher_balance_check_update`, `trg_voucher_balance_check_delete`). Ingestion logic batch-inserts all lines for a voucher in a single statement.

---

## 2. Relational Database Schema (`migrations/0001_init.up.sql`)

### 2.1 Table Taxonomy
All tenant tables reside in the `tally` schema and are partitioned by composite primary keys starting with `company_id`.

- **Control & Tenant Management:**
  - `tally.users`: User accounts (`id`, `email`, `password_hash`).
  - `tally.companies`: Tenant companies (`company_id`, `tally_guid`, `owner_user_id`).
  - `tally.company_access`: Access control junction (`company_id`, `user_id`, `role`).
  - `tally.connector_credentials`: SHA-256 hashed API keys (`hashed_key`, `company_id`).
  - `tally.sync_cursors`: High-water mark AlterID cursors per record type (`company_id`, `record_type`, `last_alter_id`).
  - `tally.sync_runs`: Observability audit logs for sync runs (`run_token`, `status`, `rows_upserted`, `alter_id_after`).
  - `tally.tombstone_log`: Log of deleted vouchers/masters detected during full sweeps.

- **Master Data Tables:**
  - `tally.groups`: Master account groups (`group_guid`, `name`, `parent`, `primary_group`).
  - `tally.ledgers`: Master ledgers (`ledger_guid`, `name`, `parent_group`, `tax_subtype`, `opening_balance`, `gstin`, `pan`).
  - `tally.godowns`: Master warehouses (`godown_guid`, `name`, `parent`, `alter_id`, `deleted_at`).
  - `tally.stock_items`: Master inventory items (`item_guid`, `name`, `opening_balance`, `opening_value`, `closing_balance`, `closing_value`).
 
- **Double-Entry Transactions:**
  - `tally.vouchers`: Header records (`voucher_guid`, `data_source`, `alter_id`, `vch_date`, `amount`, `party_ledger_guid`).
  - `tally.voucher_lines`: Line items (`line_order`, `ledger_guid`, `amount`, `side`, `is_deemed_positive`).
  - `tally.voucher_bill_allocations`: Bill allocations (`alloc_order`, `bill_name`, `bill_type`, `amount`).
  - `tally.voucher_cost_centers`: Cost center allocations (`cc_name`, `cc_category`, `amount`).
  - `tally.voucher_inventory_lines`: Inventory movements (`inventory_order`, `item_guid`, `billed_qty`, `amount`).
  - `tally.voucher_batch_allocations`: Batch & expiry details (`batch_name`, `mfg_date`, `expiry_date`, `godown_name`).

---

## 3. Security Architecture: Row-Level Security (RLS)

PostgreSQL Row-Level Security (RLS) is enabled across all multi-tenant tables.
- **Tenant Isolation Policy:**
  ```sql
  CREATE POLICY tenant_vouchers_isolation ON tally.vouchers
  USING (company_id = NULLIF(current_setting('app.company_id', true), '')::uuid)
  WITH CHECK (company_id = NULLIF(current_setting('app.company_id', true), '')::uuid);
  ```
- **Execution Rule:** Application code running under `app_user` (`NOBYPASSRLS`) opens a transaction and immediately executes:
  ```sql
  SET LOCAL app.company_id = '00000000-0000-0000-0000-000000000001';
  ```
  This guarantees that queries can only see and mutate rows belonging to that specific tenant.

---

## 4. Double-Entry Constraint Trigger Mechanics

To ensure no unbalanced voucher can ever be committed to the database, statement-level `AFTER STATEMENT` triggers are registered on `tally.voucher_lines` for `INSERT`, `UPDATE`, and `DELETE` operations:

```sql
CREATE OR REPLACE FUNCTION tally.fn_check_voucher_balance() RETURNS TRIGGER AS $$
DECLARE
    unbalanced_guid UUID;
    imbalance NUMERIC(28,10);
BEGIN
    IF (TG_OP = 'INSERT') THEN
        SELECT vl.voucher_guid, SUM(CASE WHEN vl.side = 'debit' THEN vl.amount ELSE -vl.amount END)
        INTO unbalanced_guid, imbalance
        FROM tally.voucher_lines vl
        WHERE vl.voucher_guid IN (SELECT voucher_guid FROM new_table)
        GROUP BY vl.company_id, vl.voucher_guid
        HAVING SUM(CASE WHEN vl.side = 'debit' THEN vl.amount ELSE -vl.amount END) <> 0
        LIMIT 1;
    ELSIF (TG_OP = 'UPDATE') THEN
        SELECT vl.voucher_guid, SUM(CASE WHEN vl.side = 'debit' THEN vl.amount ELSE -vl.amount END)
        INTO unbalanced_guid, imbalance
        FROM tally.voucher_lines vl
        WHERE vl.voucher_guid IN (SELECT voucher_guid FROM new_table UNION SELECT voucher_guid FROM old_table)
        GROUP BY vl.company_id, vl.voucher_guid
        HAVING SUM(CASE WHEN vl.side = 'debit' THEN vl.amount ELSE -vl.amount END) <> 0
        LIMIT 1;
    ELSIF (TG_OP = 'DELETE') THEN
        SELECT vl.voucher_guid, SUM(CASE WHEN vl.side = 'debit' THEN vl.amount ELSE -vl.amount END)
        INTO unbalanced_guid, imbalance
        FROM tally.voucher_lines vl
        WHERE vl.voucher_guid IN (SELECT voucher_guid FROM old_table)
        GROUP BY vl.company_id, vl.voucher_guid
        HAVING SUM(CASE WHEN vl.side = 'debit' THEN vl.amount ELSE -vl.amount END) <> 0
        LIMIT 1;
    END IF;

    IF unbalanced_guid IS NOT NULL THEN
        RAISE EXCEPTION 'Voucher % is unbalanced by %', unbalanced_guid, imbalance;
    END IF;
    RETURN NULL;
END;
$$ LANGUAGE plpgsql;

CREATE TRIGGER trg_voucher_balance_check_insert
AFTER INSERT ON tally.voucher_lines
REFERENCING NEW TABLE AS new_table
FOR EACH STATEMENT
EXECUTE FUNCTION tally.fn_check_voucher_balance();

CREATE TRIGGER trg_voucher_balance_check_update
AFTER UPDATE ON tally.voucher_lines
REFERENCING NEW TABLE AS new_table OLD TABLE AS old_table
FOR EACH STATEMENT
EXECUTE FUNCTION tally.fn_check_voucher_balance();

CREATE TRIGGER trg_voucher_balance_check_delete
AFTER DELETE ON tally.voucher_lines
REFERENCING OLD TABLE AS old_table
FOR EACH STATEMENT
EXECUTE FUNCTION tally.fn_check_voucher_balance();
```
- **Transition Table Optimization:** By referencing `new_table` and `old_table`, balance verification is scoped strictly to vouchers modified in the current statement, avoiding full-table scans. Because these triggers fire immediately after each statement, application ingestion routines (e.g. `IngestVoucher`) MUST insert all lines of a voucher in a single multi-row `INSERT` statement.

---

## 5. Ingestion Pipeline & Bulk Streaming (`pgx.CopyFrom`)

1. **Authentication:** Request header `X-Connector-API-Key` is hashed (SHA-256) and verified against `tally.connector_credentials`.
2. **APD Double-Entry Validation:** Go function `store.ValidateDoubleEntry` checks that $\sum \text{Debits} - \sum \text{Credits} = 0$ using `apd.Decimal`.
3. **Savepoint Protection:** Each voucher item executes within a nested transaction savepoint (`spTx`). If ingestion fails for a single voucher, the savepoint rolls back without invalidating the parent batch transaction. Master data ingestion endpoints (`PostLedgers`, `PostStockItems`, `PostGroups`, `PostGodowns`) similarly isolate per-record ingestion using savepoints and return structured execution statistics and rejected item arrays.
4. **High-Throughput Lines Stream:** Voucher header is upserted via `ON CONFLICT (company_id, voucher_guid) DO UPDATE`, followed by deleting existing lines and bulk-streaming new lines using `pgx.CopyFrom`.

---

## 6. Statutory & Compliance Views (`migrations/0002_reporting_views.up.sql`, `migrations/0013_stock_trading_account_and_closing_stock_asset.up.sql`)

### 6.1 Statutory Views (`reports.*`)
- `reports.group_hierarchy`: Recursive CTE resolving group hierarchies anchored on top-level categories (including `LOWER(parent) = 'primary'`).
- `reports.ledgers_all`: Base view mapping physical ledgers from `tally.ledgers` (stock is excluded from the trial balance base view to guarantee $0.00$ balance statement equality).
- `reports.daybook`: Chronological voucher list.
- `reports.cash_bank_books`: Cash flow register filtering Bank/Cash ledgers.
- `reports.trial_balance`: Aggregates opening balance, total debits, total credits, and closing balance per physical ledger, joined with `reports.group_hierarchy`. Go handler computes gross debit and gross credit accumulators per group (`ClosingDebit` / `ClosingCredit`) and supports server-side `?hide_zero=true` filtering.
- `reports.pnl`: Aggregates revenue and expense ledgers along with Trading Account Opening Stock (debit under `Direct Expenses`) and Closing Stock valuation credit (credit under `Direct Expenses`) sourced from `reports.stock_valuation_entries`.
- `reports.balance_sheet`: Aggregates asset, liability, and equity ledgers, including Closing Stock as a Current Asset (sourced from `reports.stock_valuation_entries`) and current period Net Profit (dynamically calculated from `reports.pnl`). In Go handlers, Working Capital is derived as $\text{Current Assets} - \text{Current Liabilities}$.

### 6.2 Compliance Audit Views (`analytics.*`)
- `analytics.gst_tax_mismatch`: Flags IGST on intrastate sales or CGST/SGST on interstate sales.
- `analytics.tds_no_pan_violations`: Flags TDS deductions at lower rates for vendors missing a PAN.
- `analytics.cash_threshold_violations`: Flags single-day aggregate cash payments to a party > ₹10,000 under Section 40A(3).
- `analytics.structured_payments`: Flags split cash payments to the same party within 3 days.
- `analytics.related_party_proxies`: Flags distinct vendors sharing phone numbers, PANs, or addresses.
- `analytics.benfords_law_check`: Computes first-digit frequency distribution on voucher amounts $\ge 1.00$.
- `analytics.same_day_reversals`: Flags same-day debit/credit offsetting entries on the same account.

---

## 7. Multi-Source Integration Engine (`internal/multisource/`)

External non-Tally data streams are converted into balanced synthetic vouchers using deterministic SHA1 UUIDv5 derivation:
- **Stripe:** Converts charges, fees, payouts, and refunds into double-entry Sales, Journal, Contra, and Credit Note vouchers.
- **Shopify:** Converts orders into Sales vouchers with itemized inventory lines, shipping income, and sales tax lines.
- **Bank Feed:** Converts inflows and outflows into Receipt and Payment vouchers.

---

## 8. Verification & Testing Strategy

- **Unit & Component Test Suite**: Fast in-memory unit tests across `internal/*` and HTTP handler component tests in `cmd/server` (`go test ./...`).
- **Audit & Remediation Report**: Detailed review of unit and component test suites in [testing_reviews_1.md](file:///d:/TALLY_PROJECTS/business_data_view/docs/reviews/testing_reviews_1.md).
- **Live Tally Sync Integration Guide**: Specifications and 4-scenario verification for live Tally Prime and PostgreSQL sync tests in [LIVE_SYNC_TESTING.md](file:///d:/TALLY_PROJECTS/business_data_view/docs/testing/LIVE_SYNC_TESTING.md).
- **Unified Testing Guide**: Architecture, testing pyramid, and full package test catalog in [README.md](file:///d:/TALLY_PROJECTS/business_data_view/docs/testing/README.md).

---

## 9. Process Lifecycle, Health Monitoring & Graceful Shutdown

1. **Pre-flight Connectivity Gate:**
   During boot, application binaries (`server.exe`, `seed.exe`, `repl.exe`) instantiate `*pgxpool.Pool` and immediately execute a 5-second context-bounded `pool.Ping(ctx)`. If PostgreSQL is unreachable or times out, the process halts immediately with a fatal error exit code (`1`), preventing invalid or hanging server states.

2. **Fatal Schema Migration Gate:**
   `cmd/server/main.go` runs schema migrations prior to starting the web server. If schema migrations fail (e.g. database unreachable or migration error), startup halts immediately via `log.Fatalf`.

3. **Active Health Probe (`GET /health`):**
   Exposes an unauthenticated readiness/liveness probe endpoint (`GET /health`) executing a 2-second bounded database `Ping()`.
   - Returns `200 OK` `{"status":"ok","database":"connected"}` when PostgreSQL is healthy.
   - Returns `503 Service Unavailable` `{"status":"degraded","database":"unreachable"}` when PostgreSQL is disconnected.

4. **Graceful OS Signal Shutdown:**
   `cmd/server` handles `SIGINT` and `SIGTERM` OS signals via `signal.NotifyContext`. Upon signal receipt, `http.Server.Shutdown()` drains active connections with a 5-second deadline before closing the database pool cleanly via `defer pool.Close()`.

