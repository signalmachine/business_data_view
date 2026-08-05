# Option 1 Check Results

### 1. Current TDL Fetch List for `StockItem`

Located in [`internal/tallyxml/parser.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/tallyxml/parser.go#L527-L536) inside `BuildTDLEnvelope`:

```go
	case "StockItem":
		fetchFields = `
                    <FETCH>Name</FETCH>
                    <FETCH>Parent</FETCH>
                    <FETCH>BaseUnits</FETCH>
                    <FETCH>Guid</FETCH>
                    <FETCH>MasterID</FETCH>
                    <FETCH>AlterID</FETCH>
                    <FETCH>OpeningBalance</FETCH>
                    <FETCH>OpeningValue</FETCH>`
```

**Observation:** Confirmed. `<FETCH>OpeningBalance</FETCH>` and `<FETCH>OpeningValue</FETCH>` are present, but `<FETCH>ClosingBalance</FETCH>` and `<FETCH>ClosingValue</FETCH>` are **not** present in the current TDL fetch envelope.

---

### 2. Current Decode Structs

Located in [`cmd/tally_connector/main.go`](file:///D:/TALLY_PROJECTS/business_data_view/cmd/tally_connector/main.go#L661-L671) (`tallyStockItemXML`) and [`internal/tallywire/types.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/tallywire/types.go#L99-L109) (`StockItemEntry`):

**`tallyStockItemXML` in `cmd/tally_connector/main.go`:**
```go
type tallyStockItemXML struct {
	GUID       string   `xml:"GUID"`
	Name       string   `xml:"NAME"`
	NameList   []string `xml:"NAME.LIST>NAME"`
	LangName   []string `xml:"LANGUAGENAME.LIST>NAME.LIST>NAME"`
	Parent     string   `xml:"PARENT"`
	BaseUnits  string   `xml:"BASEUNITS"`
	AlterID    int64    `xml:"ALTERID"`
	OpeningBal string   `xml:"OPENINGBALANCE"`
	OpeningVal string   `xml:"OPENINGVALUE"`
}
```

**`StockItemEntry` in `internal/tallywire/types.go`:**
```go
type StockItemEntry struct {
	TallyGUID      string `json:"tally_guid,omitempty"`
	ExternalID     string `json:"external_id,omitempty"`
	DataSource     string `json:"data_source,omitempty"`
	AlterID        int64  `json:"alter_id,omitempty"`
	Name           string `json:"name"`
	ParentGroup    string `json:"parent_group"`
	BaseUnits      string `json:"base_units"`
	OpeningBalance string `json:"opening_balance"`
	OpeningValue   string `json:"opening_value"`
}
```

**Observation:** Neither struct currently includes fields or XML/JSON tags for `ClosingBalance` or `ClosingValue`.

---

### 3. Live Sanity Check Against Local Tally Instance (`http://localhost:9000`)

Executed the raw TDL query against the local Tally instance running on port 9000. Tally returned populated, non-zero `<CLOSINGVALUE>` and `<CLOSINGBALANCE>` elements for stock items.

**Sample XML Response:**
```xml
    <STOCKITEM NAME="Packaging Tape Brown" RESERVEDNAME="">
     <CLOSINGBALANCE TYPE="Quantity"> 240 No</CLOSINGBALANCE>
     <OPENINGBALANCE TYPE="Quantity"> 240 No</OPENINGBALANCE>
     <OPENINGVALUE TYPE="Amount">9120.00</OPENINGVALUE>
     <CLOSINGVALUE TYPE="Amount">9120.00</CLOSINGVALUE>
     <LANGUAGENAME.LIST>
      <NAME.LIST TYPE="String">
       <NAME>Packaging Tape Brown</NAME>
      </NAME.LIST>
     </LANGUAGENAME.LIST>
    </STOCKITEM>

    <STOCKITEM NAME="Paper Carry Bag Medium" RESERVEDNAME="">
     <CLOSINGBALANCE TYPE="Quantity"> 500 Pcs</CLOSINGBALANCE>
     <OPENINGBALANCE TYPE="Quantity"> 500 Pcs</OPENINGBALANCE>
     <OPENINGVALUE TYPE="Amount">3375.00</OPENINGVALUE>
     <CLOSINGVALUE TYPE="Amount">3375.00</CLOSINGVALUE>
     <LANGUAGENAME.LIST>
      <NAME.LIST TYPE="String">
       <NAME>Paper Carry Bag Medium</NAME>
      </NAME.LIST>
     </LANGUAGENAME.LIST>
    </STOCKITEM>

    <STOCKITEM NAME="Printer Paper A4 75 GSM" RESERVEDNAME="">
     <CLOSINGBALANCE TYPE="Quantity"> 151 No</CLOSINGBALANCE>
     <OPENINGBALANCE TYPE="Quantity"> 150 No</OPENINGBALANCE>
     <OPENINGVALUE TYPE="Amount">44250.00</OPENINGVALUE>
     <CLOSINGVALUE TYPE="Amount">-44150.00</CLOSINGVALUE>
     <LANGUAGENAME.LIST>
      <NAME.LIST TYPE="String">
       <NAME>Printer Paper A4 75 GSM</NAME>
      </NAME.LIST>
     </LANGUAGENAME.LIST>
    </STOCKITEM>
```

### Summary
The live verification passed with no challenges — Tally natively computes and emits `<CLOSINGBALANCE>` and `<CLOSINGVALUE>` in XML export without needing custom date variables.
