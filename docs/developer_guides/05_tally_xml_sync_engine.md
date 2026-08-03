# Developer Guide 05: Tally Prime XML Sync Engine

**Target Audience:** Integration Engineers, ETL Developers, and Systems Engineers.  
**Scope:** Tally Prime HTTP XML interface (`:9000`), TDL XML query templates, memory-bounded streaming parser (`internal/tallyxml`), delta watermarking (`AlterID`), tombstone deletion sweeps, auto-discovery & binding, and XML sanitization hygiene.

---

## 1. Tally Prime HTTP Interface & TDL Overview

Tally Prime desktop software exposes an internal HTTP XML gateway (default port `9000`). It acts as a synchronous XML/TDL (Tally Definition Language) server.

### Gateway Characteristics:
* **Protocol:** HTTP POST on `http://localhost:9000`.
* **Request Format:** `<ENVELOPE>` XML wrapping TDL collection requests.
* **Response Format:** XML data stream containing requested collections (`VOUCHER`, `LEDGER`, `GROUP`, `STOCKITEM`, `GODOWN`).
* **Error Envelope:** Tally gateway errors return `<HEADER><STATUS>0</STATUS></HEADER>` with `<BODY><ERROR>...</ERROR></BODY>`.

---

## 2. Desktop Courier Architecture (`cmd/tally_connector`)

The `tally_connector` daemon runs on the local Windows desktop hosting Tally Prime. It executes a continuous ETL loop:

```
┌────────────────────────────────────────────────────────────────────────┐
│                        TALLY CONNECTOR ETL CYCLE                       │
│                                                                        │
│  1. Company Discovery        --> Query http://localhost:9000           │
│  2. Cloud Auto-Binding        --> POST /api/v1/masters/companies        │
│  3. Fetch Sync Cursors       --> GET /api/v1/sync/status               │
│  4. Delta Master Extraction  --> Fetch Ledgers, Groups, Stock, Godowns  │
│  5. Delta Voucher Streaming  --> Fetch Vouchers where ALTERID > Cursor │
│  6. Tombstone Deletion Sweep --> Reconcile Active GUIDs vs Cloud Core │
└────────────────────────────────────────────────────────────────────────┘
```

---

## 3. Company Auto-Discovery & Credential Auto-Binding

When `tally_connector` starts, it does not require pre-configured company IDs. It discovers open Tally Prime companies automatically.

### 3.1 TDL Discovery Request (`internal/tallyxml/company.go`)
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
      <STATICVARIABLES><SVIsSimpleCompany>No</SVIsSimpleCompany></STATICVARIABLES>
      <TDL>
        <TDLMESSAGE>
          <COLLECTION ISMODIFY="No" ISFIXED="No" ISINITIALIZE="Yes" ISOPTION="No" ISINTERNAL="No" NAME="List of Companies">
            <TYPE>Company</TYPE>
            <NATIVEMETHOD>Name</NATIVEMETHOD>
            <NATIVEMETHOD>GUID</NATIVEMETHOD>
            <NATIVEMETHOD>CompanyNumber</NATIVEMETHOD>
            <FETCH>GSTIENNO</FETCH>
          </COLLECTION>
        </TDLMESSAGE>
      </TDL>
    </DESC>
  </BODY>
</ENVELOPE>
```

### 3.2 Auto-Binding Lifecycle:
1. `tally_connector` posts open companies to Cloud Core (`POST /api/v1/masters/companies`).
2. Cloud Core checks `tally.connector_credentials` matching the SHA-256 hash of `CONNECTOR_API_KEY`.
3. If `company_id IS NULL` (pre-discovery state), Cloud Core automatically binds `tally.connector_credentials.company_id` to the discovered company's UUID and clears the key resolution cache (`auth.ClearKeyCache()`).
4. Subsequent requests carry `X-Company-GUID: <guid>`.

---

## 4. Delta Sync Watermarking (`AlterID`)

Every mutation in Tally Prime increments a 64-bit integer sequence called `AlterID`.

### 4.1 Monotonic Watermarking Mechanics:
* `tally.sync_cursors` maintains `last_alter_id` per `(company_id, record_type)`.
* `tally_connector` queries Cloud Core `GET /api/v1/sync/status?record_type=<type>` to retrieve the current watermark cursor (`{"company_id": "...", "record_type": "voucher", "last_alter_id": 14502}`).
* For vouchers and master entities, `tally_connector` constructs TDL queries requesting records where `ALTERID > last_alter_id`.
* The server computes `maxAlterID = MAX(alter_id)` across the ingested batch.
* `tally.sync_cursors` advances **strictly forward**: `UPDATE tally.sync_cursors SET last_alter_id = maxAlterID WHERE maxAlterID > last_alter_id`.
* Cursors are never reset to a lower value during normal sync operations, guaranteeing idempotency.

---

## 5. Streaming Memory-Bounded XML Parsing (`internal/tallyxml`)

Large Tally Prime exports can exceed 500 MB in raw XML. Loading the entire response into RAM using `io.ReadAll` or `xml.Unmarshal` causes Out-Of-Memory (OOM) crashes.

### 5.1 Streaming Parser Rule:
All XML response parsing streams directly from an `io.Reader` using `xml.NewDecoder(r)` via `StreamParseVouchers`:

```go
func StreamParseVouchers(r io.Reader, fn func(v Voucher) error) error {
    decoder := xml.NewDecoder(r)
    for {
        token, err := decoder.Token()
        if err == io.EOF { break }
        if err != nil { return err }

        if se, ok := token.(xml.StartElement); ok && se.Name.Local == "VOUCHER" {
            var v Voucher
            if err := decoder.DecodeElement(&v, &se); err != nil {
                return err
            }
            if err := fn(v); err != nil {
                return err
            }
        }
    }
    return nil
}
```

### 5.2 Two-Pass XML Sanitization Hygiene (`CleanTallyXMLEntities` & `NormalizeTallyXML`)
Legacy Tally Prime data often contains illegal unescaped ASCII control characters ($< 0x20$ like `0x0B` or `0x0C`) and malformed entity tags (`&#4;`, `&#18;`).

To guarantee clean XML decoding, the engine applies two complementary sanitization layers:
1. **Streaming Reader Sanitizer (`NewXMLSanitizingReader` / `CleanTallyXMLEntities`):** Wraps incoming HTTP response streams, replacing control characters $< 0x20$ (except `\t`, `\n`, `\r`) and invalid control entity sequences (`&#4;`, `&#x04;`) with spaces `' '` on the fly.
2. **Buffer Normalization (`NormalizeTallyXML`):** Strips control character entities via regex and replaces unprintable bytes $< 0x20$ with `-1`.

```go
var ctrlEntityRegex = regexp.MustCompile(`&#(?:[0-9]|[12][0-9]|3[01]|[xX]0*[0-9a-fA-F]|[xX]0*1[0-9a-fA-F]);`)

func NormalizeTallyXML(body []byte) []byte {
    s := string(body)
    s = ctrlEntityRegex.ReplaceAllString(s, "")
    return []byte(strings.Map(func(r rune) rune {
        switch r {
        case '\t', '\n', '\r': return r
        }
        if r < 0x20 { return -1 }
        return r
    }, s))
}
```

---

## 6. Tombstone Deletion Sweeps Across Entities

When a user deletes a master or voucher inside Tally Prime, Tally Prime does not emit a deletion event; the entity simply disappears from Tally Prime collections.

### Multi-Entity Tombstone Reconciliation Workflow:
1. `tally_connector` queries Tally Prime for all active entity GUIDs in the target company (`voucher`, `ledger`, `stock_item`, `group`, `godown`).
2. Connector posts active GUID list to `POST /api/v1/sync/tombstones`.
3. Cloud Core invokes `store.ReconcileTombstones`, comparing incoming active GUIDs against database records (`tally.vouchers`, `tally.ledgers`, etc. `WHERE company_id = ... AND is_deleted = FALSE`).
4. Any database record missing from the active GUID list is updated to `is_deleted = TRUE` (soft deletion).
5. Audit log entries are inserted into `tally.tombstone_log`. Historical ledger audit references are preserved for statutory compliance.
