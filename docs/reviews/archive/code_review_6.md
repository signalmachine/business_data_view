# Comprehensive End-to-End Application Review: Live Tally Prime Readiness Audit

**Date:** July 30, 2026  
**Status:** Audit Completed — Action Required Prior to Live Production Deployment  
**Scope:** Live Tally Prime XML Collection Parsing, Ingestion Pipeline, PostgreSQL RLS & Transaction Safety, `apd/v3` Paisa-Precision Arithmetic, Concurrency, and Observability Telemetry.

---

## Executive Summary

A complete, end-to-end architectural and code audit of the application was performed to verify system readiness prior to connecting and synchronizing against a live Tally Prime instance. 

While the test suite passes cleanly (`go test ./...` and `go test -tags=integration ./...`), five critical issues were discovered that will cause data loss, silent empty query results, reporting inaccuracies, or rule violations when deployed against live Tally Prime accounting data:

1. **Live Tally XML Voucher Cancellation & Optional Status Handling (CRITICAL)**: Cancelled and Optional vouchers in Tally are not decoded as cancelled/optional, leading to double-entry validation rejection in the ingestion pipeline and leaving old cancelled vouchers active in PostgreSQL.
2. **Tally Company Discovery XML Tag Mismatch (CRITICAL)**: The connector uses `xml:"PARTYGSTIN"` for company discovery XML payloads instead of Tally's native `<GSTIENNO>` tag, causing Company GSTIN and derived PAN metadata to be empty.
3. **Missing Row-Level Security (RLS) Session Context in Read-Only Reporting Handlers (CRITICAL)**: `DashboardOverview`, `GetLedgers`, and `GetVouchers` execute direct SQL queries against `pgxpool.Pool` without wrapping execution in `store.WithTenantTx`, violating Workspace Rule #1 and causing PostgreSQL RLS policies to silently return 0 rows.
4. **`apd/v3` Condition Flags & Parse Error Truncation (HIGH)**: Report handlers discard `apd` condition flags and parse errors with `_, _, _ = salesDec.SetString(salesStr)`, violating Workspace Rule #5.
5. **Sync Run Telemetry Loss on Transaction Rollback (MEDIUM-HIGH)**: Ingestion error handling in `PostVouchers` rolls back the `tally.sync_runs` table entry along with data transactions, leaving orphaned `'running'` runs in observability dashboards, violating Workspace Rule #8.

---

## Detailed Findings & Technical Root Causes

### 1. Live Tally XML Voucher Cancellation & Optional Status Handling (CRITICAL)

#### Location
- [`internal/tallyxml/parser.go`](file:///d:/TALLY_PROJECTS/business_data_view/internal/tallyxml/parser.go#L16-L26)
- [`internal/handler/ingestion.go`](file:///d:/TALLY_PROJECTS/business_data_view/internal/handler/ingestion.go#L84-L91)
- [`internal/store/balance.go`](file:///d:/TALLY_PROJECTS/business_data_view/internal/store/balance.go#L13-L15)

#### Root Cause
In `internal/tallyxml/parser.go`, the `TallyVoucherXML` struct definition omits XML tags for `<ISCANCELLED>` and `<ISOPTIONAL>`:
```go
type TallyVoucherXML struct {
	GUID          string                `xml:"GUID"`
	VoucherNumber string                `xml:"VOUCHERNUMBER"`
	VoucherType   string                `xml:"VOUCHERTYPENAME"`
	Date          string                `xml:"DATE"`
	AlterID       int64                 `xml:"ALTERID"`
	PartyName     string                `xml:"PARTYLEDGERNAME"`
	Narration     string                `xml:"NARRATION"`
	LedgerEntries []TallyLedgerEntryXML `xml:"ALLLEDGERENTRIES.LIST"`
	InvEntries    []TallyInventoryXML   `xml:"ALLINVENTORYENTRIES.LIST"`
}
```
When `StreamParseVouchers` runs on Tally XML stream, it populates `wireEntry.IsCancelled` and `wireEntry.IsOptional` as `false` by default.

When a user cancels a voucher in live Tally Prime:
1. Tally exports `<ISCANCELLED>Yes</ISCANCELLED>` and provides 0 ledger entries inside `<ALLLEDGERENTRIES.LIST>`.
2. `StreamParseVouchers` outputs a `VoucherEntry` with 0 lines and `IsCancelled = false`.
3. In `PostVouchers` (`internal/handler/ingestion.go`), the handler executes `store.ValidateDoubleEntry(v.Lines)`.
4. `ValidateDoubleEntry` (`internal/store/balance.go`) checks `if len(entries) < 2` and fails with error `"voucher must contain at least two ledger lines for double-entry validation"`.
5. The voucher is appended to `rejected` array with reason `"double-entry imbalance"`, skipping database update.

#### Impact
A voucher cancelled in live Tally Prime will be rejected during sync ingestion and will **never be updated to `is_cancelled = true`** in PostgreSQL. The historical active voucher row remains active in PostgreSQL, corrupting Trial Balance, P&L, and Balance Sheet calculations.

#### Required Remediation
1. Add XML tags to `TallyVoucherXML` in `internal/tallyxml/parser.go`:
   ```go
   IsCancelled string `xml:"ISCANCELLED"`
   IsOptional  string `xml:"ISOPTIONAL"`
   ```
2. In `StreamParseVouchers`, set `IsCancelled: parseBoolDeemed(v.IsCancelled)` and `IsOptional: parseBoolDeemed(v.IsOptional)`.
3. In `internal/handler/ingestion.go` (`PostVouchers`), bypass `store.ValidateDoubleEntry` when `v.IsCancelled` is `true`.

---

### 2. Tally Company Discovery XML Tag Mismatch (CRITICAL)

#### Location
- [`cmd/tally_connector/main.go`](file:///d:/TALLY_PROJECTS/business_data_view/cmd/tally_connector/main.go#L313-L325)
- [`internal/tallyxml/company.go`](file:///d:/TALLY_PROJECTS/business_data_view/internal/tallyxml/company.go#L51-L86)

#### Root Cause
In `cmd/tally_connector/main.go`, function `syncCompanies` decodes Tally Prime company discovery XML using a custom struct with `xml:"PARTYGSTIN"` for company GSTIN:
```go
var cEnv struct {
    Companies []struct {
        Name          string `xml:"NAME"`
        GUID          string `xml:"GUID"`
        CompanyNumber string `xml:"COMPANYNUMBER"`
        GSTIN         string `xml:"PARTYGSTIN"`
        PAN           string `xml:"INCOMETAXNUMBER"`
    } `xml:"BODY>DATA>COLLECTION>COMPANY"`
}
```
In Tally Prime XML, Company collection native field for GSTIN is `<GSTIENNO>` (`PARTYGSTIN` is used on Ledger collections). Because of this tag mismatch, `c.GSTIN` is decoded as `""` (empty string), and the PAN derived from GSTIN is also empty.

#### Impact
Company metadata registered in `tally.companies` during live discovery will lack GSTIN and PAN, breaking multi-tenant compliance and GST mismatch audit rules.

#### Required Remediation
Refactor `syncCompanies` in `cmd/tally_connector/main.go` to invoke `tallyxml.ParseCompanyDiscovery(body)` from `internal/tallyxml/company.go`, which correctly uses `xml:"GSTIENNO"` and derives PAN automatically.

---

### 3. RLS Session Context Omission in Reporting Handlers (CRITICAL)

#### Location
- [`internal/handler/reports.go`](file:///d:/TALLY_PROJECTS/business_data_view/internal/handler/reports.go#L237-L280,L340-L352,L417-L423)

#### Root Cause
In `internal/handler/reports.go`:
- `DashboardOverview` (lines 237–280) queries `reports.trial_balance`, `reports.pnl`, `analytics.*`, and `tally.vouchers` directly on `pool` (`pool.QueryRow`, `pool.Query`).
- `GetLedgers` (lines 340–352) queries `tally.ledgers` directly on `pool`.
- `GetVouchers` (lines 417–423) queries `tally.vouchers` directly on `pool`.

None of these handlers execute inside `store.WithTenantTx`.

#### Rule Violation
**AGENTS.md Rule #1 (Read-Only Query Pool Execution — RLS-Protected Tables):**
> "Read-only handlers that query RLS-protected schema tables (`reports.*`, `analytics.*`, `tally.vouchers`, `tally.ledgers`, `tally.groups`, `tally.stock_items`) MUST use `store.WithTenantTx` to set the `app.company_id` session variable required by PostgreSQL RLS policies. Querying these tables directly against the pool without the session variable causes RLS to silently filter all rows and return empty results."

#### Impact
When PostgreSQL Row-Level Security policies are active, queries executed without setting the `app.company_id` session variable return **0 rows**. Dashboard metrics, ledger lists, and voucher views appear empty to authenticated users.

#### Required Remediation
Wrap all read queries targeting RLS-protected tables inside `store.WithTenantTx(r.Context(), pool, companyID, func(tx pgx.Tx) error { ... })`.

---

### 4. `apd/v3` Condition Flags Discarded in Report Handlers (HIGH)

#### Location
- [`internal/handler/reports.go`](file:///d:/TALLY_PROJECTS/business_data_view/internal/handler/reports.go#L242,L249,L284,L371,L442)

#### Root Cause
In `internal/handler/reports.go`, multiple calls to `SetString` discard condition flags and parse errors:
- Line 242: `_, _, _ = salesDec.SetString(salesStr)`
- Line 249: `_, _, _ = netDec.SetString(netStr)`
- Line 284: `_, _, _ = amtDec.SetString(amtStr)`
- Line 371: `_, _, _ = opDec.SetString(opStr)`
- Line 442: `_, _, _ = amtDec.SetString(amtStr)`

Note that `(*apd.Decimal).SetString` in `apd/v3` returns `(Condition, error)` (2 return values).

#### Rule Violation
**AGENTS.md Rule #5 (Paisa-Precision Arithmetic):**
> "Both `apd.NewFromString` and `(*apd.Decimal).SetString` return condition flags that encode significant numeric events — `Inexact`, `Overflow`, `Underflow`, `NaN`, `InvalidOperation`. These MUST be inspected and treated as errors in all contexts where `apd` is used... Discarding them with `_` is prohibited."

#### Impact
Numeric conversion failures or overflow conditions will be ignored, resulting in corrupted numbers or silent zero values on financial dashboards.

#### Required Remediation
Check `cond` and `err` for all `SetString` calls:
```go
cond, err := dec.SetString(strVal)
if err != nil || cond.Any() {
    log.Printf("[APD Parse Error]: invalid decimal string %q (cond: %v): %v", strVal, cond, err)
    http.Error(w, "Internal server error", http.StatusInternalServerError)
    return
}
```

---

### 5. Sync Run Telemetry Rollback Handling (MEDIUM-HIGH)

#### Location
- [`internal/handler/ingestion.go`](file:///d:/TALLY_PROJECTS/business_data_view/internal/handler/ingestion.go#L58-L155)

#### Root Cause
In `PostVouchers` (`internal/handler/ingestion.go`), `INSERT INTO tally.sync_runs` is executed inside `tx` (the tenant data transaction). If `spTx.Begin` fails, or if `store.SetCursor` fails, or if `tx.Commit` fails, the transaction rolls back via `defer tx.Rollback(ctx)`. Rolling back `tx` deletes the `sync_runs` record created during that transaction.

#### Rule Violation
**AGENTS.md Rule #8 (Observability & Sync Run Telemetry):**
> "Failure Update Must Survive Transaction Rollback: Insert the sync run record outside `WithTenantTx` via a direct pool-level query. On `WithTenantTx` error (which rolls back the data transaction), issue `UPDATE sync_runs SET status='failed'` via `pool.Exec` directly — outside the rolled-back closure. Any failure update written inside a `WithTenantTx` closure is silently rolled back with the data transaction."

#### Impact
Leaves orphaned `'running'` sync runs in observability tables when ingestion errors occur.

#### Required Remediation
Insert `tally.sync_runs` outside `tx` using pool-level `pool.QueryRow`, and issue status updates (`'committed'` or `'failed'`) via `pool.Exec` directly outside data transactions.

---

## Action Plan Before Live Tally Deployment

| Step | Component | Target File | Description | Priority |
| :--- | :--- | :--- | :--- | :--- |
| **1** | Live XML Parser | [`internal/tallyxml/parser.go`](file:///d:/TALLY_PROJECTS/business_data_view/internal/tallyxml/parser.go) | Add `ISCANCELLED` and `ISOPTIONAL` tags to `TallyVoucherXML` and set on `VoucherEntry`. | **CRITICAL** |
| **2** | Ingestion Handler | [`internal/handler/ingestion.go`](file:///d:/TALLY_PROJECTS/business_data_view/internal/handler/ingestion.go) | Skip double-entry check for cancelled vouchers; handle `sync_runs` failure telemetry outside tx. | **CRITICAL** |
| **3** | Connector Discovery | [`cmd/tally_connector/main.go`](file:///d:/TALLY_PROJECTS/business_data_view/cmd/tally_connector/main.go) | Use `tallyxml.ParseCompanyDiscovery` for company discovery to map `<GSTIENNO>`. | **CRITICAL** |
| **4** | RLS Queries | [`internal/handler/reports.go`](file:///d:/TALLY_PROJECTS/business_data_view/internal/handler/reports.go) | Wrap `DashboardOverview`, `GetLedgers`, and `GetVouchers` queries in `store.WithTenantTx`. | **CRITICAL** |
| **5** | APD Checking | [`internal/handler/reports.go`](file:///d:/TALLY_PROJECTS/business_data_view/internal/handler/reports.go) | Check `cond.Any()` and `err` on all `SetString` calls in reports handler. | **HIGH** |

---

## Verification Plan

Once the remediation steps are implemented, verify using:
1. `go test -count=1 ./...` (Unit tests)
2. `go test -tags=integration -count=1 ./...` (Integration tests)
3. Execute `tests/live/live_sync_test.go` with mock/live Tally Prime endpoint.
