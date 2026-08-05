# Workflow 05: Multi-Source Financial Data Ingestion

## 1. Metadata & Classification

| Property | Value |
| :--- | :--- |
| **Workflow ID** | `05_multi_source_financial_ingestion` |
| **Title** | Multi-Source Financial Data Ingestion (Stripe, Shopify, Bank Feeds) |
| **Tier** | **Tier 2** (Paisa Precision `apd/v3`, Synthetic Double-Entry Generation, Deterministic UUIDv5 Resolution) |
| **Primary Category** | Multi-Source Ingestion Pipeline |
| **Last Reviewed Date** | 2026-08-05 |
| **Covered Code Base Tags** | `// workflow: multisource-ingestion` |

---

## 2. Intent & Contract

### 2.1 Purpose & Intent
This workflow ingests non-Tally financial transaction data (Stripe charges, Shopify orders, CSV bank statement feeds) into Cloud Core. It converts raw API webhooks or file payloads into synthetic, double-entry balanced `VoucherEntry` DTOs using [`internal/multisource/multisource.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/multisource/multisource.go), resolves external string identifiers to deterministic UUID v5 hashes, validates decimal condition flags (`!cond.Any()`), and submits them to the main voucher ingestion store.

### 2.2 Triggers
- Stripe Webhook endpoint / event processor (`charge.succeeded`).
- Shopify Webhook endpoint / order event processor (`orders/create`).
- Bank Feed CSV upload or API integration.

### 2.3 Expected End State
1. External transactions are stored as double-entry vouchers in `tally.vouchers` and `tally.voucher_lines` with `data_source IN ('stripe', 'shopify', 'bank_feed')`.
2. Deterministic UUID v5 hashes tie external customer/clearing accounts to `tally.ledgers`.
3. PostgreSQL double-entry balance triggers evaluate cleanly.

---

## 3. Ordered Execution Trace

```mermaid
sequenceDiagram
    autonumber
    participant External as Stripe / Shopify / Bank Feed API
    participant Builder as internal/multisource/multisource.go
    participant APD as cockroachdb/apd/v3
    participant Resolver as internal/store/voucher.go (ResolveUUID)
    participant Ingestion as internal/handler/ingestion.go
    participant Store as internal/store/voucher.go
    participant DB as PostgreSQL

    External->>Builder: Webhook Payload / CSV Row (Raw amounts & event IDs)
    
    alt Stripe Charge Event
        Builder->>APD: ConvertCentsToDecimalString(cents) -> apd.New(cents, -2)
        Builder->>Builder: BuildStripeChargeVoucher(chargeID, dateISO, grossAmtStr, customerName)
        Builder->>APD: apd.NewFromString(grossAmtStr) -> Validate cond.Any()
        Builder->>Resolver: ResolveUUID("stripe", "Stripe Clearing Account") -> UUIDv5
        Builder->>Resolver: ResolveUUID("stripe", "Sales - Stripe Online Revenue") -> UUIDv5
    else Shopify Order Event
        Builder->>Builder: BuildShopifyOrderVoucher(orderID, dateISO, subtotal, shipping, tax)
        Builder->>APD: Compute Total = Subtotal + Shipping + Tax (Precision 34)
    else Bank Feed Statement Row
        Builder->>Builder: BuildBankFeedVoucher(txID, dateISO, amountStr, side, bankLedger, partyLedger)
    end

    Builder->>Ingestion: Submit generated tallywire.VoucherEntry
    Ingestion->>Store: IngestVoucher(ctx, tx, companyID, entry)
    Store->>DB: INSERT INTO tally.vouchers + tally.voucher_lines (Single Multi-Row INSERT)
    DB-->>External: Transaction Committed & Synthetic Voucher Active
```

### 3.1 Step-by-Step Activity Across Files

1. **[`internal/multisource/multisource.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/multisource/multisource.go#L16-L70)**
   - **`BuildStripeChargeVoucher`**:
     - Converts integer cents to decimal strings via [`ConvertCentsToDecimalString(cents)`](file:///D:/TALLY_PROJECTS/business_data_view/internal/multisource/multisource.go#L229-L232) (`apd.New(cents, -2)`).
     - Parses amount with `apd.NewFromString(grossAmtStr)` and enforces `if err != nil || cond.Any() { return error }` (Rule 5).
     - Resolves deterministic UUID v5 GUIDs for clearing and revenue ledgers via [`store.ResolveUUID("stripe", name)`](file:///D:/TALLY_PROJECTS/business_data_view/internal/store/voucher.go#L25-L32).
     - Constructs a balanced Sales voucher with matching debit (`Stripe Clearing Account`) and credit (`Sales - Stripe Online Revenue`) line items.

2. **[`internal/multisource/multisource.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/multisource/multisource.go#L73-L163)**
   - **`BuildShopifyOrderVoucher`**:
     - Parses product subtotal, shipping, and tax strings with `apd.NewFromString`. Inspects `cond.Any()` after each call (Rule 5).
     - Sums total amount with `apd.BaseContext.WithPrecision(34).Add()`.
     - Appends conditional line items for `Shipping Income` and `Sales Tax Payable` if amounts are $> 0$.

3. **[`internal/multisource/multisource.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/multisource/multisource.go#L166-L226)**
   - **`BuildBankFeedVoucher`**:
     - Determines voucher type (`Receipt` for inflows, `Payment` for outflows/debits).
     - Maps bank ledger name and party ledger name. Fallback ledger names (`Suspense Account`) use canonical `tally` domain namespace in UUID v5 calculation.

4. **[`internal/store/voucher.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/store/voucher.go#L34-L321)**
   - Passes synthetic voucher DTO to `IngestVoucher`.
   - Automatically provisions missing external ledgers in `tally.ledgers` with `parent_group = 'Suspense Accounts'`.
   - Inserts header and lines via single multi-row `INSERT` statement, passing PostgreSQL balance check triggers.

---

## 4. Data Touched & Relational Schema

### 4.1 PostgreSQL Tables
- **`tally.vouchers`**: `data_source = 'stripe'` / `'shopify'` / `'bank_feed'`, `external_id`, `metadata` (JSONB containing gateway details).
- **`tally.voucher_lines`**: `side`, `amount` (`NUMERIC(28,10)`), `is_deemed_positive`.
- **`tally.ledgers`**: Auto-created synthetic ledgers (`data_source = 'stripe'`, `parent_group = 'Suspense Accounts'`).

---

## 5. Transactions, Concurrency & Security

1. **Strict Decimal Error Propagation (Rule 5)**:
   - Converting string amounts to `apd.Decimal` MUST inspect `cond.Any()`. Defaulting invalid amount strings to `"0.00"` or silently skipping parse failures is strictly prohibited.
2. **Deterministic Foreign Key Resolution**:
   - `store.ResolveUUID(dataSource, name)` uses SHA-1 UUID v5 keyed off `dataSource+":"+rawID` under namespace `6ba7b810-9dad-11d1-80b4-00c04fd430c8` to ensure identical external entity names resolve to consistent foreign keys across ingestion batches.

---

## 6. Known Weak Points & Edge Cases

1. **Integer Cents Conversion Trap**:
   - Passing raw integer cents (e.g. `1050`) directly as a string `"1050"` to `apd.NewFromString` creates ₹ 1,050.00 instead of ₹ 10.50. Callers MUST use `ConvertCentsToDecimalString(1050)` (`apd.New(1050, -2)`).

---

## 7. Tests & Verification

- **Multi-Source Ingestion Unit Tests**: [`internal/multisource/multisource_test.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/multisource/multisource_test.go) (`TestBuildStripeChargeVoucher`, `TestBuildShopifyOrderVoucher`, `TestBuildBankFeedVoucher`).

---

## 8. Related Workflows

- **[`03_double_entry_voucher_ingestion.md`](file:///D:/TALLY_PROJECTS/business_data_view/docs/workflows/03_double_entry_voucher_ingestion.md)**: Receives and persists synthetic double-entry vouchers generated by this workflow.
- **[`08_financial_statement_reporting.md`](file:///D:/TALLY_PROJECTS/business_data_view/docs/workflows/08_financial_statement_reporting.md)**: Includes synthetic external vouchers in multi-channel financial reporting statements.
