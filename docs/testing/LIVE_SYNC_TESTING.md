# Live Tally Prime Integration Testing Guide — Business Data View

This document describes the design, execution procedure, and verification suite for running live synchronization tests against an active Tally Prime instance and a PostgreSQL test database in the **Business Data View** codebase.

Source File: [live_sync_test.go](file:///d:/TALLY_PROJECTS/business_data_view/tests/live/live_sync_test.go)

---

## 🏗️ Architecture & Philosophy

The Live Sync Test Suite is designed to perform end-to-end reconciliation between a live running Tally Prime instance (via HTTP on port 9000) and PostgreSQL. Unlike synthetic unit tests, this test suite verifies **100% count fidelity** and **100% financial trial balance reconciliation** against real accounting data.

```
┌─────────────────────────┐                ┌─────────────────────────┐
│   Live Tally Prime      │  TDL XML/HTTP  │   Live Sync Test Suite  │
│  (http://localhost:9000)├───────────────►│ (tests/live/live_sync)  │
└─────────────────────────┘                └────────────┬────────────┘
                                                        │ Raw SQL / pgx
                                                        ▼
                                           ┌─────────────────────────┐
                                           │   PostgreSQL Database   │
                                           │  (Schema: tally/datadev)│
                                           └─────────────────────────┘
```

---

## 🔒 Safety & Pre-Flight Probing Rules

To prevent accidental execution during offline CI passes or unintended database truncation, the test suite enforces strict execution guards:

1. **Build Tag Guard**: The file begins with `//go:build integration` so standard `go test ./...` skips it.
2. **Environment Variable Guard**: The test checks `os.Getenv("RUN_LIVE_TALLY") == "true"`. Without this environment variable, `t.Skip` is invoked immediately.
3. **Self-Probing Engine**:
   - **Tally Probe**: Sends a `GET` request to `http://localhost:9000`. If un-routable or down, logs an `[Abort]` message and invokes `t.Skip`.
   - **PostgreSQL Probe**: Attempts `pgxpool.Ping()` on `TEST_DATABASE_URL` / `DATABASE_URL`. If un-routable, logs an `[Abort]` message and invokes `t.Skip`.

---

## 🧪 Test Scenarios

### Scenario 1: Clean Database Reset & Initial Full Ingestion
- **Goal**: Verify clean schema bootstrap and initial sync pipeline.
- **Workflow**:
  1. Truncates all tables in schema `tally` (`vouchers`, `voucher_lines`, `ledgers`, `groups`, `stock_items`, `godowns`, `sync_cursors`, `sync_runs`, `tombstone_log`).
  2. Queries Tally Prime via `BuildCompanyDiscoveryExport()` to identify the active open company (*Dunder Office Supplies and Services*).
  3. Registers company metadata and API key credentials in PostgreSQL.
  4. Ingests Master Groups, Ledgers, Stock Items, Godowns, and Vouchers directly from Tally Prime.

### Scenario 2: Master & Voucher Count Reconciliation (100% Count Fidelity)
- **Goal**: Ensure zero data loss across all entity types.
- **Workflow**:
  - Direct TDL XML requests query total counts from Tally Prime.
  - Compares counts 1:1 against non-deleted (`NOT is_deleted`) records in PostgreSQL.
- **Benchmark Target**: **100% Count Fidelity** across Groups, Ledgers, Stock Items, Godowns, and Vouchers.

### Scenario 3: Trial Balance Financial Reconciliation (100% Financial Fidelity)
- **Goal**: Verify financial correctness across all ledger balances.
- **Workflow**:
  1. Exports each ledger's closing balance from Tally Prime.
  2. Calculates PostgreSQL Trial Balance per ledger using double-entry arithmetic with `apd.Decimal` (34-digit precision):
     $$\text{Closing Balance} = \text{Opening Balance} + \sum \text{Debits} - \sum \text{Credits}$$
  3. Compares balances ledger-by-ledger with a tolerance threshold of `< 0.01` (zero paisa difference).
  4. **System Ledger Exemption**: Logs and skips `"Profit & Loss A/c"`, as Tally Prime dynamically computes net income on this reserved account rather than storing explicit voucher line postings.
- **Benchmark Target**: **100% Trial Balance match** across all active accounting ledgers.

### Scenario 4: Incremental Sync & Tombstone Sweep
- **Goal**: Verify recovery from data gaps and proper soft deletion tombstoning.
- **Workflow**:
  1. Deletes 3 random vouchers in PostgreSQL to simulate data loss.
  2. Clears cursor watermarks in `tally.sync_cursors`.
  3. Re-runs incremental voucher ingestion and asserts that all deleted vouchers are fully restored without duplicates.
  4. Fetches active voucher GUIDs for the current fiscal year from Tally Prime and calls `store.ReconcileTombstones` to soft-delete deleted vouchers in PostgreSQL (`is_deleted = TRUE`).

---

## 🚀 Execution Guide

### Prerequisites
1. Start Tally Prime on Windows with ODBC/HTTP server enabled on port `9000`. Open a company (e.g., *Dunder Office Supplies and Services*).
2. Ensure PostgreSQL is running on port `5433` (or set `TEST_DATABASE_URL`).

### Running the Live Sync Test Suite

```powershell
# Windows PowerShell
$env:RUN_LIVE_TALLY="true"; go test -v -tags=integration ./tests/live/...
```

### Sample Output Log

```text
=== RUN   TestLiveTally_ComprehensiveSync
    live_sync_test.go:57: [Probe]: Checking live Tally Prime availability at http://localhost:9000...
    live_sync_test.go:64: [Probe]: Checking PostgreSQL database availability at postgres://appuser:Electron167@localhost:5433/datadev...
    live_sync_test.go:77: [Probe]: Both Live Tally Prime and PostgreSQL database are available. Proceeding with sync tests...
=== RUN   TestLiveTally_ComprehensiveSync/Scenario_1_CleanDatabaseResetAndFullSync
    live_sync_test.go:289: [Database]: Truncated all tables in tally schema.
    live_sync_test.go:93: Testing live sync for company "Dunder Office Supplies and Services" (GUID: fec0d51a-9214-4195-b186-044ef8629056)
    live_sync_test.go:106: Successfully ingested 61 vouchers from live Tally.
=== RUN   TestLiveTally_ComprehensiveSync/Scenario_2_CountReconciliationFidelity
    live_sync_test.go:551: [Group Count Reconciliation]: Tally Prime = 28 | PostgreSQL = 28
    live_sync_test.go:551: [Ledger Count Reconciliation]: Tally Prime = 81 | PostgreSQL = 81
    live_sync_test.go:551: [StockItem Count Reconciliation]: Tally Prime = 51 | PostgreSQL = 51
    live_sync_test.go:551: [Godown Count Reconciliation]: Tally Prime = 1 | PostgreSQL = 1
    live_sync_test.go:585: [Voucher Count Reconciliation]: Tally Prime = 61 | PostgreSQL = 61
=== RUN   TestLiveTally_ComprehensiveSync/Scenario_3_TrialBalanceFinancialReconciliation
    live_sync_test.go:128: Reconciling Trial Balance for company "Dunder Office Supplies and Services" between Tally Prime and PostgreSQL...
    live_sync_test.go:143: [System Ledger Skipped]: "Profit & Loss A/c" closing balance 124142.66 is dynamically calculated by Tally.
    live_sync_test.go:166: SUCCESS: Trial Balance 100% matched between Tally Prime and PostgreSQL across 81 ledgers!
=== RUN   TestLiveTally_ComprehensiveSync/Scenario_4_IncrementalSyncAndTombstones
    live_sync_test.go:196: Simulated deletion: reduced vouchers from 61 to 58 in PostgreSQL.
    live_sync_test.go:203: Incremental sync completed. Ingested 61 vouchers.
    live_sync_test.go:210: SUCCESS: Incremental sync restored deleted vouchers to 100% fidelity (61 vouchers).
    live_sync_test.go:242: Tombstone sweep completed: 0 vouchers soft-deleted in PostgreSQL.
--- PASS: TestLiveTally_ComprehensiveSync (0.69s)
PASS
ok  	business_data_view/tests/live	2.320s
```

---

## 🛠️ Common Pitfalls & Troubleshooting

1. **TDL Syntax Error Modal in Tally Prime**:
   - Ensure TDL collection envelopes use standard `<TDLMESSAGE><COLLECTION NAME="...">` syntax rather than `<TDLUSERDEF>`, and static variables use `<SVCURRENTCOMPANY>`.
2. **Invalid XML Character Errors**:
   - Tally Prime streams may contain non-printable control characters (e.g. ASCII `0x04` EOT). Always sanitize response bytes using `tallyxml.NormalizeTallyXML()`.
3. **XML Element vs. Attribute Names**:
   - Tally Prime XML can return name attributes (`NAME,attr`) or tags (`<NAME>`). Helpers in `live_sync_test.go` parse both forms cleanly.
