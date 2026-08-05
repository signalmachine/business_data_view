package tallyxml

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"regexp"
	"strings"
	"time"

	"business_data_view/internal/tallywire"
	"github.com/cockroachdb/apd/v3"
)

type TallyVoucherXML struct {
	GUID          string                `xml:"GUID"`
	VoucherNumber string                `xml:"VOUCHERNUMBER"`
	VoucherType   string                `xml:"VOUCHERTYPENAME"`
	Date          string                `xml:"DATE"`
	AlterID       int64                 `xml:"ALTERID"`
	PartyName     string                `xml:"PARTYLEDGERNAME"`
	Narration     string                `xml:"NARRATION"`
	IsCancelled   string                `xml:"ISCANCELLED"`
	IsOptional    string                `xml:"ISOPTIONAL"`
	IsPostdated   string                `xml:"ISPOSTDATED"`
	LedgerEntries []TallyLedgerEntryXML `xml:"ALLLEDGERENTRIES.LIST"`
	InvEntries    []TallyInventoryXML   `xml:"ALLINVENTORYENTRIES.LIST"`
}

type TallyLedgerEntryXML struct {
	LedgerName          string                 `xml:"LEDGERNAME"`
	IsDeemedPositive    string                 `xml:"ISDEEMEDPOSITIVE"`
	Amount              string                 `xml:"AMOUNT"`
	Narration           string                 `xml:"NARRATION"`
	BillAllocations     []TallyBillAllocXML    `xml:"BILLALLOCATIONS.LIST"`
	CategoryAllocations []TallyCategoryAllocXML `xml:"CATEGORYALLOCATIONS.LIST"`
	CostCenters         []TallyCostCenterXML   `xml:"COSTCENTREALLOCATIONS.LIST"`
}

type TallyCategoryAllocXML struct {
	CostCenters []TallyCostCenterXML `xml:"COSTCENTREALLOCATIONS.LIST"`
}

type TallyBillAllocXML struct {
	Name         string    `xml:"NAME"`
	BillType     string    `xml:"BILLTYPE"`
	Amount       string    `xml:"AMOUNT"`
	CreditPeriod string    `xml:"CREDITPERIOD"`
	YearEnd      *struct{} `xml:"YEAREND"`
}

type TallyCostCenterXML struct {
	Name     string `xml:"NAME"`
	Category string `xml:"CATEGORY"`
	Amount   string `xml:"AMOUNT"`
}

type TallyInventoryXML struct {
	StockItemName         string                `xml:"STOCKITEMNAME"`
	BilledQty             string                `xml:"BILLEDQTY"`
	ActualQty             string                `xml:"ACTUALQTY"`
	Rate                  string                `xml:"RATE"`
	Amount                string                `xml:"AMOUNT"`
	IsDeemedPositive      string                `xml:"ISDEEMEDPOSITIVE"`
	BatchAllocations      []TallyBatchAllocXML  `xml:"BATCHALLOCATIONS.LIST"`
	AccountingAllocations []TallyLedgerEntryXML `xml:"ACCOUNTINGALLOCATIONS.LIST"`
}

type TallyBatchAllocXML struct {
	BatchName  string `xml:"BATCHNAME"`
	MfgDate    string `xml:"MFGDATE"`
	ExpiryDate string `xml:"EXPIRYDATE"`
	ActualQty  string `xml:"ACTUALQTY"`
	BilledQty  string `xml:"BILLEDQTY"`
	Amount     string `xml:"AMOUNT"`
	GodownName string `xml:"GODOWNNAME"`
}

func parseBoolDeemed(val string) bool {
	return val == "Yes" || val == "1" || val == "true" || val == "YES"
}

// parseCleanAmount strips comma separators (e.g. "1,000.00" -> "1000.00") and trims Tally XML's
// leading minus sign convention to produce absolute non-negative numeric strings compatible with
// PostgreSQL's CHECK (amount >= 0) constraint (where side='debit'|'credit' is dictated by ISDEEMEDPOSITIVE).
func parseCleanAmount(raw string) string {
	s := bytes.TrimSpace([]byte(raw))
	if len(s) == 0 {
		return "0.00"
	}
	s = bytes.ReplaceAll(s, []byte(","), nil)
	s = bytes.TrimSpace(s)
	if len(s) > 0 && s[0] == '-' {
		s = s[1:]
	}
	s = bytes.TrimSpace(s)
	if len(s) == 0 {
		return "0.00"
	}
	return string(s)
}

// parseCleanQty strips trailing unit strings and leading minus signs from Tally qty fields.
// E.g. "10 Pcs" -> "10", "-5 Nos" -> "5", "" -> "0"
func parseCleanQty(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "0"
	}
	parts := strings.Fields(s)
	num := parts[0]
	if len(num) > 0 && num[0] == '-' {
		num = num[1:]
	}
	if num == "" {
		return "0"
	}
	return num
}

// ParseTallyRate parses a raw Tally rate string into a rate amount and unit string.
// Example: "120.00/Box" -> ("120.00", "Box")
// Example: "50.00" -> ("50.00", "")
func ParseTallyRate(s string) (string, string) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "0.00", ""
	}
	parts := strings.Split(s, "/")
	rateAmtStr := parseCleanAmount(parts[0])
	unitStr := ""
	if len(parts) > 1 {
		unitStr = strings.TrimSpace(parts[1])
	}
	return rateAmtStr, unitStr
}

// ParseTallyOpeningOrClosingBalance parses a Tally opening balance string.
// In Tally XML:
// - A negative balance (e.g. "-9040.00") or "Dr" suffix represents a Debit (Dr) balance -> Positive decimal (+9040.00)
// - A positive balance (e.g. "75330.00") or "Cr" suffix represents a Credit (Cr) balance -> Negative decimal (-75330.00)
func ParseTallyOpeningOrClosingBalance(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "0.00", nil
	}

	isDebit := false
	if strings.HasPrefix(raw, "-") || strings.HasSuffix(raw, "Dr") || strings.HasSuffix(raw, "dr") || strings.HasSuffix(raw, "DR") {
		isDebit = true
	}

	s := strings.TrimSuffix(raw, "Cr")
	s = strings.TrimSuffix(s, "Dr")
	s = strings.TrimSuffix(s, "cr")
	s = strings.TrimSuffix(s, "dr")
	s = strings.TrimSuffix(s, "CR")
	s = strings.TrimSuffix(s, "DR")
	s = strings.TrimSpace(s)

	cleanStr := parseCleanAmount(s)
	d, cond, err := apd.NewFromString(cleanStr)
	if err != nil || cond.Any() {
		return "", fmt.Errorf("failed to parse balance amount %q (cond: %v): %w", raw, cond, err)
	}

	d.Abs(d)
	if !isDebit {
		d.Neg(d)
	}
	return d.String(), nil
}

var illegalXMLEntityRegex = regexp.MustCompile(`&#[xX]?[0-9a-fA-F]+;`)

func CleanTallyXMLEntities(data []byte) []byte {
	for i := 0; i < len(data); i++ {
		b := data[i]
		if (b < 0x09) || (b == 0x0B || b == 0x0C) || (b >= 0x0E && b <= 0x1F) {
			data[i] = ' '
		}
	}
	return illegalXMLEntityRegex.ReplaceAllFunc(data, func(entity []byte) []byte {
		str := strings.ToLower(string(entity))
		if str == "&#9;" || str == "&#10;" || str == "&#13;" || str == "&#x9;" || str == "&#xa;" || str == "&#xd;" || str == "&#09;" || str == "&#0a;" || str == "&#0d;" {
			return entity
		}
		return bytes.Repeat([]byte(" "), len(entity))
	})
}

type streamingSanitizingReader struct {
	r io.Reader
}

func (s *streamingSanitizingReader) Read(p []byte) (int, error) {
	n, err := s.r.Read(p)
	if n > 0 {
		cleaned := CleanTallyXMLEntities(p[:n])
		copy(p[:n], cleaned)
	}
	return n, err
}

// NewXMLSanitizingReader wraps an io.Reader to sanitize invalid XML 1.0 control characters
// (e.g. U+0004 End-of-Transmission and numeric entities like &#4;, &#x04;) by replacing them with whitespace ' '.
func NewXMLSanitizingReader(r io.Reader) io.Reader {
	return &streamingSanitizingReader{r: r}
}

func StreamParseVouchers(r io.Reader, callback func(tallywire.VoucherEntry) error) error {
	decoder := xml.NewDecoder(NewXMLSanitizingReader(r))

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
			if strings.EqualFold(se.Name.Local, "VOUCHER") {
				var v TallyVoucherXML
				if err := decoder.DecodeElement(&v, &se); err != nil {
					return err
				}
				if (v.GUID == "" && v.VoucherNumber == "") || strings.TrimSpace(v.Date) == "" {
					continue
				}

				vchDate, err := FormatTallyDate(v.Date)
				if err != nil {
					return fmt.Errorf("invalid voucher date on GUID %s: %w", v.GUID, err)
				}

				fy, err := DeriveIndiaFiscalYear(vchDate)
				if err != nil {
					return fmt.Errorf("failed to derive fiscal year for date %s: %w", vchDate, err)
				}

				// Aggregate raw ledger entries from ALLLEDGERENTRIES.LIST and inventory ACCOUNTINGALLOCATIONS.LIST
				rawLedgers := append([]TallyLedgerEntryXML{}, v.LedgerEntries...)
				for _, ie := range v.InvEntries {
					for _, alloc := range ie.AccountingAllocations {
						found := false
						cleanAllocAmt := parseCleanAmount(alloc.Amount)
						allocName := strings.TrimSpace(alloc.LedgerName)
						for _, rl := range rawLedgers {
							if strings.EqualFold(strings.TrimSpace(rl.LedgerName), allocName) && parseCleanAmount(rl.Amount) == cleanAllocAmt {
								found = true
								break
							}
						}
						if !found {
							rawLedgers = append(rawLedgers, alloc)
						}
					}
				}

				var lines []tallywire.LedgerLine
				apdCtx := apd.BaseContext.WithPrecision(34)

				for _, le := range rawLedgers {
					if le.LedgerName == "" && le.Amount == "" {
						continue
					}

					isPos := parseBoolDeemed(le.IsDeemedPositive)
					side := "credit"
					if isPos {
						side = "debit"
					}
					cleanAmt := parseCleanAmount(le.Amount)

					var bills []tallywire.BillAlloc
					for _, b := range le.BillAllocations {
						if b.Name == "" && b.Amount == "" {
							continue
						}
						bills = append(bills, tallywire.BillAlloc{
							BillName:     b.Name,
							BillType:     b.BillType,
							Amount:       parseCleanAmount(b.Amount),
							CreditPeriod: b.CreditPeriod,
						})
					}

					var ccs []tallywire.CostCenter
					// Extract cost centers from CATEGORYALLOCATIONS.LIST > COSTCENTREALLOCATIONS.LIST
					for _, cat := range le.CategoryAllocations {
						for _, c := range cat.CostCenters {
							if c.Name == "" && c.Amount == "" {
								continue
							}
							ccs = append(ccs, tallywire.CostCenter{
								Name:     c.Name,
								Category: c.Category,
								Amount:   parseCleanAmount(c.Amount),
							})
						}
					}
					// Fallback to direct CostCenters if present
					for _, c := range le.CostCenters {
						if c.Name == "" && c.Amount == "" {
							continue
						}
						ccs = append(ccs, tallywire.CostCenter{
							Name:     c.Name,
							Category: c.Category,
							Amount:   parseCleanAmount(c.Amount),
						})
					}

					lines = append(lines, tallywire.LedgerLine{
						LedgerName:       le.LedgerName,
						Amount:           cleanAmt,
						IsDeemedPositive: isPos,
						Side:             side,
						Narration:        le.Narration,
						BillAllocations:  bills,
						CostCenters:      ccs,
					})
				}

				// Compute total debits and total credits to derive voucher total amount
				totalDebits := apd.New(0, 0)
				totalCredits := apd.New(0, 0)
				for _, line := range lines {
					amt, condLine, err := apd.NewFromString(line.Amount)
					if err != nil || condLine.Any() {
						return fmt.Errorf("invalid line decimal amount %q (cond: %v): %w", line.Amount, condLine, err)
					}
					if line.Side == "debit" {
						resCond, err := apdCtx.Add(totalDebits, totalDebits, amt)
						if err != nil || resCond.Any() {
							return fmt.Errorf("debit addition failed for amount %q (cond: %v): %w", line.Amount, resCond, err)
						}
					} else {
						resCond, err := apdCtx.Add(totalCredits, totalCredits, amt)
						if err != nil || resCond.Any() {
							return fmt.Errorf("credit addition failed for amount %q (cond: %v): %w", line.Amount, resCond, err)
						}
					}
				}

				totalVchAmt := totalDebits.String()
				if totalDebits.Cmp(totalCredits) < 0 {
					totalVchAmt = totalCredits.String()
				}

				var invLines []tallywire.InventoryLine
				for _, ie := range v.InvEntries {
					if ie.StockItemName == "" && ie.Amount == "" {
						continue
					}
					isPos := parseBoolDeemed(ie.IsDeemedPositive)
					rateAmt, rateUnit := ParseTallyRate(ie.Rate)
					var ratePtr *string
					if rateAmt != "" && rateAmt != "0.00" {
						ratePtr = &rateAmt
					}

					var batches []tallywire.BatchAlloc
					for _, ba := range ie.BatchAllocations {
						if ba.BatchName == "" && ba.Amount == "" {
							continue
						}
						var mfgPtr, expPtr *string
						if ba.MfgDate != "" {
							m := ba.MfgDate
							mfgPtr = &m
						}
						if ba.ExpiryDate != "" {
							e := ba.ExpiryDate
							expPtr = &e
						}
						batches = append(batches, tallywire.BatchAlloc{
							BatchName:  ba.BatchName,
							MfgDate:    mfgPtr,
							ExpiryDate: expPtr,
							ActualQty:  parseCleanQty(ba.ActualQty),
							BilledQty:  parseCleanQty(ba.BilledQty),
							Amount:     parseCleanAmount(ba.Amount),
							GodownName: ba.GodownName,
						})
					}

					invLines = append(invLines, tallywire.InventoryLine{
						StockItemName:    ie.StockItemName,
						BilledQty:        parseCleanQty(ie.BilledQty),
						ActualQty:        parseCleanQty(ie.ActualQty),
						RateAmount:       ratePtr,
						RateUnit:         rateUnit,
						Amount:           parseCleanAmount(ie.Amount),
						IsDeemedPositive: isPos,
						BatchAllocations: batches,
					})
				}

				wireEntry := tallywire.VoucherEntry{
					TallyGUID:      v.GUID,
					VoucherNumber:  v.VoucherNumber,
					VoucherType:    v.VoucherType,
					VchDate:        vchDate,
					FiscalYear:     fy,
					AlterID:        v.AlterID,
					PartyLedger:    v.PartyName,
					Amount:         totalVchAmt,
					Narration:      v.Narration,
					IsCancelled:    parseBoolDeemed(v.IsCancelled),
					IsOptional:     parseBoolDeemed(v.IsOptional),
					IsPostdated:    parseBoolDeemed(v.IsPostdated),
					DataSource:     "tally",
					Lines:          lines,
					InventoryLines: invLines,
				}

				if err := callback(wireEntry); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func FormatTallyDate(tallyDate string) (string, error) {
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

// BuildTDLEnvelope constructs the XML request targeting local Tally Prime with explicit <FETCH> fields and static variables.
func BuildTDLEnvelope(companyName string, collectionType string, alterID int64) string {
	var buf bytes.Buffer
	xml.EscapeText(&buf, []byte(companyName))
	escapedCompany := buf.String()

	if collectionType == "" {
		collectionType = "Voucher"
	}

	collName := fmt.Sprintf("CustomIncremental%ss", collectionType)

	var fetchFields string
	switch collectionType {
	case "Voucher":
		fetchFields = `
                    <FETCH>Guid</FETCH>
                    <FETCH>AlterID</FETCH>
                    <FETCH>MasterID</FETCH>
                    <FETCH>VoucherNumber</FETCH>
                    <FETCH>VoucherTypeName</FETCH>
                    <FETCH>Date</FETCH>
                    <FETCH>PartyLedgerName</FETCH>
                    <FETCH>Amount</FETCH>
                    <FETCH>IsOptional</FETCH>
                    <FETCH>IsPostdated</FETCH>
                    <FETCH>IsCancelled</FETCH>
                    <FETCH>Narration</FETCH>
                    <FETCH>AllLedgerEntries.LedgerName</FETCH>
                    <FETCH>AllLedgerEntries.LedgerGuid</FETCH>
                    <FETCH>AllLedgerEntries.Amount</FETCH>
                    <FETCH>AllLedgerEntries.IsDeemedPositive</FETCH>
                    <FETCH>AllLedgerEntries.Narration</FETCH>
                    <FETCH>AllLedgerEntries.BillAllocations.Name</FETCH>
                    <FETCH>AllLedgerEntries.BillAllocations.BillType</FETCH>
                    <FETCH>AllLedgerEntries.BillAllocations.Amount</FETCH>
                    <FETCH>AllLedgerEntries.BillAllocations.BillCreditPeriod</FETCH>
                    <FETCH>AllLedgerEntries.CategoryAllocations.CostCentreAllocations.Name</FETCH>
                    <FETCH>AllLedgerEntries.CategoryAllocations.CostCentreAllocations.Amount</FETCH>
                    <FETCH>AllInventoryEntries.StockItemName</FETCH>
                    <FETCH>AllInventoryEntries.BilledQty</FETCH>
                    <FETCH>AllInventoryEntries.Rate</FETCH>
                    <FETCH>AllInventoryEntries.Amount</FETCH>
                    <FETCH>AllInventoryEntries.AccountingAllocations.LedgerName</FETCH>
                    <FETCH>AllInventoryEntries.AccountingAllocations.Amount</FETCH>
                    <FETCH>AllInventoryEntries.AccountingAllocations.IsDeemedPositive</FETCH>`
	case "Ledger":
		fetchFields = `
                    <FETCH>Name</FETCH>
                    <FETCH>Parent</FETCH>
                    <FETCH>Guid</FETCH>
                    <FETCH>MasterID</FETCH>
                    <FETCH>AlterID</FETCH>
                    <FETCH>OpeningBalance</FETCH>
                    <FETCH>IsBillWise</FETCH>
                    <FETCH>PartyGSTIn</FETCH>
                    <FETCH>IncomeTaxNumber</FETCH>
                    <FETCH>LEDSTATENAME</FETCH>`
	case "Group":
		fetchFields = `
                    <FETCH>Name</FETCH>
                    <FETCH>Parent</FETCH>
                    <FETCH>IsRevenue</FETCH>
                    <FETCH>Guid</FETCH>
                    <FETCH>MasterID</FETCH>
                    <FETCH>AlterID</FETCH>`
	case "StockItem":
		fetchFields = `
                    <FETCH>Name</FETCH>
                    <FETCH>Parent</FETCH>
                    <FETCH>BaseUnits</FETCH>
                    <FETCH>Guid</FETCH>
                    <FETCH>MasterID</FETCH>
                    <FETCH>AlterID</FETCH>
                    <FETCH>OpeningBalance</FETCH>
                    <FETCH>OpeningValue</FETCH>
                    <FETCH>ClosingBalance</FETCH>
                    <FETCH>ClosingValue</FETCH>`
	default:
		fetchFields = `<FETCH>*</FETCH>`
	}

	return fmt.Sprintf(`<ENVELOPE>
    <HEADER>
        <VERSION>1</VERSION>
        <TALLYREQUEST>Export</TALLYREQUEST>
        <TYPE>Collection</TYPE>
        <ID>%s</ID>
    </HEADER>
    <BODY>
        <DESC>
            <STATICVARIABLES>
                <SVCURRENTCOMPANY>%s</SVCURRENTCOMPANY>
                <SVEXPORTFORMAT>$$SysName:XML</SVEXPORTFORMAT>
            </STATICVARIABLES>
            <TDL>
                <TDLMESSAGE>
                    <COLLECTION NAME="%s">
                        <TYPE>%s</TYPE>%s
                        <FILTER>IncrementalFilter</FILTER>
                    </COLLECTION>
                    <SYSTEM TYPE="Formula" NAME="IncrementalFilter">$AlterID &gt; %d</SYSTEM>
                </TDLMESSAGE>
            </TDL>
        </DESC>
    </BODY>
</ENVELOPE>`, collName, escapedCompany, collName, collectionType, fetchFields, alterID)
}

// BuildVoucherKeysExport constructs the XML payload to query active voucher GUIDs for tombstone deletion checks.
func BuildVoucherKeysExport(companyName, fromDate, toDate string) (string, error) {
	var buf bytes.Buffer
	xml.EscapeText(&buf, []byte(companyName))
	escapedCompany := buf.String()

	if fromDate == "" {
		fromDate = "20250401"
	}

	if toDate == "" {
		toDate = "20260331"
	}

	return fmt.Sprintf(`<ENVELOPE>
    <HEADER>
        <VERSION>1</VERSION>
        <TALLYREQUEST>Export</TALLYREQUEST>
        <TYPE>Collection</TYPE>
        <ID>ProbeAllVoucherKeys</ID>
    </HEADER>
    <BODY>
        <DESC>
            <STATICVARIABLES>
                <SVCURRENTCOMPANY>%s</SVCURRENTCOMPANY>
                <SVEXPORTFORMAT>$$SysName:XML</SVEXPORTFORMAT>
                <SVFROMDATE TYPE="Date">%s</SVFROMDATE>
                <SVTODATE TYPE="Date">%s</SVTODATE>
            </STATICVARIABLES>
            <TDL>
                <TDLMESSAGE>
                    <COLLECTION NAME="ProbeAllVoucherKeys">
                        <TYPE>Voucher</TYPE>
                        <FETCH>Guid</FETCH>
                        <FETCH>MasterID</FETCH>
                    </COLLECTION>
                </TDLMESSAGE>
            </TDL>
        </DESC>
    </BODY>
</ENVELOPE>`, escapedCompany, fromDate, toDate), nil
}

// ParseVoucherKeys parses the Tally XML key-existence response to extract active GUIDs.
func ParseVoucherKeys(body []byte) ([]string, error) {
	if err := CheckTallyError(body); err != nil {
		return nil, err
	}
	normalized := NormalizeTallyXML(body)
	var envelope struct {
		Vouchers []struct {
			GUID string `xml:"GUID"`
		} `xml:"BODY>DATA>COLLECTION>VOUCHER"`
	}
	if err := xml.Unmarshal(normalized, &envelope); err != nil {
		return nil, fmt.Errorf("failed to parse voucher keys XML: %w", err)
	}

	guids := make([]string, 0, len(envelope.Vouchers))
	for _, v := range envelope.Vouchers {
		g := strings.TrimSpace(v.GUID)
		if g != "" {
			guids = append(guids, g)
		}
	}
	return guids, nil
}
