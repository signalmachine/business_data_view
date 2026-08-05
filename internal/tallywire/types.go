// Package tallywire defines the shared JSON API data transfer objects (DTOs)
// exchanged between ingestion clients, desktop couriers, and the Cloud Core server.
package tallywire

// LedgerLine represents an individual debit or credit entry on an accounting voucher.
type LedgerLine struct {
	LedgerGUID       string          `json:"ledger_guid"`
	LedgerName       string          `json:"ledger_name"`
	Amount           string          `json:"amount"` // Unsigned positive numeric string
	IsDeemedPositive bool            `json:"is_deemed_positive"`
	Side             string          `json:"side"` // "debit" or "credit"
	Narration        string          `json:"narration,omitempty"`
	BillAllocations  []BillAlloc     `json:"bill_allocations,omitempty"`
	CostCenters      []CostCenter    `json:"cost_centers,omitempty"`
}

// BillAlloc represents a billwise allocation breakdown (New Ref, Agst Ref, Advance, On Account).
type BillAlloc struct {
	BillName     string `json:"bill_name"`
	BillType     string `json:"bill_type"`
	Amount       string `json:"amount"`
	CreditPeriod string `json:"credit_period,omitempty"`
}

// CostCenter represents a cost center allocation on a ledger line.
type CostCenter struct {
	Name     string `json:"name"`
	Category string `json:"category,omitempty"`
	Amount   string `json:"amount"`
}

// InventoryLine represents an inventory movement line on an accounting voucher.
type InventoryLine struct {
	ItemGUID         string       `json:"item_guid"`
	StockItemName    string       `json:"stock_item_name"`
	BilledQty        string       `json:"billed_qty"`
	ActualQty        string       `json:"actual_qty"`
	RateAmount       *string      `json:"rate_amount,omitempty"`
	RateUnit         string       `json:"rate_unit,omitempty"`
	Amount           string       `json:"amount"`
	IsDeemedPositive bool         `json:"is_deemed_positive"`
	BatchAllocations []BatchAlloc `json:"batch_allocations,omitempty"`
}

// BatchAlloc represents a batch and godown allocation for an inventory item.
type BatchAlloc struct {
	BatchName  string  `json:"batch_name"`
	MfgDate    *string `json:"mfg_date,omitempty"`
	ExpiryDate *string `json:"expiry_date,omitempty"`
	ActualQty  string  `json:"actual_qty"`
	BilledQty  string  `json:"billed_qty"`
	Amount     string  `json:"amount"`
	GodownName string  `json:"godown_name,omitempty"`
}

// VoucherEntry represents a full double-entry accounting voucher transaction payload.
type VoucherEntry struct {
	TallyGUID       string          `json:"tally_guid,omitempty"`
	ExternalID      string          `json:"external_id,omitempty"`
	DataSource      string          `json:"data_source,omitempty"` // tally, stripe, shopify, bank_feed, manual
	VoucherNumber   string          `json:"voucher_number"`
	VoucherType     string          `json:"voucher_type"`
	VchDate         string          `json:"vch_date"`
	FiscalYear      string          `json:"fiscal_year"`
	PartyLedger     string          `json:"party_ledger,omitempty"`
	PartyLedgerGUID string          `json:"party_ledger_guid,omitempty"`
	Amount          string          `json:"amount"`
	Narration       string          `json:"narration,omitempty"`
	IsOptional      bool            `json:"is_optional,omitempty"`
	IsPostdated     bool            `json:"is_postdated,omitempty"`
	IsCancelled     bool            `json:"is_cancelled,omitempty"`
	AlterID         int64           `json:"alter_id,omitempty"`
	Metadata        map[string]any  `json:"metadata,omitempty"`
	Lines           []LedgerLine    `json:"lines,omitempty"`
	InventoryLines  []InventoryLine `json:"inventory_lines,omitempty"`
}

// LedgerEntry represents a master ledger definition.
type LedgerEntry struct {
	TallyGUID      string         `json:"tally_guid,omitempty"`
	ExternalID     string         `json:"external_id,omitempty"`
	DataSource     string         `json:"data_source,omitempty"`
	AlterID        int64          `json:"alter_id,omitempty"`
	Name           string         `json:"name"`
	ParentGroup    string         `json:"parent_group"`
	TaxSubtype     *string        `json:"tax_subtype,omitempty"`
	OpeningBalance string         `json:"opening_balance"`
	IsBillwise     bool           `json:"is_billwise"`
	GSTIN          string         `json:"gstin,omitempty"`
	PAN            string         `json:"pan,omitempty"`
	PartyType      string         `json:"party_type,omitempty"`
	State          string         `json:"state,omitempty"`
	Address        string         `json:"address,omitempty"`
	Phone          string         `json:"phone,omitempty"`
	Metadata       map[string]any `json:"metadata,omitempty"`
}

// StockItemEntry represents a master inventory stock item definition.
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
	ClosingBalance string `json:"closing_balance,omitempty"`
	ClosingValue   string `json:"closing_value,omitempty"`
}

// GroupEntry represents a master account group in the chart of accounts hierarchy.
type GroupEntry struct {
	TallyGUID    string `json:"tally_guid,omitempty"`
	AlterID      int64  `json:"alter_id,omitempty"`
	Name         string `json:"name"`
	Parent       string `json:"parent,omitempty"`
	PrimaryGroup string `json:"primary_group,omitempty"`
	IsRevenue    bool   `json:"is_revenue"`
	DataSource   string `json:"data_source,omitempty"`
}

// GodownEntry represents a master warehouse or storage location.
type GodownEntry struct {
	TallyGUID  string `json:"tally_guid,omitempty"`
	AlterID    int64  `json:"alter_id,omitempty"`
	Name       string `json:"name"`
	Parent     string `json:"parent,omitempty"`
	DataSource string `json:"data_source,omitempty"`
}

// MonthlyTotals holds aggregated debit and credit sums for monthly balance reconciliation.
type MonthlyTotals struct {
	Month       string `json:"month"`
	DebitTotal  string `json:"debit_total"`
	CreditTotal string `json:"credit_total"`
}

// CompanyEntry represents a discovered Tally company master and its open availability status.
type CompanyEntry struct {
	TallyGUID     string `json:"tally_guid"`
	DisplayName   string `json:"display_name"`
	CompanyNumber string `json:"company_number,omitempty"`
	GSTIN         string `json:"gstin,omitempty"`
	PAN           string `json:"pan,omitempty"`
	CurrentlyOpen bool   `json:"currently_open"`
}

