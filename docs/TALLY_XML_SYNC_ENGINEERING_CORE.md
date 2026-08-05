# Tally Data XML Sync Engineering Core — Master Technical Reference

This document serves as the authoritative, end-to-end technical reference for **Tally Prime Data XML Sync Engineering**. It synthesizes proven code implementations, TDL query templates, XML parsing hygiene rules, watermark mechanics, tombstone deletion algorithms, and architectural guidelines verified directly from source code implementation files across `tally_data_xml`, `tally_app_xml`, and `business_data_view`.

> [!NOTE]
> **Architectural Lineage & Evolution Note**:
> This guide is grounded in the foundational Tally XML integration patterns, TDL specifications, and parsing rules established in earlier Tally applications ([tally_data_xml](file:///d:/TALLY_PROJECTS/tally_data_xml) and [tally_app_xml](file:///d:/TALLY_PROJECTS/tally_app_xml)).
> 
> **`business_data_view`** is an improved application built around a different architecture (Cloud Core Server + stateless Desktop Courier + central PostgreSQL database). As development continues on `business_data_view`, internal application details, storage structures, or wire API patterns in `business_data_view` may diverge from or improve upon the historical embedded-database patterns in earlier tools. This document provides the core reference for Tally XML integration fundamentals to guide current and future engineering decisions.

---

## 1. Source Code Verification Index

All patterns in this document are verified against concrete Go implementation files in the monorepo:

| Repository / Module | Code File Path | Implementation Focus |
| :--- | :--- | :--- |
| `tally_app_xml` | [common.go](file:///d:/TALLY_PROJECTS/tally_app_xml/internal/tallyxml/common.go) | `NormalizeTallyXML`, `CheckTallyError`, Date helpers |
| `tally_app_xml` | [company.go](file:///d:/TALLY_PROJECTS/tally_app_xml/internal/tallyxml/company.go) | Company Discovery & `<NATIVEMETHOD>` Tags |
| `tally_app_xml` | [company_master.go](file:///d:/TALLY_PROJECTS/tally_app_xml/internal/tallyxml/company_master.go) | `GSTIENNO` Export & PAN Derivation |
| `tally_app_xml` | [amount.go](file:///d:/TALLY_PROJECTS/tally_app_xml/internal/tallyxml/amount.go) | `ParseTallyAmount`, `ParseTallyOpeningOrClosingBalance`, `DeriveSide` |
| `tally_app_xml` | [voucher_coll.go](file:///d:/TALLY_PROJECTS/tally_app_xml/internal/tallyxml/voucher_coll.go) | TDL Builders & XML Parsers for Vouchers & Bill Allocations |
| `tally_app_xml` | [master.go](file:///d:/TALLY_PROJECTS/tally_app_xml/internal/tallyxml/master.go) | TDL Builders & Parsers for Groups and Ledgers |
| `tally_app_xml` | [sync.go](file:///d:/TALLY_PROJECTS/tally_app_xml/internal/sync/sync.go) | File locking, Company discovery, Master-first sync rule |
| `tally_app_xml` | [duckdb.go](file:///d:/TALLY_PROJECTS/tally_app_xml/internal/duckdb/duckdb.go) | Schema, Fallback UUID v5, Stock-in-Hand Virtual Ledger View |
| `tally_data_xml` | [voucher_coll.go](file:///d:/TALLY_PROJECTS/tally_data_xml/internal/tallyxml/voucher_coll.go) | Multi-list Ledger Entry Aggregation (`ALLLEDGERENTRIES`, `INVENTORYENTRIES`) |
| `tally_data_xml` | [trialbalance.go](file:///d:/TALLY_PROJECTS/tally_data_xml/internal/tallyxml/trialbalance.go) | Authoritative Ground-Truth Trial Balance Reconciliation Export |
| `business_data_view` | [parser.go](file:///d:/TALLY_PROJECTS/business_data_view/internal/tallyxml/parser.go) | Multi-list Streaming XML Tokenizer (`StreamParseVouchers`, `BuildTDLEnvelope`) |
| `business_data_view` | [main.go](file:///d:/TALLY_PROJECTS/business_data_view/cmd/tally_connector/main.go) | Windows Daemon, Cloud Watermark Polling, Exponential Backoff |
| `business_data_view` | [voucher.go](file:///d:/TALLY_PROJECTS/business_data_view/internal/store/voucher.go) | PostgreSQL pgx/v5 Upserts & Alteration Auditing |
| `business_data_view` | [live_sync_test.go](file:///d:/TALLY_PROJECTS/business_data_view/tests/live/live_sync_test.go) | End-to-End Live Tally Prime Reconciliation Suite (100% Count & Trial Balance Fidelity) |

---

## 2. Tally Prime HTTP XML Gateway & Protocol Fundamentals

Tally Prime features an embedded HTTP server that accepts raw XML payloads via HTTP `POST` requests and executes **Tally Definition Language (TDL)** collection and report exports.

### 2.1 Connectivity & Configuration
- **Default Port**: `http://localhost:9000`
- **Tally Settings**: Enable ODBC/HTTP server in Tally Prime (*F1: Help → Settings → Connectivity → Client/Server configuration → Enable ODBC/HTTP: Yes, Port: 9000*).
- **HTTP Transport**: Standard HTTP `POST` with `Content-Type: text/xml`.

### 2.2 XML Request Envelope Format
Every request sent to Tally Prime must be wrapped in an `<ENVELOPE>` containing request headers and TDL description definitions:

```xml
<ENVELOPE>
    <HEADER>
        <VERSION>1</VERSION>
        <TALLYREQUEST>Export Data</TALLYREQUEST>
        <TYPE>Collection</TYPE>
        <ID>CustomCollectionName</ID>
    </HEADER>
    <BODY>
        <DESC>
            <STATICVARIABLES>
                <SVCOMPANYNAME>Your Target Company Name</SVCOMPANYNAME>
                <SVEXPORTFORMAT>$$SysName:XML</SVEXPORTFORMAT>
            </STATICVARIABLES>
            <TDL>
                <TDLUSERDEF Type="Collection" Name="CustomCollectionName">
                    <!-- TDL Collection Specification -->
                </TDLUSERDEF>
            </TDL>
        </DESC>
    </BODY>
</ENVELOPE>
```

### 2.3 Gateway Error Handling (`CheckTallyError`)
Tally Prime XML gateway errors do not always manifest as HTTP 4xx/5xx status codes. Tally routinely returns `HTTP 200 OK` containing an error XML body.

**Error Body Pattern**:
```xml
<ENVELOPE>
    <HEADER>
        <STATUS>0</STATUS>
    </HEADER>
    <BODY>
        <LINE>CANNOT ACCESS COMPANY 'Demo Company'</LINE>
        <ERROR>Company is not open in Tally Prime</ERROR>
    </BODY>
</ENVELOPE>
```

**Mandatory Code Pattern** (see [common.go](file:///d:/TALLY_PROJECTS/tally_app_xml/internal/tallyxml/common.go#L118-L145)):
Before unmarshaling XML elements, applications MUST inspect `<HEADER><STATUS>` (error if `"0"`) as well as `<BODY><LINE>` and `<BODY><ERROR>`.

---

## 3. TDL Query Engineering & Collection Specs

### 3.1 Company Auto-Discovery Request (`<NATIVEMETHOD>`)
When querying built-in Tally system collections like `Company` or `List of Companies`, Tally Prime requires `<NATIVEMETHOD>` tags instead of user-defined `<FETCH>` tags (see [company.go](file:///d:/TALLY_PROJECTS/tally_app_xml/internal/tallyxml/company.go#L16-L35)):

```xml
<ENVELOPE>
    <HEADER>
        <VERSION>1</VERSION>
        <TALLYREQUEST>Export</TALLYREQUEST>
        <TYPE>Collection</TYPE>
        <ID>List of Companies</ID>
    </HEADER>
    <BODY>
        <DESC>
            <STATICVARIABLES>
                <SVIsSimpleCompany>No</SVIsSimpleCompany>
            </STATICVARIABLES>
            <TDL>
                <TDLMESSAGE>
                    <COLLECTION NAME="List of Companies">
                        <TYPE>Company</TYPE>
                        <NATIVEMETHOD>Name</NATIVEMETHOD>
                        <NATIVEMETHOD>GUID</NATIVEMETHOD>
                        <NATIVEMETHOD>CompanyNumber</NATIVEMETHOD>
                    </COLLECTION>
                </TDLMESSAGE>
            </TDL>
        </DESC>
    </BODY>
</ENVELOPE>
```

### 3.2 Company GSTIN & PAN Export (`GSTIENNO`)
To export company GSTIN properties from Tally Prime, query the `Company` collection using the exact TDL tag **`GSTIENNO`** (see [company_master.go](file:///d:/TALLY_PROJECTS/tally_app_xml/internal/tallyxml/company_master.go#L11-L31)):

```xml
<COLLECTION NAME="CustomCompanyCollection">
    <TYPE>Company</TYPE>
    <FETCH>GSTIENNO</FETCH>
</COLLECTION>
```
- **PAN Derivation Rule**: India Tax PAN numbers are characters 3 to 12 (0-indexed slice `[2:12]`) of the 15-character GSTIN string.

### 3.3 Incremental Voucher Collection Request (Content-Fetch)
To incrementally fetch new or updated vouchers modified after a known `AlterID` watermark, construct a TDL collection with an `IncrementalFilter`:

```xml
<ENVELOPE>
    <HEADER>
        <VERSION>1</VERSION>
        <TALLYREQUEST>Export Data</TALLYREQUEST>
        <TYPE>Collection</TYPE>
        <ID>CustomIncrementalVouchers</ID>
    </HEADER>
    <BODY>
        <DESC>
            <STATICVARIABLES>
                <SVCOMPANYNAME>Demo Company</SVCOMPANYNAME>
            </STATICVARIABLES>
            <TDL>
                <TDLUSERDEF Type="Collection" Name="CustomIncrementalVouchers">
                    <TYPE>Voucher</TYPE>
                    <FILTER>IncrementalFilter</FILTER>
                </TDLUSERDEF>
                <TDLUSERDEF Type="System" Name="Formula">
                    <Name>IncrementalFilter</Name>
                    <Formula>$$Value:AlterID &gt; 10450</Formula>
                </TDLUSERDEF>
            </TDL>
        </DESC>
    </BODY>
</ENVELOPE>
```

### 3.4 Comprehensive Field Fetch List
To ensure full accounting integrity, the TDL query must explicitly fetch top-level header fields as well as nested collection fields:

| Field Group | TDL FETCH Tags |
| :--- | :--- |
| **Voucher Header** | `Guid`, `AlterID`, `MasterID`, `VoucherNumber`, `VoucherTypeName`, `Date`, `PartyLedgerName`, `Amount`, `IsOptional`, `IsCancelled`, `Narration` |
| **Ledger Lines** | `AllLedgerEntries.LedgerName`, `AllLedgerEntries.LedgerGuid`, `AllLedgerEntries.Amount`, `AllLedgerEntries.IsDeemedPositive`, `AllLedgerEntries.Narration` |
| **Bill Allocations** | `AllLedgerEntries.BillAllocations.Name`, `AllLedgerEntries.BillAllocations.BillType`, `AllLedgerEntries.BillAllocations.Amount`, `AllLedgerEntries.BillAllocations.BillCreditPeriod` |
| **Cost Centers** | `AllLedgerEntries.CategoryAllocations.CostCentreAllocations.Name`, `AllLedgerEntries.CategoryAllocations.CostCentreAllocations.Amount` |
| **Inventory Lines** | `AllInventoryEntries.StockItemName`, `AllInventoryEntries.BilledQty`, `AllInventoryEntries.Rate`, `AllInventoryEntries.Amount`, `AllInventoryEntries.AccountingAllocations.*` |
| **Stock Item Master** | `Name`, `Parent`, `BaseUnits`, `Guid`, `MasterID`, `AlterID`, `OpeningBalance`, `OpeningValue`, `ClosingBalance`, `ClosingValue` |

### 3.5 Key-Existence Request (For Tombstone / Deletion Checks)
To detect vouchers deleted in Tally Prime, request a lightweight list of active keys (`GUID`, `MasterID`, `AlterID`) within a sliding date range (e.g. last 30 days):

```xml
<ENVELOPE>
    <HEADER>
        <VERSION>1</VERSION>
        <TALLYREQUEST>Export</TALLYREQUEST>
        <TYPE>Collection</TYPE>
        <ID>VoucherKeysCollection</ID>
    </HEADER>
    <BODY>
        <DESC>
            <STATICVARIABLES>
                <SVCURRENTCOMPANY>Demo Company</SVCURRENTCOMPANY>
                <SVEXPORTFORMAT>$$SysName:XML</SVEXPORTFORMAT>
                <SVFROMDATE TYPE="Date">20260301</SVFROMDATE>
                <SVTODATE TYPE="Date">20260331</SVTODATE>
            </STATICVARIABLES>
            <TDL>
                <TDLMESSAGE>
                    <COLLECTION NAME="VoucherKeysCollection">
                        <TYPE>Voucher</TYPE>
                        <FETCH>Guid, MasterID, AlterID, Date</FETCH>
                    </COLLECTION>
                </TDLMESSAGE>
            </TDL>
        </DESC>
    </BODY>
</ENVELOPE>
```

### 3.6 Authoritative Ground-Truth Trial Balance Export
To audit and reconcile calculated database balances against ground-truth Tally Trial Balances (see [trialbalance.go](file:///d:/TALLY_PROJECTS/tally_data_xml/internal/tallyxml/trialbalance.go#L22-L55)):

```xml
<ENVELOPE>
    <HEADER>
        <VERSION>1</VERSION>
        <TALLYREQUEST>Export</TALLYREQUEST>
        <TYPE>Collection</TYPE>
        <ID>Ledger</ID>
    </HEADER>
    <BODY>
        <DESC>
            <STATICVARIABLES>
                <SVCURRENTCOMPANY>Demo Company</SVCURRENTCOMPANY>
                <SVEXPORTFORMAT>$$SysName:XML</SVEXPORTFORMAT>
                <SVFROMDATE TYPE="Date">20250401</SVFROMDATE>
                <SVTODATE TYPE="Date">20260331</SVTODATE>
            </STATICVARIABLES>
            <FETCHLIST>
                <FETCH>Name</FETCH>
                <FETCH>OpeningBalance</FETCH>
                <FETCH>ClosingBalance</FETCH>
            </FETCHLIST>
        </DESC>
    </BODY>
</ENVELOPE>
```

---

## 4. Data Parsing, Hygiene & Accounting Conventions

### 4.1 Control Character XML Sanitization (`NormalizeTallyXML`)
Tally Prime occasionally outputs unescaped control character entities (such as `&#0;` through `&#31;` or raw ASCII bytes `< 0x20`) which break standard Go `encoding/xml` parsers.

**Code Routine** (see [common.go](file:///d:/TALLY_PROJECTS/tally_app_xml/internal/tallyxml/common.go#L27-L42)):
```go
var ctrlEntityRegex = regexp.MustCompile(`&#(?:[0-9]|[12][0-9]|3[01]|[xX]0*[0-9a-fA-F]|[xX]0*1[0-9a-fA-F]);`)

func NormalizeTallyXML(body []byte) []byte {
    s := string(body)
    s = ctrlEntityRegex.ReplaceAllString(s, "")
    return []byte(strings.Map(func(r rune) rune {
        switch r {
        case '\t', '\n', '\r':
            return r
        }
        if r < 0x20 {
            return -1
        }
        return r
    }, s))
}
```

### 4.2 Multi-List Ledger Entry Aggregation Rule
In Tally Prime XML responses, ledger line entries can appear under four distinct XML element lists depending on voucher type and inventory configuration:
1. `ALLLEDGERENTRIES.LIST` (Standard collection for financial vouchers)
2. `LEDGERENTRIES.LIST` (Legacy / alternate element tag for specific voucher types)
3. `ALLINVENTORYENTRIES.LIST > ACCOUNTINGALLOCATIONS.LIST` (Ledger postings attached to inventory lines)
4. `INVENTORYENTRIES.LIST > ACCOUNTINGALLOCATIONS.LIST` (Alternate inventory accounting allocations)

**Code Rule** (see [voucher_coll.go](file:///d:/TALLY_PROJECTS/tally_data_xml/internal/tallyxml/voucher_coll.go#L233-L242)):
The XML parser MUST aggregate all four element lists to capture 100% of double-entry ledger line postings:

```go
var rawLines []ledgerEntryXML
rawLines = append(rawLines, item.AllLedgerEntries...)
rawLines = append(rawLines, item.LedgerEntries...)
for _, inv := range item.InventoryEntries {
    rawLines = append(rawLines, inv.AccountingAllocations...)
}
for _, inv := range item.InventoryEntriesAlt {
    rawLines = append(rawLines, inv.AccountingAllocations...)
}
```

### 4.3 Opening / Closing Balance Sign Inversion Rule
Tally XML reports opening balances using a convention opposite to standard SQL database models:

| Tally XML Raw Input | Meaning in Tally | Standard Accounting SQL Representation |
| :--- | :--- | :--- |
| `<OPENINGBALANCE>-9040.00</OPENINGBALANCE>` or suffix `Dr` | **Debit (Dr)** Balance | **Positive Decimal** (`+9040.00`) |
| `<OPENINGBALANCE>75330.00</OPENINGBALANCE>` or suffix `Cr` | **Credit (Cr)** Balance | **Negative Decimal** (`-75330.00`) |

**Code Implementation** (see [amount.go](file:///d:/TALLY_PROJECTS/tally_app_xml/internal/tallyxml/amount.go#L188-L226)):
```go
func ParseTallyOpeningOrClosingBalance(raw string) (apd.Decimal, error) {
    raw = strings.TrimSpace(raw)
    isDebit := false
    if strings.HasPrefix(raw, "-") || strings.HasSuffix(raw, "Dr") || strings.HasSuffix(raw, "dr") {
        isDebit = true
    }
    // Parse numeric magnitude
    d, _, err := apd.NewFromString(stripped)
    d.Abs(d)
    if !isDebit {
        d.Neg(d) // Credit balances stored as negative values
    }
    return *d, nil
}
```

### 4.4 Date Normalization & Indian Fiscal Year Derivation
1. **Input Normalization**: Convert Tally's `YYYYMMDD` format (e.g. `"20260415"`) to ISO `YYYY-MM-DD` (`"2026-04-15"`).
2. **Indian Fiscal Year Rule**: Indian financial year runs from April 1 to March 31.
   - If month $\ge$ April: $\text{FY} = \text{Year} + 1$ (e.g., April 2026 $\rightarrow$ `FY2027`).
   - If month $<$ April: $\text{FY} = \text{Year}$ (e.g., March 2026 $\rightarrow$ `FY2026`).

```go
func DeriveIndiaFiscalYear(isoDate string) (string, error) {
    t, err := time.Parse("2006-01-02", isoDate)
    if err != nil {
        return "", err
    }
    year := t.Year()
    if t.Month() >= time.April {
        return fmt.Sprintf("FY%d", year+1), nil
    }
    return fmt.Sprintf("FY%d", year), nil
}
```

### 4.5 Deterministic Fallback UUID v5 Generation
When Tally returns an empty or missing `<GUID>` element, generate a deterministic UUID v5 using the company GUID and Tally `MasterID` (see [duckdb.go](file:///d:/TALLY_PROJECTS/tally_app_xml/internal/duckdb/duckdb.go#L35-L38)):

```go
var fallbackNamespace = uuid.MustParse("7a6fb36b-e3eb-46b0-9856-78e235a96db4")

func GenerateFallbackGUID(companyGUID, masterID string) string {
    ns := uuid.NewSHA1(fallbackNamespace, []byte(companyGUID))
    return uuid.NewSHA1(ns, []byte(masterID)).String()
}
```

---

## 5. Sync Engine Execution Rules & Watermarking

### 5.1 Synchronization Execution Order (Rule)
To maintain referential integrity in relational storage, the sync engine MUST execute sync in the following order:

$$\text{Company Discovery} \longrightarrow \text{Group Masters} \longrightarrow \text{Ledger Masters} \longrightarrow \text{Stock Item Masters} \longrightarrow \text{Transaction Vouchers}$$

1. **Company Discovery**: Poll Tally for open companies using `<NATIVEMETHOD>`, auto-discover company GUID, name, number, GSTIN (`GSTIENNO`), and PAN (see [ReconcileCompanies](file:///d:/TALLY_PROJECTS/tally_app_xml/internal/sync/sync.go#L117-L222)).
2. **Per-Company File Locking**: Acquire file lock (`tally_<company_id>.lock`) before opening DuckDB/SQLite storage to prevent multi-process write corruption.
3. **Master Sync First**: Sync `Groups`, `Ledgers`, and `Stock Items` before syncing vouchers (see [syncMasters](file:///d:/TALLY_PROJECTS/tally_app_xml/internal/sync/sync.go#L331-L350)).

### 5.2 Two-Request Sync Algorithm (Content + Key Existence)
To achieve complete sync including deletions without full re-downloads:

```
Step 1: Content Fetch (AlterID > Watermark) ──► Upsert new/updated records
Step 2: Key Existence (30-day Window)      ──► List active GUIDs in Tally
Step 3: Run Plausibility Safety Guard      ──► Validate Key Count Drop < 50%
Step 4: Tombstone Deletion Sweep            ──► Mark un-seen DB records as is_deleted=true
```

### 5.3 Plausibility & Empty-Response Safety Guard
To prevent catastrophic deletion of historical records caused by temporary connection timeouts, un-loaded companies, or empty API responses:

```go
func CheckKeyCountPlausible(prevCount, newCount int64) error {
    if prevCount == 0 {
        return nil // First sync run
    }
    if newCount == 0 {
        return fmt.Errorf("key fetch returned zero keys against prior count %d — refusing deletion sweep", prevCount)
    }
    dropRatio := float64(prevCount-newCount) / float64(prevCount)
    if dropRatio > 0.50 {
        return fmt.Errorf("key count dropped %.0f%% (%d -> %d) — refusing tombstone sweep", dropRatio*100, prevCount, newCount)
    }
    return nil
}
```

### 5.4 Virtual Stock-in-Hand & Trial Balance Calculation
- **Stock-in-Hand Virtual Ledger View** (see [ledgers_all](file:///d:/TALLY_PROJECTS/tally_app_xml/internal/duckdb/duckdb.go#L159-L177)):
  In Tally Prime, the opening balance for "Stock-in-Hand" is dynamically calculated as the sum of opening values across all active stock items:
  $$\text{Stock-in-Hand Opening Balance} = \sum \text{stock\_items.opening\_value}$$
- **Closing Balance Formula** (see [trial_balance](file:///d:/TALLY_PROJECTS/tally_app_xml/internal/duckdb/duckdb.go#L180-L200)):
  $$\text{Closing Balance} = \text{Opening Balance} + \sum(\text{Debits}) - \sum(\text{Credits})$$
  *(Note: Cancelled vouchers (`is_cancelled = true`) and deleted vouchers (`is_deleted = true`) are strictly excluded from trial balance calculations).*

---

## 6. Architectural Implementation in `business_data_view`

In `business_data_view`, the Tally sync pattern is implemented using a **Cloud Monorepo Architecture**:

```
┌────────────────────────────────────────────────────────────────────────┐
│                        BUSINESS_DATA_VIEW MONOREPO                     │
│                                                                        │
│   ┌─────────────────────────┐            ┌─────────────────────────┐   │
│   │  cmd/tally_connector/   │            │      cmd/server/        │   │
│   │    (Tally Connector)    │            │     (Cloud Core API)    │   │
│   └────────────┬────────────┘            └────────────┬────────────┘   │
│                │                                      │                │
│                │            ┌────────────────────┐    │                │
│                └───────────>│ internal/tallywire/│<───┘                │
│                             │ (Shared JSON API)  │                     │
│                             └────────────────────┘                     │
└────────────────────────────────────────────────────────────────────────┘
                                     │
                    Builds into      │     Builds into
                    binaries         │
          ┌──────────────────────────┴──────────────────────────┐
          ▼                                                     ▼
┌─────────────────────┐                             ┌─────────────────────┐
│ tally_connector.exe │                             │     server.exe      │
│ (Desktop Courier)   │                             │  (Cloud Core App)   │
└──────────┬──────────┘                             └──────────┬──────────┘
           │                                                   │
  Runs on local Windows PC                             Runs on Server/Docker
  Talks to Tally XML/HTTP (:9000)                     API Auth, DB Writes,
  Sends JSON over HTTPS (:8080)                       Postgres pgx/v5, Svelte UI
```

### 6.1 Monorepo Packages
- **`cmd/tally_connector`**: Stateless Windows daemon courier binary (see [main.go](file:///d:/TALLY_PROJECTS/business_data_view/cmd/tally_connector/main.go)).
- **`internal/tallyxml`**: XML parser and TDL envelope generator (see [parser.go](file:///d:/TALLY_PROJECTS/business_data_view/internal/tallyxml/parser.go)).
- **`internal/tallywire`**: Shared wire DTO structs (see [types.go](file:///d:/TALLY_PROJECTS/business_data_view/internal/tallywire/types.go)).
- **`internal/store`**: PostgreSQL persistence layer using pgx/v5 (see [voucher.go](file:///d:/TALLY_PROJECTS/business_data_view/internal/store/voucher.go)).

### 6.2 Key Ingestion SQL Blueprint (PostgreSQL)
Vouchers are ingested into PostgreSQL with transaction-safe upserts and alteration logging:

```sql
INSERT INTO tally.vouchers (
    company_id, voucher_guid, data_source, alter_id, fiscal_year, voucher_number,
    voucher_type, vch_date, party_ledger, party_ledger_guid, amount, narration, is_optional, is_postdated, is_cancelled
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15)
ON CONFLICT (company_id, voucher_guid) DO UPDATE
SET data_source = EXCLUDED.data_source,
    alter_id = EXCLUDED.alter_id,
    fiscal_year = EXCLUDED.fiscal_year,
    voucher_number = EXCLUDED.voucher_number,
    voucher_type = EXCLUDED.voucher_type,
    vch_date = EXCLUDED.vch_date,
    party_ledger = EXCLUDED.party_ledger,
    party_ledger_guid = EXCLUDED.party_ledger_guid,
    amount = EXCLUDED.amount,
    narration = EXCLUDED.narration,
    is_optional = EXCLUDED.is_optional,
    is_postdated = EXCLUDED.is_postdated,
    is_cancelled = EXCLUDED.is_cancelled,
    pulled_at = now()
WHERE (EXCLUDED.data_source = 'tally' AND EXCLUDED.alter_id > tally.vouchers.alter_id)
   OR (EXCLUDED.data_source != 'tally');
```

---

## 7. Operational & Verification Checklist

When extending `business_data_view` or creating new Tally sync routines, verify:

1. [ ] Is the request wrapped in standard `<ENVELOPE>` and `<TDLUSERDEF>` tags?
2. [ ] Are system collections (like `Company`) queried using `<NATIVEMETHOD>` instead of `<FETCH>`?
3. [ ] Is `GSTIENNO` exported to derive company GSTIN and 10-character PAN?
4. [ ] Is `CheckTallyError` called to capture Tally `<STATUS>0</STATUS>` gateway errors?
5. [ ] Are XML responses sanitized via `NormalizeTallyXML` to strip control characters?
6. [ ] Are all 4 ledger entry lists (`ALLLEDGERENTRIES`, `LEDGERENTRIES`, and inventory allocations) aggregated?
7. [ ] Are opening balance signs inverted (`Dr`/Negative $\rightarrow$ Positive Debit, `Cr`/Positive $\rightarrow$ Negative Credit)?
8. [ ] Are dates formatted to ISO `YYYY-MM-DD` and Indian financial year derived accurately?
9. [ ] Is exact numeric representation (`apd/v3` or PostgreSQL `numeric`) preserved without `float64` casts?
10. [ ] Are masters synced in order (`Groups` $\rightarrow$ `Ledgers` $\rightarrow$ `Stock Items`) before transactions?
11. [ ] Are `AlterID` watermarks advanced transactionally only after DB batch commit succeeds?
12. [ ] Are key-existence deletion sweeps guarded against key-drop anomalies (>50%)?
13. [ ] Is `tally_connector` compiled as a pure Go binary without CGO dependencies?
