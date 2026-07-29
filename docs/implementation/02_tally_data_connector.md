# Phase 2: Tally Connector

This phase outlines the architecture of the **Desktop Connector** (`tally_connector.exe`). The connector is a courier: it queries Tally Prime's local XML port, converts Tally data into the shared wire format, and sends batches over HTTPS directly.

---

## 1. Tally XML Extraction Protocol

The connector communicates with Tally Prime over HTTP POST (usually `http://localhost:9000`) using raw XML collection requests.

### 1.1 Incremental Collection Request (Example XML Payload)
To query Tally for vouchers changed since a specific `ALTERID`, the connector POSTs this request. Dynamically interpolated values (such as company names or TDL formula filters) are properly XML-escaped via `xml.EscapeText` to prevent malformed XML or injection breaks:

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
                    <!-- Fetch vouchers with ALTERID greater than our cursor -->
                    <FILTER>IncrementalFilter</FILTER>
                </TDLUSERDEF>
                <TDLUSERDEF Type="System" Name="Formula">
                    <Name>IncrementalFilter</Name>
                    <Formula>$$Value:AlterID &gt; 140582</Formula>
                </TDLUSERDEF>
            </TDL>
        </DESC>
    </BODY>
</ENVELOPE>
```

#### Safe XML Payload Construction Helper (Go):
```go
func BuildTDLEnvelope(companyName string, alterID int64) string {
	var buf bytes.Buffer
	xml.EscapeText(&buf, []byte(companyName))
	escapedCompany := buf.String()

	return fmt.Sprintf(`<ENVELOPE>
    <HEADER>
        <VERSION>1</VERSION>
        <TALLYREQUEST>Export Data</TALLYREQUEST>
        <TYPE>Collection</TYPE>
        <ID>CustomIncrementalVouchers</ID>
    </HEADER>
    <BODY>
        <DESC>
            <STATICVARIABLES>
                <SVCOMPANYNAME>%s</SVCOMPANYNAME>
            </STATICVARIABLES>
            <TDL>
                <TDLUSERDEF Type="Collection" Name="CustomIncrementalVouchers">
                    <TYPE>Voucher</TYPE>
                    <FILTER>IncrementalFilter</FILTER>
                </TDLUSERDEF>
                <TDLUSERDEF Type="System" Name="Formula">
                    <Name>IncrementalFilter</Name>
                    <Formula>$$Value:AlterID &gt; %d</Formula>
                </TDLUSERDEF>
            </TDL>
        </DESC>
    </BODY>
</ENVELOPE>`, escapedCompany, alterID)
}
```

---

### 1.2 Company Books Start Date Auto-detection & Master TDL Extensions
To allow fully automated multi-year backfilling without manual parameters, the connector queries Tally's Company master metadata at startup to fetch the `STARTINGFROM` (books begin from) date:

```xml
<ENVELOPE>
    <HEADER>
        <VERSION>1</VERSION>
        <TALLYREQUEST>Export Data</TALLYREQUEST>
        <TYPE>Collection</TYPE>
        <ID>CompanyBooksBeginExport</ID>
    </HEADER>
    <BODY>
        <DESC>
            <STATICVARIABLES>
                <SVCOMPANYNAME>Demo Company</SVCOMPANYNAME>
            </STATICVARIABLES>
            <TDL>
                <TDLUSERDEF Type="Collection" Name="CompanyBooksBeginExport">
                    <TYPE>Company</TYPE>
                    <FETCH>STARTINGFROM, GSTIENNO</FETCH>
                </TDLUSERDEF>
            </TDL>
        </DESC>
    </BODY>
</ENVELOPE>
```

#### TDL Extensions for Masters (Godowns, Ledgers, Stock Items):
*   **Godowns:** The connector polls the Tally `Godown` collection to fetch `NAME, PARENT` for all godowns.
*   **Ledgers:** The Ledger extraction TDL is extended to explicitly fetch profile metadata: `GSTIENNO, PARTYPANCHALLANNO, STATE, COUNTRY, ADDRESS, LEDGERCONTACT, MAINTAINBILLWISE`.
*   **Stock Items:** The Stock Item extraction TDL fetches the valuation method (`VALUATIONMETHOD`) to enable correct OLAP inventory costing.

---

### 1.3 Full Active GUID Universe Export (Tombstone Sweep)
For periodic tombstone deletion reconciliation, the connector extracts the full active list of GUIDs per fiscal year without fetching heavy voucher detail nodes:

```xml
<ENVELOPE>
    <HEADER>
        <VERSION>1</VERSION>
        <TALLYREQUEST>Export Data</TALLYREQUEST>
        <TYPE>Collection</TYPE>
        <ID>ActiveVoucherGUIDExport</ID>
    </HEADER>
    <BODY>
        <DESC>
            <STATICVARIABLES>
                <SVCOMPANYNAME>Demo Company</SVCOMPANYNAME>
                <SVFROMDATE>2026-04-01</SVFROMDATE>
                <SVTODATE>2027-03-31</SVTODATE>
            </STATICVARIABLES>
            <TDL>
                <TDLUSERDEF Type="Collection" Name="ActiveVoucherGUIDExport">
                    <TYPE>Voucher</TYPE>
                    <FETCH>GUID</FETCH>
                </TDLUSERDEF>
            </TDL>
        </DESC>
    </BODY>
</ENVELOPE>
```

---

## 2. Streaming XML Parser

Because Tally exports can contain thousands of vouchers exceeding 100MB of XML, the connector must **never** load the whole XML payload into memory. It must use Go's `xml.Decoder` to stream and parse XML nodes.

### 2.1 Go Streaming XML Parser Skeleton
Create `/internal/tallyxml/parser.go` inside the connector codebase:

```go
package tallyxml

import (
	"encoding/xml"
	"fmt"
	"io"
	"time"
	
	"business_data_view/internal/tallywire"
)

type TallyVoucherXML struct {
	GUID          string `xml:"GUID"`
	VoucherNumber string `xml:"VOUCHERNUMBER"`
	VoucherType   string `xml:"VOUCHERTYPENAME"`
	Date          string `xml:"DATE"`
	AlterID       int64  `xml:"ALTERID"`
	// ... Other nested XML tags ...
}

func StreamParseVouchers(r io.Reader, callback func(tallywire.VoucherEntry) error) error {
	decoder := xml.NewDecoder(r)
	for {
		t, err := decoder.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}

		switch se := t.(type) {
		case xml.StartElement:
			if se.Name.Local == "VOUCHER" {
				var v TallyVoucherXML
				if err := decoder.DecodeElement(&v, &se); err != nil {
					return err
				}
				
				vchDate, err := formatTallyDate(v.Date)
				if err != nil {
					return fmt.Errorf("invalid voucher date on GUID %s: %w", v.GUID, err)
				}

				fy, err := DeriveIndiaFiscalYear(vchDate)
				if err != nil {
					return fmt.Errorf("failed to derive fiscal year for date %s: %w", vchDate, err)
				}

				// Map XML struct to shared JSON wire format struct
				wireEntry := tallywire.VoucherEntry{
					TallyGUID:     v.GUID,
					VoucherNumber: v.VoucherNumber,
					VoucherType:   v.VoucherType,
					VchDate:       vchDate,
					FiscalYear:    fy,
					AlterID:       v.AlterID,
				}
				
				if err := callback(wireEntry); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func formatTallyDate(tallyDate string) (string, error) {
	if len(tallyDate) != 8 {
		return "", fmt.Errorf("invalid tally date %q: expected 8 digits", tallyDate)
	}
	for _, c := range tallyDate {
		if c < '0' || c > '9' {
			return "", fmt.Errorf("invalid tally date %q: non-digit character", tallyDate)
		}
	}
	iso := tallyDate[0:4] + "-" + tallyDate[4:6] + "-" + tallyDate[6:8]
	if _, err := time.Parse("2006-01-02", iso); err != nil {
		return "", fmt.Errorf("invalid tally date %q: %w", tallyDate, err)
	}
	return iso, nil
}

// DeriveIndiaFiscalYear calculates the Indian financial year (April 1 - March 31).
// E.g., "2026-04-15" -> "FY2027", "2026-03-15" -> "FY2026".
func DeriveIndiaFiscalYear(isoDate string) (string, error) {
	t, err := time.Parse("2006-01-02", isoDate)
	if err != nil {
		return "", fmt.Errorf("invalid date %q: %w", isoDate, err)
	}
	year := t.Year()
	if t.Month() >= time.April {
		return fmt.Sprintf("FY%d", year+1), nil
	}
	return fmt.Sprintf("FY%d", year), nil
}
```

---

## 3. Transmission & Backoff Strategy

The Connector runs a background daemon loop that manages stateless synchronization runs on a periodic schedule (e.g., every 5 minutes) or on-demand. To maintain streaming benefits end-to-end, transmission uses bounded batch flushing instead of accumulating full datasets in memory.

### 3.1 Stateless Daemon Sync Loop (Go)
Create `/internal/sync/daemon.go` inside the connector codebase:

```go
package sync

import (
	"context"
	"fmt"
	"time"

	"business_data_view/internal/tallywire"
)

type CloudClient interface {
	GetSyncCursor(ctx context.Context, recordType string) (int64, error)
	PostVouchers(ctx context.Context, vouchers []tallywire.VoucherEntry) error
}

type TallyClient interface {
	StreamVouchers(ctx context.Context, lastAlterID int64, batchSize int,
		flush func([]tallywire.VoucherEntry) error) error
	FetchTallyMonthlyTotals(ctx context.Context, start, end time.Time) (*tallywire.MonthlyTotals, error)
}

type Daemon struct {
	cloud CloudClient
	tally TallyClient
}

func NewDaemon(c CloudClient, t TallyClient) *Daemon {
	return &Daemon{cloud: c, tally: t}
}

func (d *Daemon) Start(ctx context.Context, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := d.RunSyncCycle(ctx); err != nil {
				// Execute exponential backoff retry in a separate loop
				d.handleSyncErrorWithBackoff(ctx, err)
			}
		}
	}
}

func (d *Daemon) RunSyncCycle(ctx context.Context) error {
	// 1. Fetch current voucher watermark AlterID cursor from Cloud
	cursor, err := d.cloud.GetSyncCursor(ctx, "voucher")
	if err != nil {
		return fmt.Errorf("failed to retrieve cloud cursor: %w", err)
	}

	const batchSize = 500
	batch := make([]tallywire.VoucherEntry, 0, batchSize)

	flush := func() error {
		if len(batch) == 0 {
			return nil
		}
		if err := d.cloud.PostVouchers(ctx, batch); err != nil {
			return err
		}
		batch = batch[:0]
		return nil
	}

	// 2. Stream vouchers from local Tally and POST in chunks of 500 items
	err = d.tally.StreamVouchers(ctx, cursor, batchSize, func(entries []tallywire.VoucherEntry) error {
		batch = append(batch, entries...)
		if len(batch) >= batchSize {
			return flush()
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("failed to extract vouchers from local Tally: %w", err)
	}

	return flush()
}

func (d *Daemon) handleSyncErrorWithBackoff(ctx context.Context, err error) {
	fmt.Printf("[Sync Error]: %v. Retrying with backoff...\n", err)
	backoff := 5 * time.Second
	maxBackoff := 10 * time.Minute

	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(backoff):
			if err := d.RunSyncCycle(ctx); err == nil {
				fmt.Println("[Sync Restored]: Resumed successfully.")
				return
			}
			backoff *= 2
			if backoff > maxBackoff {
				backoff = maxBackoff
			}
			fmt.Printf("[Sync Error]: Retry failed. Next attempt in %v\n", backoff)
		}
	}
}
```

### 3.2 Recovery Protocol on Internet Drops
1. **No local data loss:** Since Tally Prime holds the master vouchers and AlterIDs, any HTTP POST failure simply aborts the current sync cycle. The local XML records remain safely in Tally.
2. **Stateless resumption:** When the internet connection is restored, the next sync cycle starts by calling `GetSyncCursor()` on the cloud. The server returns the watermark `last_alter_id` of the last successfully committed transaction. The connector fetches everything after that cursor, automatically recovering without data loss or duplication.

---

## 4. Verification Plan

1. **XML Parse Dry Run:** Test the XML parser on a mock Tally XML file, validating date formatting and XML escaping without hitting the network.
2. **Stateless Disruption & Recovery Test:**
   * Run the sync daemon loop.
   * Simulate network disruption by disabling the cloud endpoint (causing `PostVouchers` to return connection errors).
   * Verify that the sync loop aborts, logs backoff retries, and does *not* advance the local or cloud watermark cursors.
   * Re-enable the cloud endpoint. Verify that the connector successfully calls `GetSyncCursor` to pick up the last correct watermark, pulls the remaining records from Tally, and completes the sync.
