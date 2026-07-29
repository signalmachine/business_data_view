package tallyxml

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"regexp"
	"strings"
)

// DiscoveredCompany represents a company currently open and loaded in Tally Prime.
type DiscoveredCompany struct {
	Name          string
	GUID          string
	CompanyNumber string
	GSTIN         string
	PAN           string
}

// BuildCompanyDiscoveryExport constructs the TDL XML payload to query active loaded companies.
func BuildCompanyDiscoveryExport() ([]byte, error) {
	var b bytes.Buffer
	b.WriteString("<ENVELOPE><HEADER>")
	b.WriteString("<VERSION>1</VERSION>")
	b.WriteString("<TALLYREQUEST>Export</TALLYREQUEST>")
	b.WriteString("<TYPE>Collection</TYPE>")
	b.WriteString("<ID>List of Companies</ID>")
	b.WriteString("</HEADER><BODY><DESC><STATICVARIABLES>")
	b.WriteString("<SVIsSimpleCompany>No</SVIsSimpleCompany>")
	b.WriteString("</STATICVARIABLES><TDL><TDLMESSAGE>")
	b.WriteString("<COLLECTION ISMODIFY=\"No\" ISFIXED=\"No\" ISINITIALIZE=\"Yes\" ISOPTION=\"No\" ISINTERNAL=\"No\" NAME=\"List of Companies\">")
	b.WriteString("<TYPE>Company</TYPE>")
	b.WriteString("<NATIVEMETHOD>Name</NATIVEMETHOD>")
	b.WriteString("<NATIVEMETHOD>GUID</NATIVEMETHOD>")
	b.WriteString("<NATIVEMETHOD>CompanyNumber</NATIVEMETHOD>")
	b.WriteString("<FETCH>GSTIENNO</FETCH>")
	b.WriteString("</COLLECTION>")
	b.WriteString("</TDLMESSAGE></TDL></DESC></BODY></ENVELOPE>")
	return b.Bytes(), nil
}

type discoveredCompanyXML struct {
	NameAttr      string `xml:"NAME,attr"`
	NameElement   string `xml:"NAME"`
	GUID          string `xml:"GUID"`
	CompanyNumber string `xml:"COMPANYNUMBER"`
	GSTIN         string `xml:"GSTIENNO"`
}

// ParseCompanyDiscovery parses the Tally XML response to extract open companies and their metadata.
func ParseCompanyDiscovery(body []byte) ([]DiscoveredCompany, error) {
	if err := CheckTallyError(body); err != nil {
		return nil, err
	}
	normalized := NormalizeTallyXML(body)
	var envelope struct {
		Companies []discoveredCompanyXML `xml:"BODY>DATA>COLLECTION>COMPANY"`
	}
	if err := xml.Unmarshal(normalized, &envelope); err != nil {
		return nil, fmt.Errorf("failed to parse company discovery XML: %w", err)
	}

	results := make([]DiscoveredCompany, 0, len(envelope.Companies))
	for _, item := range envelope.Companies {
		name := strings.TrimSpace(item.NameElement)
		if name == "" {
			name = strings.TrimSpace(item.NameAttr)
		}
		guid := strings.TrimSpace(item.GUID)
		if name == "" && guid == "" {
			continue
		}

		gstin := strings.TrimSpace(item.GSTIN)
		pan := DerivePANFromGSTIN(gstin)

		results = append(results, DiscoveredCompany{
			Name:          name,
			GUID:          guid,
			CompanyNumber: strings.TrimSpace(item.CompanyNumber),
			GSTIN:         gstin,
			PAN:           pan,
		})
	}
	return results, nil
}

// DerivePANFromGSTIN derives the 10-character PAN number from a 15-character Indian GSTIN.
// GSTIN format: 2-digit state code + 10-digit PAN + 3 entity/check characters (e.g. 27AAAAA0000A1Z5 -> AAAAA0000A)
func DerivePANFromGSTIN(gstin string) string {
	gstin = strings.TrimSpace(strings.ToUpper(gstin))
	if len(gstin) == 15 {
		return gstin[2:12]
	}
	return ""
}

var ctrlEntityRegex = regexp.MustCompile(`&#(?:[0-9]|[12][0-9]|3[01]|[xX]0*[0-9a-fA-F]|[xX]0*1[0-9a-fA-F]);`)

// NormalizeTallyXML strips unescaped control character entities and ASCII control bytes (< 0x20)
// to prevent Go xml.Unmarshal from failing on legacy Tally strings.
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

// CheckTallyError inspects Tally XML response headers for <STATUS>0</STATUS> error messages.
func CheckTallyError(body []byte) error {
	var errEnv struct {
		Header struct {
			Status string `xml:"STATUS"`
		} `xml:"HEADER"`
		Body struct {
			Line  string `xml:"LINE"`
			Error string `xml:"ERROR"`
		} `xml:"BODY"`
	}

	if err := xml.Unmarshal(body, &errEnv); err == nil {
		if errEnv.Header.Status == "0" {
			msg := strings.TrimSpace(errEnv.Body.Error)
			if msg == "" {
				msg = strings.TrimSpace(errEnv.Body.Line)
			}
			if msg == "" {
				msg = "unknown Tally gateway error"
			}
			return fmt.Errorf("tally gateway error: %s", msg)
		}
	}
	return nil
}
