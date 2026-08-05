# Workflow 02: Incremental Master Entity Synchronization

## 1. Metadata & Classification

| Property | Value |
| :--- | :--- |
| **Workflow ID** | `02_incremental_master_entity_sync` |
| **Title** | Incremental Master Entity Synchronization (Groups, Ledgers, Stock Items, Godowns) |
| **Tier** | **Tier 1** (Standard Master Ingestion with Savepoint Error Isolation & Monotonic Watermarks) |
| **Primary Category** | ETL & Master Synchronization |
| **Last Reviewed Date** | 2026-08-05 |
| **Covered Code Base Tags** | `// workflow: master-sync` |

---

## 2. Intent & Contract

### 2.1 Purpose & Intent
This workflow fetches tenant cursor watermarks (`alter_id`) from Cloud Core, queries Tally Prime XML HTTP for master entity records (`Group`, `Ledger`, `StockItem`, `Godown`) where `ALTERID > cursor`, sanitizes control characters, transforms raw XML into JSON batch payloads, and upserts them into PostgreSQL with strict savepoint failure isolation and monotonic cursor watermark advancement.

### 2.2 Triggers
- Daemon master sync ticker in [`cmd/tally_connector/main.go`](file:///D:/TALLY_PROJECTS/business_data_view/cmd/tally_connector/main.go#L531-L763).
- Manual sync trigger via desktop control panel API (`POST /api/trigger-sync`).

### 2.3 Expected End State
1. Active master entities are inserted/updated in `tally.groups`, `tally.ledgers`, `tally.stock_items`, and `tally.godowns`.
2. Sync watermark [`tally.sync_cursors`](file:///D:/TALLY_PROJECTS/business_data_view/internal/store/cursor.go#L23-L32) advances monotonically to `maxAlterID` for each master type.
3. Telemetry audit record is appended to `tally.sync_runs`.

---

## 3. Ordered Execution Trace

```mermaid
sequenceDiagram
    autonumber
    participant Courier as cmd/tally_connector
    participant Server as cmd/server
    participant Handler as internal/handler/ingestion.go
    participant XML as internal/tallyxml
    participant Store as internal/store
    participant DB as PostgreSQL

    Courier->>Server: GET /api/v1/sync/status?company_guid=<guid>
    Server->>Handler: GetSyncStatus(pool)
    Handler->>Store: GetCursor(ctx, pool, companyID, masterType)
    Store->>DB: SELECT last_alter_id FROM tally.sync_cursors
    Server-->>Courier: Return { "cursors": { "ledger": 1042, ... } }
    
    Courier->>XML: BuildTDLEnvelope(companyName, "Ledger", cursor)
    Courier->>TallyPrime: HTTP POST (localhost:9000 XML)
    TallyPrime-->>Courier: Return XML Response (Filtered by ALTERID > 1042)
    Courier->>XML: xml.NewDecoder + NewXMLSanitizingReader
    
    Courier->>Server: POST /api/v1/masters/ledgers (JSON DTO Payload)
    Server->>Handler: PostLedgers(pool)
    Handler->>DB: tx.Begin() + set_config('app.company_id', companyID)
    
    loop For Each Ledger Entry
        Handler->>DB: spTx = tx.Begin() (Savepoint)
        Handler->>Store: IngestLedger(ctx, spTx, companyID, ledger)
        Store->>DB: INSERT INTO tally.ledgers ON CONFLICT DO UPDATE
        alt Success
            Handler->>DB: spTx.Commit()
            Handler->>Handler: Track maxAlterID
        else Failure
            Handler->>DB: spTx.Rollback()
            Handler->>Handler: Append to rejected list
        end
    end
    
    Handler->>Store: SetCursor(ctx, tx, companyID, "ledger", maxAlterID)
    Store->>DB: UPDATE tally.sync_cursors WHERE EXCLUDED.last_alter_id > current
    Handler->>DB: tx.Commit()
    Handler->>DB: INSERT INTO tally.sync_runs (master telemetry)
    Server-->>Courier: 200 OK { status: "success", results: {...}, cursor: maxAlterID }
```

### 3.1 Step-by-Step Activity Across Files

1. **[`cmd/tally_connector/main.go`](file:///D:/TALLY_PROJECTS/business_data_view/cmd/tally_connector/main.go#L531-L763)**
   - Invokes `syncMaster(ctx, companyName, companyGUID, masterType, cursor)`.
   - Sends `GET /api/v1/sync/status` with `X-Company-GUID` to fetch current tenant cursors.

2. **[`internal/handler/ingestion.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/handler/ingestion.go#L786-L824)**
   - `GetSyncStatus(pool)` calls [`store.GetCursor(ctx, pool, companyID, masterType)`](file:///D:/TALLY_PROJECTS/business_data_view/internal/store/cursor.go#L11-L21) for each entity type and returns JSON `{ "cursors": { "group": N, "ledger": N, "stock_item": N, "godown": N } }`.

3. **[`internal/tallyxml/parser.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/tallyxml/parser.go#L462-L568)**
   - `BuildTDLEnvelope(companyName, recordType, cursor)` constructs TDL XML envelope requesting fields and setting TDL filter `$ALTERID > cursor`.

4. **[`internal/tallyxml/parser.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/tallyxml/parser.go)**
   - Courier streams response using `xml.NewDecoder(r)` wrapped with `tallyxml.NewXMLSanitizingReader` to scrub invalid UTF-8 and ASCII control characters (`\x00` - `\x1F` except newlines/tabs) (Rule 9). Operates via [`ParseTallyOpeningOrClosingBalance`](file:///D:/TALLY_PROJECTS/business_data_view/internal/tallyxml/parser.go#L143-L173) for opening balances.

5. **[`internal/handler/ingestion.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/handler/ingestion.go#L177-L579)**
   - `PostGroups`, `PostLedgers`, `PostStockItems`, and `PostGodowns` handlers:
     - Wrap `r.Body` with `http.MaxBytesReader(w, r.Body, 8<<20)` (Rule 4).
     - Begin parent transaction `tx, err := pool.Begin(ctx)`.
     - Inject tenant RLS session variable `SELECT set_config('app.company_id', $1, true)`.
     - **Savepoint Loop (Rule 1)**: For each record in batch, creates a savepoint transaction `spTx, err := tx.Begin(ctx)`.
     - Calls corresponding store ingestion function:
       - [`store.IngestLedger(ctx, spTx, companyID, l)`](file:///D:/TALLY_PROJECTS/business_data_view/internal/store/ledger.go#L14-L59)
       - [`store.IngestGroup(ctx, spTx, companyID, g)`](file:///D:/TALLY_PROJECTS/business_data_view/internal/store/ledger.go#L157-L182)
       - [`store.IngestStockItem(ctx, spTx, companyID, s)`](file:///D:/TALLY_PROJECTS/business_data_view/internal/store/ledger.go#L61-L154)
       - [`store.IngestGodown(ctx, spTx, companyID, gd)`](file:///D:/TALLY_PROJECTS/business_data_view/internal/store/ledger.go#L184-L208)
     - On error, rolls back savepoint `spTx.Rollback(ctx)` and logs rejection without breaking the parent transaction. On success, commits `spTx.Commit(ctx)` and updates `maxAlterID`.
     - Calls [`store.SetCursor(ctx, tx, companyID, recordType, maxAlterID)`](file:///D:/TALLY_PROJECTS/business_data_view/internal/store/cursor.go#L23-L32).
     - Commits parent transaction `tx.Commit(ctx)`.
     - Writes telemetry record [`recordMasterSyncRun(...)`](file:///D:/TALLY_PROJECTS/business_data_view/internal/handler/ingestion.go#L581-L590) directly to `tally.sync_runs`.

---

## 4. Data Touched & Relational Schema

### 4.1 Database Tables
- **`tally.groups`**: `(company_id, tally_guid) UNIQUE`, `name`, `parent_group_guid`, `alter_id`.
- **`tally.ledgers`**: `(company_id, tally_guid) UNIQUE`, `name`, `parent_group`, `opening_balance` (`NUMERIC(28,10)`), `alter_id`.
- **`tally.stock_items`**: `(company_id, item_guid) UNIQUE`, `name`, `parent_group`, `base_units`, `opening_balance`, `opening_value`, `closing_balance`, `closing_value`, `alter_id`.
- **`tally.godowns`**: `(company_id, godown_guid) UNIQUE`, `name`, `parent_godown_guid`, `alter_id`.
- **`tally.sync_cursors`**: `(company_id, record_type) PRIMARY KEY`, `last_alter_id`, `last_synced_at`.

---

## 5. Transactions, Concurrency & Security

1. **Savepoint Error Isolation (Rule 1)**:
   - Each master record ingestion is executed inside a PostgreSQL savepoint transaction (`spTx := tx.Begin()`).
   - If record $N$ fails validation, `spTx.Rollback()` isolates the failure. Item $N+1$ can still succeed, preventing single corrupt records from aborting whole batch syncs.
2. **Binary COPY Prohibition (Rule 1)**:
   - Savepoint loops use standard parameterized batch statements or single-record queries (`spTx.Exec` / `spTx.QueryRow`). Binary COPY (`tx.CopyFrom`) is strictly prohibited inside savepoints.
3. **Monotonic Watermark Protection (Rule 25)**:
   - `store.SetCursor` uses SQL clause `WHERE EXCLUDED.last_alter_id > tally.sync_cursors.last_alter_id`. Cursors can never regress backward.

---

## 6. Known Weak Points & Edge Cases

1. **Parent Entity Ordering Dependency**:
   - If a child ledger arrives before its parent group record, foreign key resolution uses UUID v5 placeholder hashes. When the real parent group is ingested later, `ON CONFLICT (company_id, tally_guid) DO UPDATE` refreshes the entity details seamlessly.
2. **Partial Batch Max AlterID Skew**:
   - If the item with the highest `alter_id` in a batch fails while lower items succeed, `maxAlterID` is tracked only across *successfully ingested* items to prevent advancing the watermark past un-ingested records.

---

## 7. Tests & Verification

- **Store Master Tests**: [`internal/store/store_integration_test.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/store/store_integration_test.go#L197-L332) (`TestIngestLedger_InsertAndUpdate`, `TestIngestStockItem_InsertAndUpdate`, `TestIngestGroup_And_Godown`, `TestIngestGodown_WithAlterIDAndTombstone`).
- **Sanitizing Reader Tests**: [`internal/tallyxml/parser_test.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/tallyxml/parser_test.go) (`TestNewXMLSanitizingReader_ControlCharacters`).

---

## 8. Related Workflows

- **[`01_company_discovery_and_credential_binding.md`](file:///D:/TALLY_PROJECTS/business_data_view/docs/workflows/01_company_discovery_and_credential_binding.md)**: Establishes company records prior to master entity sync.
- **[`03_double_entry_voucher_ingestion.md`](file:///D:/TALLY_PROJECTS/business_data_view/docs/workflows/03_double_entry_voucher_ingestion.md)**: Consumes ledgers and stock items created during master sync for voucher line item resolution.
- **[`04_multi_fy_voucher_and_tombstone_sweep.md`](file:///D:/TALLY_PROJECTS/business_data_view/docs/workflows/04_multi_fy_voucher_and_tombstone_sweep.md)**: Soft-deletes master entities missing from Tally Prime.
