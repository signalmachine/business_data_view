# Session Handoff: Tally Data XML Ingestion & Reporting Verification

## 📌 Executive Summary
During this session, we investigated and resolved issues preventing live data from rendering in both the **Desktop Connector Control Panel (`http://127.0.0.1:9090`)** and the **Web UI Dashboard (`http://localhost:8080/app/dashboard/overview`)**.

All issues have been successfully pinpointed, root-caused, fixed, and verified against live PostgreSQL data and Tally Prime XML ingestion.

---

## 🔍 Root Cause Analysis & Fixes Applied

### 1. Web UI Company Selection Mismatch (`guid` vs. `company_id`)
- **Problem:** `stores.svelte.ts` was setting `activeCompanyId` using Tally's string GUID (`fec0d51a-9214-4195-b186-044ef8629056`), whereas all PostgreSQL reporting endpoints filter by the PostgreSQL UUID `company_id` (`e384c528-1e18-4809-9fcb-3581e099256f`).
- **Fix:** Updated `stores.svelte.ts` and `+layout.svelte` to consistently resolve `c.company_id || c.guid`.

### 2. Missing `/api/v1/health` Route & Silent Auth Failure
- **Problem:** The Web UI frontend called `api.health()` (`GET /api/v1/health`), but the backend only listened on `GET /health`. This caused startup requests to fail with a 404, cascading into a failed `Promise.all` call that emptied the active company dropdown on page load.
- **Fix:** Registered `GET /api/v1/health` in `cmd/server/main.go` and added pool connection statistics (`pool_connections`) and AlterID watermarks (`alter_id`).

### 3. Tally XML Master Name Parsing (`NAME.LIST` / `LANGUAGENAME.LIST`)
- **Problem:** Tally Prime XML exports master names inside nested `<NAME.LIST><NAME>` elements. The XML decoder struct was looking only for `<NAME>`, causing all master ledgers, groups, and stock items to be ingested with empty string names (`""`).
- **Fix:** Updated `tallyLedgerXML`, `tallyGroupXML`, and `tallyStockItemXML` in `cmd/tally_connector/main.go` to inspect `NAME.LIST>NAME` and `LANGUAGENAME.LIST>NAME.LIST>NAME`.

### 4. Voucher Line `ledger_guid` Linkage
- **Problem:** Tally XML voucher exports provide `<LEDGERNAME>` on voucher lines, but do not provide a `<LEDGERGUID>`. `ResolveUUID("tally", "")` was generating a dummy UUID `79e70641-04c0-5d3d-b943-f426c9197156` for all voucher lines, breaking the SQL `JOIN` with `tally.ledgers`.
- **Fix:** Updated `IngestVoucher` in `internal/store/voucher.go` to dynamically query `tally.ledgers` by `company_id` and `lower(name)` to assign the exact `ledger_guid` matching the master ledger.

---

## 📊 Current Operational Status & Verification

1. **Voucher-to-Ledger Linkage:**
   - `tally.voucher_lines` <-> `tally.ledgers` match count: **128 / 128 lines matched (100%)**.
2. **Financial Reporting:**
   - **Sales Revenue (YTD):** **₹ 1,48,030.00**
   - **Non-zero Trial Balance Ledgers:** **51 active accounts** populated.
3. **Running Services:**
   - **Cloud Server Core (`cmd/server`):** Active on `http://localhost:8080` (PID / Task Active).
   - **Desktop Connector (`cmd/tally_connector`):** Active on `http://127.0.0.1:9090` syncing with Tally Prime on `http://localhost:9000`.

---

## 🚀 Next Steps / Future Work
- Refresh **`http://localhost:8080/app/dashboard/overview`** in the browser to view the populated dashboard.
- Verify custom PnL primary group mapping rules for Indian Accounting Standard group hierarchies if custom groups are added in Tally.

---

## 📜 Workspace Rules Updated (`.agents/AGENTS.md`)
Codified **Rule 30**, **Rule 31**, and **Rule 32** into [.agents/AGENTS.md](file:///d:/TALLY_PROJECTS/business_data_view/.agents/AGENTS.md):
- **Rule 30 (Tally Master XML Name Parsing & Voucher Line Ledger Linkage):** Mandates `<NAME.LIST>` unmarshaling fallbacks and dynamic `(company_id, lower(name))` database lookups for voucher lines.
- **Rule 31 (REST Endpoint Versioning Parity & Frontend Probe Resilience):** Mandates route prefix aliases (`/health` and `/api/v1/health`) and defensive `.catch()` error handling in Svelte load handlers.
- **Rule 32 (PostgreSQL Row-Level Security & Session Variable Scoping):** Mandates explicit session variable scoping (`set_config('app.company_id', ...)`) for non-superuser RLS query execution.
