# Workflow 04: Multi-FY Voucher & Master Entity Tombstone Sweep

## 1. Metadata & Classification

| Property | Value |
| :--- | :--- |
| **Workflow ID** | `04_multi_fy_voucher_and_tombstone_sweep` |
| **Title** | Multi-FY Voucher & Master Entity Tombstone Sweep |
| **Tier** | **Tier 2** (Soft Delete Safety, Multi-FY Fiscal Boundaries, Audit Trail Preservation) |
| **Primary Category** | Deletion & Audit Consistency |
| **Last Reviewed Date** | 2026-08-05 |
| **Covered Code Base Tags** | `// workflow: tombstone-sweep` |

---

## 2. Intent & Contract

### 2.1 Purpose & Intent
This workflow reconciles active GUID lists from local Tally Prime across past fiscal years (multi-FY) and master collections with Cloud Core. Any entity in PostgreSQL (`vouchers`, `ledgers`, `stock_items`, `groups`, `godowns`) that no longer exists in Tally Prime is marked as soft-deleted (`is_deleted = TRUE`, `deleted_at = now()`) and logged in `tally.tombstone_log` without deleting historical ledger audit lines.

### 2.2 Triggers
- Desktop courier daemon tombstone ticker in [`cmd/tally_connector/main.go`](file:///D:/TALLY_PROJECTS/business_data_view/cmd/tally_connector/main.go#L218-L354).
- HTTP POST request to `/api/v1/sync/tombstones`.

### 2.3 Expected End State
1. Entities missing from Tally Prime have `is_deleted = TRUE` in PostgreSQL.
2. Audit records are logged in `tally.tombstone_log` (`company_id`, `fiscal_year`, `record_type`, `record_guid`, `sync_run_id`).
3. Historical double-entry lines in `tally.voucher_lines` remain completely intact for financial audit compliance.

---

## 3. Ordered Execution Trace

```mermaid
sequenceDiagram
    autonumber
    participant Courier as cmd/tally_connector
    participant XML as internal/tallyxml
    participant Server as cmd/server
    participant Handler as internal/handler/ingestion.go
    participant Store as internal/store/voucher.go
    participant DB as PostgreSQL

    Courier->>Courier: Derive current Indian Fiscal Year (e.g. FY24-25) & iterate past 5 FYs
    
    loop For Each Fiscal Year & Entity Type (Voucher, Ledger, Group, StockItem, Godown)
        Courier->>XML: BuildVoucherKeysExport(companyName, fy) / parseMasterKeys
        Courier->>TallyPrime: HTTP POST (localhost:9000 XML GUID key fetch)
        TallyPrime-->>Courier: Return list of active GUIDs in Tally
        Courier->>Server: POST /api/v1/sync/tombstones (JSON: { record_type, fiscal_year, active_guids })
        Server->>Handler: PostTombstones(pool)
        Handler->>DB: tx.Begin() + set_config('app.company_id', companyID)
        Handler->>Store: ReconcileTombstones(ctx, tx, companyID, recordType, fiscalYear, activeGUIDs, runID)
        Store->>DB: SELECT voucher_guid FROM tally.vouchers WHERE company_id = $1 AND fiscal_year = $2
        Store->>Store: Compute set difference (DB GUIDs - activeGUIDs) -> toTombstone
        alt toTombstone is non-empty
            Store->>DB: UPDATE tally.vouchers SET is_deleted = true WHERE voucher_guid = ANY(toTombstone)
            Store->>DB: INSERT INTO tally.tombstone_log (company_id, record_type, record_guid, sync_run_id)
        end
        Handler->>DB: tx.Commit()
    end
```

### 3.1 Step-by-Step Activity Across Files

1. **[`cmd/tally_connector/main.go`](file:///D:/TALLY_PROJECTS/business_data_view/cmd/tally_connector/main.go#L218-L354)**
   - `syncTombstones(ctx)` calculates current Indian Fiscal Year (`DeriveIndiaFiscalYear`) and iterates back 5 fiscal years (`currFYYear - 4` to `currFYYear`).
   - For vouchers, builds XML requesting `GUID` keys for each fiscal year. For masters (`Ledger`, `StockItem`, `Group`, `Godown`), requests active keys across the collection using [`parseMasterKeys`](file:///D:/TALLY_PROJECTS/business_data_view/cmd/tally_connector/main.go#L356-L429).

2. **[`internal/tallyxml/parser.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/tallyxml/parser.go#L571-L636)**
   - `BuildVoucherKeysExport(companyName, fromDate, toDate)` & `ParseVoucherKeys(reader)` stream GUID key lists from Tally Prime.

3. **[`internal/handler/ingestion.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/handler/ingestion.go#L682-L784)**
   - `PostTombstones(pool)` handler:
     - Enforces payload body size limit `http.MaxBytesReader(w, r.Body, 16<<20)` (Rule 4).
     - Starts transaction `tx, err := pool.Begin(ctx)`.
     - Injects tenant RLS session variable `SELECT set_config('app.company_id', $1, true)`.
     - Invokes [`store.ReconcileTombstones(ctx, tx, companyID, payload.RecordType, payload.FiscalYear, payload.ActiveGUIDs, syncRunID)`](file:///D:/TALLY_PROJECTS/business_data_view/internal/store/voucher.go#L331-L428).
     - Commits transaction `tx.Commit(ctx)`.

4. **[`internal/store/voucher.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/store/voucher.go#L331-L428)**
   - `ReconcileTombstones`:
     - Queries DB for active non-deleted GUIDs for that tenant (and fiscal year for vouchers).
     - Identifies missing GUIDs (`toTombstone`).
     - Executes bulk update `UPDATE tally.<table > SET is_deleted = true, deleted_at = now() WHERE company_id = $1 AND <guid_col> = ANY($2)`.
     - Inserts entries into `tally.tombstone_log`.

---

## 4. Data Touched & Relational Schema

### 4.1 PostgreSQL Tables
- **`tally.vouchers`**: Updated `is_deleted = true, pulled_at = now()`.
- **`tally.ledgers`**: Updated `is_deleted = true, deleted_at = now()`.
- **`tally.stock_items`**: Updated `is_deleted = true, deleted_at = now()`.
- **`tally.groups`**: Updated `is_deleted = true, deleted_at = now()`.
- **`tally.godowns`**: Updated `is_deleted = true, deleted_at = now()`.
- **`tally.tombstone_log`**: `id` (BIGSERIAL), `company_id`, `fiscal_year`, `record_type`, `record_guid`, `sync_run_id`, `tombstoned_at`.

---

## 5. Transactions, Concurrency & Security

1. **Multi-Tenant Isolation (Rule 2)**:
   - `ReconcileTombstones` MUST explicitly filter by `company_id`. Unscoped updates (`UPDATE tally.vouchers SET is_deleted = TRUE`) are strictly prohibited.
2. **Soft Deletes vs Hard Deletes**:
   - `DELETE FROM tally.vouchers` is strictly forbidden. Historical transactions must remain queryable for audit reports while being flagged `is_deleted = true`.

---

## 6. Known Weak Points & Edge Cases

1. **Single Fiscal Year Key Scan Truncation**:
   - If Tally Prime response is truncated due to memory bounds, missing active keys would cause false tombstones. Response streaming via `xml.NewDecoder` ensures complete GUID set ingestion.

---

## 7. Tests & Verification

- **Tombstone Integration Tests**: [`internal/store/store_integration_test.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/store/store_integration_test.go#L381-L472) (`TestReconcileTombstones_SuccessPaths`).

---

## 8. Related Workflows

- **[`02_incremental_master_entity_sync.md`](file:///D:/TALLY_PROJECTS/business_data_view/docs/workflows/02_incremental_master_entity_sync.md)**: Manages master entities checked during tombstone sweeps.
- **[`03_double_entry_voucher_ingestion.md`](file:///D:/TALLY_PROJECTS/business_data_view/docs/workflows/03_double_entry_voucher_ingestion.md)**: Ingests vouchers whose active status is audited by this tombstone sweep.
