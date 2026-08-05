# Part 1 of 3: Priority 1 Fixes (Tally Sync Pipeline)

This covers every confirmed issue in the fetch → parse → ingest path. Part 2 will cover the report-layer fixes (SQL views + Go handler), and Part 3 will cover the `AGENTS.md` rule additions plus the post-fix verification checklist.

---

## Fix 1 — Voucher `IsPostdated` reads the wrong Tally field

**File:** `internal/tallyxml/parser.go`

**Problem:** `ISPOSTDATED` is never fetched from Tally, and the code substitutes `ISOPTIONAL`'s value instead. Real postdated vouchers are never flagged, so `NOT v.is_postdated` filters in the report views fail to exclude them.

**Diff 1 — add the missing struct field:**

```go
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
	IsPostdated   string                `xml:"ISPOSTDATED"` // ADDED
	LedgerEntries []TallyLedgerEntryXML `xml:"ALLLEDGERENTRIES.LIST"`
	InvEntries    []TallyInventoryXML   `xml:"ALLINVENTORYENTRIES.LIST"`
}
```

**Diff 2 — request the field from Tally, in `BuildTDLEnvelope`'s `Voucher` case:**

```go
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
                <FETCH>IsPostdated</FETCH>   <!-- ADDED -->
                <FETCH>IsCancelled</FETCH>
                <FETCH>Narration</FETCH>
                ...
```

**Diff 3 — fix the wire assignment in `StreamParseVouchers`:**

```go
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
    IsOptional:     parseBoolDeemed(v.IsOptional),   // ADDED — was missing entirely
    IsPostdated:    parseBoolDeemed(v.IsPostdated),  // FIXED — was v.IsOptional
    DataSource:     "tally",
    Lines:          lines,
    InventoryLines: invLines,
}
```

**Diff 4 — File:** `internal/tallywire/types.go` — add the missing field to the DTO:

```go
type VoucherEntry struct {
	TallyGUID       string          `json:"tally_guid,omitempty"`
	ExternalID      string          `json:"external_id,omitempty"`
	DataSource      string          `json:"data_source,omitempty"`
	VoucherNumber   string          `json:"voucher_number"`
	VoucherType     string          `json:"voucher_type"`
	VchDate         string          `json:"vch_date"`
	FiscalYear      string          `json:"fiscal_year"`
	PartyLedger     string          `json:"party_ledger,omitempty"`
	PartyLedgerGUID string          `json:"party_ledger_guid,omitempty"`
	Amount          string          `json:"amount"`
	Narration       string          `json:"narration,omitempty"`
	IsOptional      bool            `json:"is_optional,omitempty"`   // ADDED
	IsPostdated     bool            `json:"is_postdated,omitempty"`
	IsCancelled     bool            `json:"is_cancelled,omitempty"`
	AlterID         int64           `json:"alter_id,omitempty"`
	Metadata        map[string]any  `json:"metadata,omitempty"`
	Lines           []LedgerLine    `json:"lines,omitempty"`
	InventoryLines  []InventoryLine `json:"inventory_lines,omitempty"`
}
```

**Note:** `IngestVoucher` (in `internal/store/voucher.go`) wasn't shared during this review — when applying this fix, confirm that function's `INSERT`/`ON CONFLICT` statement actually writes both `is_optional` and `is_postdated` from the wire entry into their respective `tally.vouchers` columns. If it currently only writes one or neither, that INSERT needs updating too.

---

## Fix 2 — `IsRevenue` requested from Tally but dropped by the connector

**File:** `cmd/tally_connector/main.go`, inside `syncMaster`, the `"group"` case

**Problem:** `BuildTDLEnvelope`'s `Group` case correctly requests `<FETCH>IsRevenue</FETCH>`, but the local decode struct never captures it — so `tally.groups.is_revenue` is permanently `FALSE` for every group, in every company.

**Diff:**

```go
case "group":
    type tallyGroupXML struct {
        GUID      string   `xml:"GUID"`
        Name      string   `xml:"NAME"`
        NameList  []string `xml:"NAME.LIST>NAME"`
        LangName  []string `xml:"LANGUAGENAME.LIST>NAME.LIST>NAME"`
        Parent    string   `xml:"PARENT"`
        AlterID   int64    `xml:"ALTERID"`
        IsRevenue string   `xml:"ISREVENUE"`   // ADDED
    }
    type envelope struct {
        Groups []tallyGroupXML `xml:"BODY>DATA>COLLECTION>GROUP"`
    }
    var env envelope
    if err := xmlDecoder.Decode(&env); err != nil {
        return fmt.Errorf("failed to decode tally group XML: %w", err)
    }
    var entries []tallywire.GroupEntry
    for _, g := range env.Groups {
        name := strings.TrimSpace(g.Name)
        if name == "" && len(g.NameList) > 0 {
            name = strings.TrimSpace(g.NameList[0])
        }
        if name == "" && len(g.LangName) > 0 {
            name = strings.TrimSpace(g.LangName[0])
        }
        entries = append(entries, tallywire.GroupEntry{
            TallyGUID: g.GUID,
            Name:      name,
            Parent:    g.Parent,
            AlterID:   g.AlterID,
            IsRevenue: g.IsRevenue == "Yes" || g.IsRevenue == "1",   // ADDED
        })
    }
    jsonBytes, err = json.Marshal(map[string]any{"groups": entries})
    ...
```

No changes needed in `internal/store/ledger.go`'s `IngestGroup` — it already correctly writes `g.IsRevenue` into the `is_revenue` column; the value just never arrived from the connector.

---

## Fix 3 — Ledger opening-balance parse errors silently swallowed

**File:** `internal/store/ledger.go`, in `IngestLedger`

**Problem:** On a parse failure, the error is discarded and the raw, unconverted Tally string is passed straight into a `NUMERIC(28,10)` bind parameter — which then fails at the database layer with no useful diagnostic, and (per Fix 4 below) can abort an entire batch.

**Diff:**

```go
func IngestLedger(ctx context.Context, db DBTX, companyID uuid.UUID, l tallywire.LedgerEntry) error {
	dataSource := l.DataSource
	if dataSource == "" {
		dataSource = "tally"
	}
	rawID := l.TallyGUID
	if rawID == "" {
		rawID = l.Name
	}
	ledgerGUID := ResolveUUID(dataSource, rawID)

	partyType := l.PartyType
	if partyType == "" && (l.ParentGroup == "Sundry Debtors" || l.ParentGroup == "Sundry Creditors") {
		partyType = "Regular"
	}

	// BEFORE:
	// opBal := l.OpeningBalance
	// if parsed, err := tallyxml.ParseTallyOpeningOrClosingBalance(opBal); err == nil {
	//     opBal = parsed
	// }

	// AFTER:
	opBal := l.OpeningBalance
	if opBal != "" {
		parsed, err := tallyxml.ParseTallyOpeningOrClosingBalance(opBal)
		if err != nil {
			return fmt.Errorf("ledger %q (guid %s): failed to parse opening balance %q: %w", l.Name, l.TallyGUID, l.OpeningBalance, err)
		}
		opBal = parsed
	} else {
		opBal = "0.00"
	}

	_, err := db.Exec(ctx, `
		INSERT INTO tally.ledgers (
			company_id, ledger_guid, data_source, alter_id, name, parent_group,
			tax_subtype, opening_balance, is_billwise, gstin, pan, party_type, state, address, phone
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15)
		ON CONFLICT (company_id, ledger_guid) DO UPDATE
		SET data_source = EXCLUDED.data_source, name = EXCLUDED.name, parent_group = EXCLUDED.parent_group,
			tax_subtype = EXCLUDED.tax_subtype, alter_id = EXCLUDED.alter_id,
			opening_balance = EXCLUDED.opening_balance, is_billwise = EXCLUDED.is_billwise,
			gstin = EXCLUDED.gstin, pan = EXCLUDED.pan, party_type = EXCLUDED.party_type, state = EXCLUDED.state,
			address = EXCLUDED.address, phone = EXCLUDED.phone,
			is_deleted = FALSE, deleted_at = NULL
		WHERE (EXCLUDED.data_source = 'tally' AND EXCLUDED.alter_id > tally.ledgers.alter_id)
		   OR (EXCLUDED.data_source != 'tally')
	`, companyID, ledgerGUID, dataSource, l.AlterID, l.Name, l.ParentGroup,
		l.TaxSubtype, opBal, l.IsBillwise, l.GSTIN, l.PAN, partyType, l.State, l.Address, l.Phone)
	return err
}
```

---

## Fix 4 — Master ingestion needs per-record savepoint isolation

**File:** `internal/handler/ingestion.go`

**Problem:** `PostLedgers`, `PostGroups`, `PostStockItems`, `PostGodowns` each wrap their entire batch in a single `WithTenantTx`. One bad record (e.g. the exact parse failure Fix 3 now surfaces loudly instead of silently) aborts and rolls back every other valid record in that sync cycle. `PostVouchers` already does this correctly — this brings the other four handlers in line with that existing pattern.

**Diff — example for `PostLedgers` (apply the identical pattern to `PostGroups`, `PostStockItems`, `PostGodowns`):**

```go
func PostLedgers(pool *pgxpool.Pool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		companyID, ok := ctx.Value(auth.CompanyIDKey).(uuid.UUID)
		if !ok {
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}

		r.Body = http.MaxBytesReader(w, r.Body, 8<<20)

		var payload struct {
			Ledgers []tallywire.LedgerEntry `json:"ledgers"`
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			http.Error(w, "Invalid payload", http.StatusBadRequest)
			return
		}

		if pool == nil {
			http.Error(w, "Internal server error", http.StatusInternalServerError)
			return
		}

		tx, err := pool.Begin(ctx)
		if err != nil {
			log.Printf("[Post Ledgers Error]: %v", err)
			http.Error(w, "Internal server error", http.StatusInternalServerError)
			return
		}
		defer tx.Rollback(ctx)

		if _, err := tx.Exec(ctx, "SELECT set_config('app.company_id', $1, true)", companyID.String()); err != nil {
			log.Printf("[Tenant Tx Error]: %v", err)
			http.Error(w, "Internal server error", http.StatusInternalServerError)
			return
		}

		type rejectedItem struct {
			Name   string `json:"name"`
			Reason string `json:"reason"`
		}
		var rejected []rejectedItem
		results := make(map[string]int)
		var maxAlterID int64

		for _, l := range payload.Ledgers {
			spTx, err := tx.Begin(ctx)
			if err != nil {
				log.Printf("[Savepoint Error]: %v", err)
				http.Error(w, "Internal server error", http.StatusInternalServerError)
				return
			}

			if err := store.IngestLedger(ctx, spTx, companyID, l); err != nil {
				_ = spTx.Rollback(ctx)
				log.Printf("[Ledger Ingest Error] %q: %v", l.Name, err)
				rejected = append(rejected, rejectedItem{Name: l.Name, Reason: err.Error()})
				results["rejected"]++
				continue
			}
			if err := spTx.Commit(ctx); err != nil {
				log.Printf("[Savepoint Commit Error] %q: %v", l.Name, err)
				rejected = append(rejected, rejectedItem{Name: l.Name, Reason: "savepoint commit failure"})
				results["rejected"]++
				continue
			}

			results["upserted"]++
			if l.AlterID > maxAlterID {
				maxAlterID = l.AlterID
			}
		}

		if maxAlterID > 0 {
			if err := store.SetCursor(ctx, tx, companyID, "ledger", maxAlterID); err != nil {
				log.Printf("[Set Cursor Error]: %v", err)
				http.Error(w, "Failed to update sync cursor", http.StatusInternalServerError)
				return
			}
		}

		if err := tx.Commit(ctx); err != nil {
			log.Printf("[Tx Commit Error]: %v", err)
			http.Error(w, "Internal server error", http.StatusInternalServerError)
			return
		}

		recordMasterSyncRun(ctx, pool, companyID, len(payload.Ledgers), maxAlterID)
		updateCompanyLastSyncedAt(ctx, pool, companyID)

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{
			"status":   "success",
			"results":  results,
			"rejected": rejected,
			"cursor":   maxAlterID,
		})
	}
}
```

Apply the identical structural change — savepoint-per-record, `rejected` collection, `results` map — to `PostGroups`, `PostStockItems`, and `PostGodowns`, swapping in the corresponding `store.Ingest*` call and identifier field (`g.Name`, `s.Name`, `godown.Name`).

# Consolidated Deliverable — Part 2 of 3: Report-Layer Fixes

Two confirmed issues here, both traced to real data from your production company. Part 3 will close out with the `AGENTS.md` rule additions and the post-fix verification checklist.

---

## Fix 5 — `reports.group_hierarchy` anchors on Tally's literal root instead of the reporting-category groups

**File:** wherever `reports.group_hierarchy` is defined — currently `0002_reporting_views.up.sql`. Apply as a new migration (e.g. `0009_fix_group_hierarchy_anchor.up.sql`), don't edit the old migration file in place.

**Confirmed root cause:** Tally exports a real master group literally named `"Primary"` with a blank `parent`. Every actual reporting category (Sales Accounts, Direct Expenses, etc.) has `parent = 'Primary'` — pointing at that literal root, not at nothing. The CTE's base case only recognized blank/NULL parents, so only the literal `"Primary"` group anchored; every real category only entered the result via the recursive branch, inheriting `root_primary_group = 'Primary'` from its parent instead of resolving to itself. Verified against your data: `Sales Accounts`, `Purchase Accounts`, `Direct Expenses`, `Indirect Expenses`, `Indirect Incomes` all showed `root_primary_group = 'Primary'` in `reports.group_hierarchy`. This single bug explained both the empty P&L (filter `IN ('Sales Accounts', ...)` never matched) and the wrong balance sheet split (filter `NOT IN (...)` let revenue/expense ledgers leak into the balance sheet).

**Migration file — `0009_fix_group_hierarchy_anchor.up.sql`:**

```sql
CREATE OR REPLACE VIEW reports.group_hierarchy WITH (security_invoker = true) AS
WITH RECURSIVE gh AS (
    SELECT
        company_id,
        name AS group_name,
        parent AS parent_group,
        COALESCE(primary_group, name) AS root_primary_group,
        is_revenue,
        1 AS depth
    FROM tally.groups
    WHERE parent IS NULL OR parent = '' OR LOWER(parent) = 'primary' OR primary_group IS NOT NULL

    UNION ALL

    SELECT
        g.company_id,
        g.name AS group_name,
        g.parent AS parent_group,
        gh.root_primary_group,
        g.is_revenue OR gh.is_revenue,
        gh.depth + 1
    FROM tally.groups g
    JOIN gh ON g.company_id = gh.company_id AND g.parent = gh.group_name
)
SELECT DISTINCT ON (company_id, group_name)
    company_id,
    group_name,
    parent_group,
    root_primary_group,
    is_revenue
FROM gh
ORDER BY company_id, group_name, depth ASC;
```

**Only change from the original:** `LOWER(parent) = 'primary'` added to the base-case `WHERE` clause. This makes every real category group anchor at `depth = 1` with `root_primary_group` equal to its own name. Each category also still gets produced a second time via the recursive branch (inheriting `'Primary'` from the literal root at `depth = 2`), but the existing `DISTINCT ON (company_id, group_name) ORDER BY depth ASC` already resolves that ambiguity correctly — it keeps the `depth = 1` self-classified row over the `depth = 2` inherited one. No other view needs to change; `reports.pnl` and `reports.balance_sheet` both consume `group_hierarchy` as-is and will pick up the fix automatically once this view is corrected.

**Matching down-migration — `0009_fix_group_hierarchy_anchor.down.sql`:**

```sql
CREATE OR REPLACE VIEW reports.group_hierarchy WITH (security_invoker = true) AS
WITH RECURSIVE gh AS (
    SELECT
        company_id,
        name AS group_name,
        parent AS parent_group,
        COALESCE(primary_group, name) AS root_primary_group,
        is_revenue,
        1 AS depth
    FROM tally.groups
    WHERE parent IS NULL OR parent = '' OR primary_group IS NOT NULL

    UNION ALL

    SELECT
        g.company_id,
        g.name AS group_name,
        g.parent AS parent_group,
        gh.root_primary_group,
        g.is_revenue OR gh.is_revenue,
        gh.depth + 1
    FROM tally.groups g
    JOIN gh ON g.company_id = gh.company_id AND g.parent = gh.group_name
)
SELECT DISTINCT ON (company_id, group_name)
    company_id, group_name, parent_group, root_primary_group, is_revenue
FROM gh
ORDER BY company_id, group_name, depth ASC;
```

---

## Fix 6 — Trial balance / balance sheet missing opening stock

**File:** same migration file as Fix 5, or a separate one — `0010_add_opening_stock_to_reports.up.sql`

**Confirmed root cause:** Tally derives Opening Stock from stock-item valuation, not from a ledger balance — the "Stock-in-Hand" ledger typically carries `0` as its own `OPENINGBALANCE`. Verified: `tally.ledgers` had zero rows matching `%stock%`, while `SUM(tally.stock_items.opening_value)` returned `₹581,361.48` for the same company. `IngestStockItem` stores this correctly already — no report view ever reads `tally.stock_items`.

**Migration:**

```sql
CREATE OR REPLACE VIEW reports.trial_balance WITH (security_invoker = true) AS
SELECT
    l.company_id, l.ledger_guid, l.name AS ledger_name, l.parent_group,
    l.opening_balance,
    COALESCE(SUM(CASE WHEN v.voucher_guid IS NOT NULL AND vl.side = 'debit' THEN vl.amount ELSE 0 END), 0) AS total_debit,
    COALESCE(SUM(CASE WHEN v.voucher_guid IS NOT NULL AND vl.side = 'credit' THEN vl.amount ELSE 0 END), 0) AS total_credit,
    l.opening_balance
      + COALESCE(SUM(CASE WHEN v.voucher_guid IS NOT NULL AND vl.side = 'debit' THEN vl.amount
                          WHEN v.voucher_guid IS NOT NULL AND vl.side = 'credit' THEN -vl.amount ELSE 0 END), 0) AS closing_balance
FROM tally.ledgers l
LEFT JOIN tally.voucher_lines vl ON vl.company_id = l.company_id AND vl.ledger_guid = l.ledger_guid
LEFT JOIN tally.vouchers v ON v.company_id = vl.company_id AND v.voucher_guid = vl.voucher_guid
 AND NOT v.is_deleted AND NOT v.is_cancelled AND NOT v.is_optional AND NOT v.is_scenario AND NOT v.is_postdated
WHERE NOT l.is_deleted
GROUP BY l.company_id, l.ledger_guid, l.name, l.parent_group, l.opening_balance

UNION ALL

SELECT
    s.company_id,
    gen_random_uuid() AS ledger_guid,
    'Stock-in-Hand (Opening)' AS ledger_name,
    'Current Assets' AS parent_group,
    SUM(s.opening_value) AS opening_balance,
    0::numeric AS total_debit,
    0::numeric AS total_credit,
    SUM(s.opening_value) AS closing_balance
FROM tally.stock_items s
WHERE NOT s.is_deleted
GROUP BY s.company_id
HAVING SUM(s.opening_value) <> 0;
```

```sql
CREATE OR REPLACE VIEW reports.balance_sheet WITH (security_invoker = true) AS
SELECT
    l.company_id, l.ledger_guid, l.name AS ledger_name, l.parent_group,
    COALESCE(gh.root_primary_group, l.parent_group) AS primary_group,
    l.opening_balance
      + COALESCE(SUM(CASE WHEN v.voucher_guid IS NOT NULL AND vl.side = 'debit' THEN vl.amount
                          WHEN v.voucher_guid IS NOT NULL AND vl.side = 'credit' THEN -vl.amount ELSE 0 END), 0) AS closing_balance
FROM tally.ledgers l
LEFT JOIN reports.group_hierarchy gh ON l.company_id = gh.company_id AND l.parent_group = gh.group_name
LEFT JOIN tally.voucher_lines vl ON vl.company_id = l.company_id AND vl.ledger_guid = l.ledger_guid
LEFT JOIN tally.vouchers v ON v.company_id = vl.company_id AND v.voucher_guid = vl.voucher_guid
 AND NOT v.is_deleted AND NOT v.is_cancelled AND NOT v.is_optional AND NOT v.is_scenario AND NOT v.is_postdated
WHERE NOT l.is_deleted
  AND (
      COALESCE(gh.root_primary_group, l.parent_group) NOT IN ('Sales Accounts', 'Purchase Accounts', 'Direct Expenses', 'Indirect Expenses', 'Direct Incomes', 'Indirect Incomes')
      AND COALESCE(gh.is_revenue, FALSE) = FALSE
  )
GROUP BY l.company_id, l.ledger_guid, l.name, l.parent_group, COALESCE(gh.root_primary_group, l.parent_group), l.opening_balance

UNION ALL

SELECT
    s.company_id,
    gen_random_uuid() AS ledger_guid,
    'Stock-in-Hand (Opening)' AS ledger_name,
    'Current Assets' AS parent_group,
    'Current Assets' AS primary_group,
    SUM(s.opening_value) AS closing_balance
FROM tally.stock_items s
WHERE NOT s.is_deleted
GROUP BY s.company_id
HAVING SUM(s.opening_value) <> 0;
```

**Caveat to flag to yourself, not a bug:** this surfaces only the _opening_ stock valuation as a static figure — it won't move during the year unless you separately build stock revaluation logic. That's inherent to how Tally treats closing stock as a period-end manual adjustment, not something derived from voucher-level movements. Worth a deliberate follow-up decision later, not part of this fix.

---

## Fix 7 — `reports_financial.go` duplicates classification logic with a silent sign-guessing fallback

**File:** `internal/handler/reports_financial.go`

**Confirmed problem:** Once Fix 5 makes `primary_group` trustworthy, the Go handler still doesn't use it reliably — `BalanceSheet` has a fallback (`if !isAsset && !isExplicitLiability && amtDec.Sign() > 0 { isAsset = true }`) that silently guesses classification by sign for any unmatched group, and `PnL`'s `default` case does the same, directly polluting Gross Profit / Net Profit. These are defense-in-depth risks — after Fix 5, they should rarely fire, but if they ever do (a genuinely novel Tally group name, a data entry quirk), they'll fail silently rather than surfacing a diagnosable gap.

**Diff — `PnL` handler, replace the classification `switch`:**

```go
// BEFORE: had a "default" case that guessed classification by sign.
// AFTER: unmatched groups are logged and excluded, not silently guessed.

for _, item := range items {
    var amtDec apd.Decimal
    if d, cond, err := apd.NewFromString(item.NetAmount); err == nil && !cond.Any() {
        amtDec = *d
    }
    pg := strings.TrimSpace(item.PrimaryGroup)

    switch pg {
    case "Sales Accounts", "Direct Incomes", "Indirect Incomes":
        salesItems = append(salesItems, pnlSectionItemDTO{Name: item.LedgerName, ParentGroup: item.ParentGroup, Amount: formatAmountDec(&amtDec)})
        _, _ = apdCtx.Add(&salesTotalDec, &salesTotalDec, &amtDec)
    case "Purchase Accounts", "Direct Expenses":
        cogsItems = append(cogsItems, pnlSectionItemDTO{Name: item.LedgerName, ParentGroup: item.ParentGroup, Amount: formatAmountDec(&amtDec)})
        _, _ = apdCtx.Add(&cogsTotalDec, &cogsTotalDec, &amtDec)
    case "Indirect Expenses":
        indirectItems = append(indirectItems, pnlSectionItemDTO{Name: item.LedgerName, ParentGroup: item.ParentGroup, Amount: formatAmountDec(&amtDec)})
        _, _ = apdCtx.Add(&indirectTotalDec, &indirectTotalDec, &amtDec)
    default:
        // reports.pnl's own WHERE clause should already exclude anything not in the
        // 6 recognized categories (or flagged is_revenue). Reaching here means the SQL
        // view and this handler have drifted out of sync — surface it loudly instead
        // of guessing classification by sign.
        log.Printf("[PnL Warning] unrecognized primary_group %q for ledger %q (company row present in reports.pnl but not classified) — excluded from P&L, please investigate", pg, item.LedgerName)
    }
}
```

**Diff — `BalanceSheet` handler, replace the classification block:**

```go
// BEFORE: had a sign-based fallback ("if !isAsset && !isExplicitLiability && amtDec.Sign() > 0 { isAsset = true }")
// AFTER: explicit liability allowlist; unmatched groups logged and defaulted to Asset with a visible warning, not silently guessed.

for _, item := range items {
    var amtDec apd.Decimal
    if d, cond, err := apd.NewFromString(item.ClosingBalance); err == nil && !cond.Any() {
        amtDec = *d
    }
    pg := strings.TrimSpace(item.PrimaryGroup)

    isLiability := pg == "Capital Account" || pg == "Current Liabilities" || pg == "Loans (Liability)" ||
        pg == "Secured Loans" || pg == "Unsecured Loans" || pg == "Sundry Creditors" ||
        pg == "Duties & Taxes" || pg == "Provisions" || pg == "Bank OD A/c" || pg == "Bank OCC A/c"

    isKnownAsset := pg == "Current Assets" || pg == "Fixed Assets" || pg == "Investments" ||
        pg == "Bank Accounts" || pg == "Cash-in-Hand" || pg == "Stock-in-hand" ||
        pg == "Loans & Advances (Asset)" || pg == "Sundry Debtors" || pg == "Deposits (Asset)" ||
        pg == "Misc. Expenses (ASSET)" || pg == "Branch / Divisions"

    if !isLiability && !isKnownAsset {
        log.Printf("[Balance Sheet Warning] unrecognized primary_group %q for ledger %q — defaulting to Asset, please verify against Tally's chart of accounts", pg, item.LedgerName)
    }

    absAmt := apd.New(0, 0)
    absAmt.Abs(&amtDec)
    if isLiability {
        liabilities = append(liabilities, bsItemDTO{Name: item.LedgerName, Amount: formatAmountDec(absAmt)})
        _, _ = apdCtx.Add(&totalLiabilitiesDec, &totalLiabilitiesDec, absAmt)
    } else {
        assets = append(assets, bsItemDTO{Name: item.LedgerName, Amount: formatAmountDec(absAmt)})
        _, _ = apdCtx.Add(&totalAssetsDec, &totalAssetsDec, absAmt)
    }
}
```

**Why "default to Asset with a loud log" rather than excluding entirely for the balance sheet:** unlike P&L (where excluding an unmatched row is safe — it just doesn't count toward profit), silently dropping a ledger from the balance sheet would break the fundamental accounting identity (Assets = Liabilities + Equity) in a way that's harder to notice than a wrong classification. Keeping it visible-but-logged means the imbalance check (`IsBalanced`/`ImbalanceAmount`, already computed later in the same handler) will catch it if the guess is wrong, and the log line tells you exactly which ledger to investigate.

---

Part 3 (final) will cover the `AGENTS.md` rule additions (43–49, incorporating everything confirmed across this whole review) and the post-fix verification checklist to confirm convergence against Tally's own reports.

# Consolidated Deliverable — Part 3 of 3: AGENTS.md Rule Additions + Post-Fix Verification Checklist

---

## AGENTS.md Rule Additions (43–49)

Add these to the end of the existing 42-rule document, same format/tone as the originals. Each is traceable to a specific confirmed bug from this review, not speculative.

---

### 43. TDL Fetch/Struct Parity (Connector XML Mapping)

- **Every `<FETCH>` Field Requested MUST Have a Corresponding Struct Field, and Vice Versa:**
  Whenever `BuildTDLEnvelope` (or any TDL request builder) adds a `<FETCH>FieldName</FETCH>` entry for a collection type, the corresponding XML-decoding struct in `cmd/tally_connector` (e.g. `tallyLedgerXML`, `tallyGroupXML`, `tallyStockItemXML`) MUST declare a matching field with the correct `xml:"TAG"` tag, and that field MUST be copied into the outgoing `tallywire.*Entry` DTO. A field requested via `FETCH` but never captured in the decode struct is a silent data-loss bug — Tally returns the value, Go discards it, and no error surfaces anywhere in the pipeline.
  - **Mandatory Review Checklist:** Any PR that adds or modifies a `<FETCH>` list in `BuildTDLEnvelope` MUST be reviewed against the matching decode struct in the same diff. A `FETCH` addition without a corresponding struct field addition is a blocking defect.
  - **Root Cause Reference:** This exact gap caused `IsRevenue` to be requested from Tally's `Group` collection but never captured in `tallyGroupXML`, leaving `tally.groups.is_revenue` permanently `FALSE` for every company.

### 44. Master Data Ingestion MUST Use Per-Record Savepoint Isolation

- **No Whole-Batch Rollback on a Single Bad Master Record:**
  Ingestion handlers for `ledgers`, `groups`, `stock_items`, and `godowns` MUST isolate each record in its own savepoint (`spTx := tx.Begin(ctx)`), exactly as `handlePostVouchers` already does, rather than wrapping the entire incoming batch in one `WithTenantTx` closure. A single malformed record (e.g. an unparseable opening balance string) previously aborted and rolled back every other valid record in that sync batch — silently discarding an entire cycle's worth of otherwise-correct master data with only a generic error log line.
  - Rejected records MUST be collected and returned to the caller (mirroring the `rejected []rejectedItem` pattern in `PostVouchers`) so partial-batch failures are visible in the sync response, not just in server logs.

### 45. Decimal Parse Success MUST Gate Value Substitution, Not Silently Fall Back to Raw Input

- **Extending Rule 5 — the "optimistic reassignment" anti-pattern:**
  Code of the form `if parsed, err := ParseX(raw); err == nil { value = parsed }` (no `else` branch) is a Rule 5 violation even though it superficially checks `err`. On failure, `value` silently retains the **unconverted raw string** and is passed downstream (e.g. directly into a `NUMERIC` bind parameter), rather than the error being propagated. This differs from outright discarding `err` (`_, _ = ParseX(raw)`) only in that the bug is harder to spot in review — the `err` variable is checked, just not acted on. Any conditional reassignment on parse success MUST have a corresponding failure branch that returns the error to the caller; there is no valid case where continuing with an unparsed, unvalidated raw string is preferable to failing the record explicitly.
  - **Root Cause Reference:** `IngestLedger`'s opening-balance parsing exhibited exactly this pattern, silently passing a malformed raw Tally string into a `NUMERIC(28,10)` bind parameter on parse failure.

### 46. Reporting Views MUST Enumerate All GAAP-Relevant Source Tables, Not Just `tally.ledgers`

- **No Financial Statement View May Assume All Balance-Sheet-Relevant Data Lives on a Ledger Row:**
  Not all financial figures Tally reports originate from `tally.ledgers.opening_balance` — inventory valuation (`tally.stock_items.opening_value`/`opening_balance`) is a documented exception: Tally computes Opening/Closing Stock from stock item valuation, not from a ledger balance, so the "Stock-in-Hand" ledger frequently carries `0` in its own `OPENINGBALANCE` export. Any new or modified `reports.*` view claiming to represent a complete Trial Balance, Balance Sheet, or P&L (Trading Account section) MUST be checked against the full list of tables in `## 3.1 PostgreSQL Schemas & Tables` that hold GAAP-relevant balances, not just `tally.ledgers`, before being considered complete. When adding a new source table to a report view via `UNION ALL` or a join, document in a comment which Tally concept it represents and why it doesn't originate from a ledger row.
  - **Root Cause Reference:** `reports.trial_balance` and `reports.balance_sheet` never joined `tally.stock_items`, making a confirmed non-zero opening stock value (₹581,361.48 in one production company) invisible in both statements despite being correctly stored.

### 47. Tally Master-Data Export Quirks MUST Be Documented Inline, Not Rediscovered

- **Known Tally XML Export Conventions Require a Reference Comment at the Point of Use:**
  Tally's XML export has non-obvious, undocumented-by-Tally conventions that materially affect correctness and are easy to get wrong silently (no error thrown, just wrong classification/values). At minimum, the following MUST be documented with an inline comment at the parsing/query site, not left implicit:
  - **Reserved root account groups export `<PARENT>Primary</PARENT>`** — a literal group named `"Primary"` exists in Tally's own master data with a blank parent; every real reporting category (Sales Accounts, Current Assets, etc.) has `parent = "Primary"`, not a blank parent itself. Any hierarchy-resolution logic (e.g. `reports.group_hierarchy`) MUST anchor on `LOWER(parent) = 'primary'` in addition to blank/NULL, or every category will collapse into `"Primary"` instead of resolving to itself.
  - **Debit/Credit sign convention on `OPENINGBALANCE`/`CLOSINGBALANCE`:** a negative value or `Dr` suffix means a debit balance (store as positive per this app's convention); a positive value or `Cr` suffix means a credit balance (store as negative). This is already correctly implemented in `ParseTallyOpeningOrClosingBalance` — the requirement here is that any _new_ code parsing a similar Tally balance field must reuse this function rather than reimplementing the sign logic independently.
  - Any additional quirks discovered during future debugging (e.g. the `ISOPTIONAL` vs `ISPOSTDATED` conflation found in this review) MUST be added to this rule as they're found, so they aren't rediscovered by the next engineer via a production data mismatch.
  - **Root Cause Reference:** The `parent = 'Primary'` quirk was the direct cause of both an empty P&L and an incorrect Balance Sheet Asset/Liability split, confirmed via production data from a live company before the fix in Rule 46's companion SQL change.

### 48. Schema Scaffolding Without Application Logic MUST Be Flagged, Not Left Silent

- **No Undocumented Dormant Schema:**
  Tables, columns, or enum values added to a migration in anticipation of a feature (e.g. `tally.fiscal_year_sync_state`, `tally.sync_run_fiscal_years`, `run_type = 'backfill'`) that have **no corresponding read or write path anywhere in the Go codebase** MUST be flagged with a `-- SCAFFOLDING: not yet implemented, see <ticket/issue>` comment in the migration file at the time they're added, or removed if the feature was abandoned. Silent schema-application drift (schema implies a capability that doesn't exist) misleads future engineers investigating data-completeness bugs into assuming a safety mechanism is active when it isn't — as happened when `is_fully_backfilled` was initially suspected as a root cause of a trial balance mismatch before being ruled out by inspection during this review.

### 49. Single Source of Truth for Financial Classification — No Duplicate Category Logic Across Layers

- **Ledger Classification MUST Be Computed in Exactly One Layer:**
  Classification of a ledger into Balance Sheet sections (Asset/Liability) or P&L sections (Revenue/COGS/Expense) MUST be computed once, in the `reports.*` SQL views, and MUST NOT be independently re-derived via string matching, sign-based heuristics, or `switch` statements in Go handlers or Svelte components. Downstream layers MUST consume the already-classified `primary_group`/section field from the view's output for bucketing only — never reclassify.
  - **No Silent Sign-Based Fallbacks:** Code of the form `if !matchedAnyCategory && amount.Sign() > 0 { classifyAsX }` is forbidden. A ledger whose classification can't be resolved MUST either be excluded with a visible log warning, or (preferably) trigger investigation into why the SQL view's own classification logic didn't already cover it — a positive or negative balance is not a reliable signal of Asset vs. Liability or Revenue vs. Expense category membership.
  - **Category String Literals MUST Not Be Duplicated Across Layers:** The set of reserved Tally category names (e.g. `'Sales Accounts'`, `'Direct Expenses'`, etc.) currently appears hardcoded independently in `reports.pnl`'s `WHERE` clause, `reports.balance_sheet`'s `WHERE` clause, and `internal/handler/reports_financial.go`'s Go `switch` statements. Any future change to this category list MUST be applied to all locations atomically in the same PR, or — better — centralized into a single lookup (e.g. a `tally.report_category_map` table or a shared Go constant referenced by a code-generation step for the SQL) so drift becomes structurally impossible rather than a manual-sync discipline.
  - **Root Cause Reference:** `internal/handler/reports_financial.go`'s `BalanceSheet` and `PnL` handlers both contained sign-based fallback classification, confirmed as a live risk independent of the `reports.group_hierarchy` anchor bug (Rule 47) — even after the SQL-level fix, any future unmatched group would have been silently misclassified rather than flagged.

---

## Post-Fix Verification Checklist

Run these in order after applying Part 1 and Part 2's fixes and triggering a fresh sync cycle. Each step ties back to a specific fix.

### Step 1 — Confirm the group hierarchy fix (Fix 5) resolved correctly

```sql
SELECT group_name, root_primary_group
FROM reports.group_hierarchy
WHERE company_id = '454b0780-085e-474c-b134-544a4cde9782'
  AND group_name IN ('Sales Accounts','Purchase Accounts','Direct Expenses','Indirect Expenses','Indirect Incomes')
ORDER BY 1;
```

**Expected:** `root_primary_group` now equals `group_name` for each row, no longer `'Primary'`.

### Step 2 — Confirm P&L now returns data

```sql
SELECT company_id, count(*), SUM(net_amount::numeric)
FROM reports.pnl
WHERE company_id = '454b0780-085e-474c-b134-544a4cde9782'
GROUP BY 1;
```

**Expected:** Non-zero row count (you already confirmed 33 revenue/expense ledgers exist for this company — expect to see them represented).

### Step 3 — Confirm balance sheet no longer includes P&L-category ledgers

```sql
SELECT ledger_name, primary_group
FROM reports.balance_sheet
WHERE company_id = '454b0780-085e-474c-b134-544a4cde9782'
  AND primary_group IN ('Sales Accounts','Purchase Accounts','Direct Expenses','Indirect Expenses','Direct Incomes','Indirect Incomes');
```

**Expected:** Zero rows. If any appear, the balance sheet's exclusion filter still has a gap.

### Step 4 — Confirm opening stock now appears (Fix 6)

```sql
SELECT ledger_name, opening_balance, closing_balance
FROM reports.trial_balance
WHERE company_id = '454b0780-085e-474c-b134-544a4cde9782'
  AND ledger_name = 'Stock-in-Hand (Opening)';
```

**Expected:** One row, with `opening_balance` matching the previously confirmed `₹581,361.48` (or the current live figure).

### Step 5 — Reconcile trial balance grand total against Tally itself

This is the real convergence test. Pick the same "as of" date in both systems:

```sql
SELECT SUM(total_debit::numeric) AS grand_total_debit, SUM(total_credit::numeric) AS grand_total_credit
FROM reports.trial_balance
WHERE company_id = '454b0780-085e-474c-b134-544a4cde9782';
```

Open Tally Prime's own Trial Balance report for the same company, same date, and compare the grand totals by eye. **Expected:** they match (or are within a small, explainable rounding tolerance). If they still diverge, the next debugging step is isolating _which_ ledger(s) differ — compare per-ledger `closing_balance` in `reports.trial_balance` against Tally's ledger-wise trial balance, sorted by largest absolute difference first.

### Step 6 — Confirm balance sheet balances (Assets = Liabilities + Equity)

```sql
-- After Step 5's Fix 7 changes, hit the actual API endpoint or re-run the equivalent handler logic —
-- the balance sheet response's own `is_balanced` / `imbalance_amount` fields should now read TRUE / 0.
```

Check the `/api/v1/reports/balance-sheet` response for the test company. **Expected:** `"is_balanced": true`, `"imbalance_amount": "0.00"`. If not balanced, check server logs for any `[Balance Sheet Warning] unrecognized primary_group` lines introduced by Fix 7 — those pinpoint exactly which ledger's classification needs attention, rather than requiring you to re-diagnose from scratch.

### Step 7 — Confirm postdated voucher exclusion (Fix 1)

```sql
SELECT count(*) FROM tally.vouchers WHERE company_id = '454b0780-085e-474c-b134-544a4cde9782' AND is_postdated = TRUE;
```

**Expected:** Non-zero if the company genuinely has postdated vouchers in Tally (previously this would always have read `0` due to the field-mapping bug). Cross-check a few of these voucher dates against "today" — they should be dated in the future relative to the sync date.

### Step 8 — Confirm master sync resilience (Fix 4)

Manually corrupt one test ledger's opening balance in a way that would fail parsing (or wait for a natural occurrence), and confirm via the sync response JSON that only that one record appears in `"rejected"`, while the rest of the batch's `"results"` count reflects successful upserts — rather than the whole batch silently vanishing.

### Step 9 — Confirm `IsRevenue` now populates (Fix 2)

```sql
SELECT primary_group, is_revenue, count(*)
FROM tally.groups
WHERE company_id = '454b0780-085e-474c-b134-544a4cde9782'
GROUP BY 1, 2
ORDER BY 1;
```

**Expected:** At least some groups now show `is_revenue = true` (previously all `false` regardless of Tally's actual data), for whichever groups Tally itself flags as revenue-type.

## IMPORTANT NOTES - Consider it along witht he main implementation above

## The opening balance issue

There are two real gaps worth flagging in the above fix before you treat this as fully resolved.

**Fix 6 addresses the reported symptom — opening stock value being invisible in the reports — and should make the numbers converge for the specific company we tested against.** But there are two things I should have caught and want to correct now, rather than let you discover them later.

## Gap 1: We never actually confirmed _why_ no Stock-in-Hand ledger exists in `tally.ledgers`

Go back to the exact query result from earlier:

```sql
SELECT name, parent_group, opening_balance FROM tally.ledgers
WHERE parent_group ILIKE '%stock%' OR name ILIKE '%stock%';
-- (0 rows)
```

I originally framed this as confirming "Tally exports Stock-in-Hand's opening balance as `0`, because it derives that value from stock valuation, not a ledger balance." But that's not quite what the query showed. **Zero rows means no ledger matching that name pattern exists in `tally.ledgers` at all for this company** — not that a Stock-in-Hand ledger exists with `opening_balance = 0`. If it existed with a zero balance, the query would have returned one row showing `0`.

In real Tally, "Stock-in-Hand" is a system-created ledger under Current Assets — it should normally appear in the Ledger master export whenever inventory is enabled. So the more precise open question is: **does this company genuinely have no such ledger in Tally (plausible if this is a services-only company without formal inventory tracking, despite having `stock_items` records), or is the ledger sync somehow excluding/missing it?**

This matters for whether Fix 6 is the _right_ fix or just a _working_ one:

- **If the ledger genuinely doesn't exist in Tally** — Fix 6 is correct and complete, no further action needed.
- **If the ledger does exist in Tally but isn't syncing into `tally.ledgers`** — that's a separate, unconfirmed sync bug, and Fix 6 would be silently working around it. Worse, if that sync bug gets fixed independently later, you'd end up double-counting: the real "Stock-in-Hand" ledger row would appear with its own opening balance, _and_ Fix 6's synthetic `UNION ALL` row would still be adding the same stock valuation on top of it.

**One more query to close this definitively:**

```sql
SELECT name, parent_group FROM tally.ledgers
WHERE company_id = '454b0780-085e-474c-b134-544a4cde9782'
  AND parent_group = 'Current Assets';
```

If a ledger genuinely representing stock appears here under a name that doesn't contain "stock" (unlikely but worth ruling out), that changes the picture. If this returns only things like Cash/Bank/Debtors-adjacent rows with nothing stock-related, that supports "the ledger genuinely doesn't exist" and Fix 6 stands as correct.

## Gap 2: A real implementation bug in Fix 6 itself — unstable row identity

Looking back at what I gave you:

```sql
SELECT
    s.company_id,
    gen_random_uuid() AS ledger_guid,   -- <-- problem
    'Stock-in-Hand (Opening)' AS ledger_name,
    ...
```

`gen_random_uuid()` generates a **new random UUID every time the view is queried**, since views re-execute their defining query on each `SELECT`. That means this synthetic row's `ledger_guid` changes on every report load. If the Svelte frontend uses `id`/`ledger_guid` as a React/Svelte-style stable key for list rendering, or if any drill-down/link logic references it, this will cause UI flicker or broken links — a real bug I introduced, not something that was in the original code.

**Fix:** use a deterministic UUID instead, derived the same way the rest of the codebase does it (`ResolveUUID` in `internal/store` — worth checking its exact signature, but the SQL-side equivalent is a fixed namespace UUID):

```sql
SELECT
    s.company_id,
    uuid_generate_v5('00000000-0000-0000-0000-000000000000'::uuid, s.company_id::text || ':opening-stock') AS ledger_guid,
    ...
```

(This requires the `uuid-ossp` extension for `uuid_generate_v5`, or if that's not enabled, a simpler alternative: `md5(s.company_id::text || ':opening-stock')::uuid` works without extra extensions and is deterministic.) Apply the same correction in both `reports.trial_balance` and `reports.balance_sheet`'s synthetic rows.

## What I'd actually recommend before calling this closed

1. Run the one additional query above to settle whether the missing Stock-in-Hand ledger is expected-absent or a sync gap.
2. Apply the deterministic-UUID correction to Fix 6 regardless of what that query shows — that's a bug in my delivered SQL, not conditional on anything.
3. Then run Step 4 and Step 5 from the verification checklist (opening stock row appears; grand total matches Tally's own trial balance for the same date) as the real confirmation — that comparison against Tally's actual report is what ultimately tells you whether this is truly resolved, more than any single query against Postgres alone.

So: **conceptually yes, this is the right fix for the symptom you described, but I'd hold off calling it fully confirmed until the ledger-existence question is settled and the UUID fix is applied** — otherwise you might get numbers that look right today but are fragile against a future sync fix, or a frontend that behaves oddly on report refresh.
