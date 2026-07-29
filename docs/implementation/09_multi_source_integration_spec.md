# Phase 9: Multi-Source Unified Ledger Integration Specification

This document defines the canonical mapping specifications, synthetic voucher transformation rules, and deterministic UUID derivation formulas for ingesting external, non-Tally financial streams (Stripe, Shopify, and Automated Bank Feeds) into the unified PostgreSQL accounting ledger.

---

## 1. Multi-Source Core Principles

To maintain strict double-entry integrity while accepting diverse data formats, every external data ingestion pipeline MUST adhere to the following rules:

1. **Source Attribution:** Every ingested record sets `data_source` to its exact origin (`'tally'`, `'stripe'`, `'shopify'`, `'bank_feed'`, `'manual'`).
2. **Deterministic Identifier Mapping:** External non-UUID string IDs (e.g. Stripe `ch_3Mv123`, Shopify `#1001`) are deterministically hashed into stable UUIDs using SHA1-based UUIDv5 under the fixed namespace `6ba7b810-9dad-11d1-80b4-00c04fd430c8`:
   ```go
   func ResolveMultiSourceUUID(dataSource, rawID string) uuid.UUID {
       parsed, err := uuid.Parse(rawID)
       if err == nil {
           return parsed
       }
       ns := uuid.MustParse("6ba7b810-9dad-11d1-80b4-00c04fd430c8")
       return uuid.NewSHA1(ns, []byte(dataSource+":"+rawID))
   }
   ```
3. **Double-Entry Balance Guarantee:** Every external event (charge, fee, payout, refund) MUST be converted into a balanced voucher where $\sum \text{Debits} - \sum \text{Credits} = 0.00$.
4. **Metadata Preservation:** Source-specific payload attributes (customer email, gateway transaction ID, payment intent, fees) are stored in the JSONB `metadata` column of `tally.vouchers` and `tally.ledgers`.

---

## 2. Stripe Integration Specification

Stripe processing events are translated into synthetic accounting vouchers.

### 2.1 Stripe Charge (Successful Sale)
* **Voucher Type:** `Sales`
* **Voucher Amount:** Gross charge amount (e.g. $100.00)
* **Header `party_ledger`:** `Stripe Customer - [Customer Name / Email]` (or `Stripe Clearing Account`)
* **Double-Entry Lines:**
  * **Line 1 (Debit):** `Stripe Clearing Account` (Asset) — Gross Amount ($100.00)
  * **Line 2 (Credit):** `Sales - Stripe Online Revenue` (Revenue) — Gross Amount ($100.00)

### 2.2 Stripe Processing Fee
Stripe automatically deducts processing fees from transactions. Fee entries are posted as separate expense entries:
* **Voucher Type:** `Journal`
* **Voucher Amount:** Processing fee amount (e.g. $3.20)
* **Double-Entry Lines:**
  * **Line 1 (Debit):** `Merchant Processing Fees` (Indirect Expense) — Fee Amount ($3.20)
  * **Line 2 (Credit):** `Stripe Clearing Account` (Asset) — Fee Amount ($3.20)

### 2.3 Stripe Payout (Transfer to Bank)
When Stripe transfers settled funds to the company's checking account:
* **Voucher Type:** `Contra` (or `Receipt`)
* **Voucher Amount:** Net payout amount transferred
* **Double-Entry Lines:**
  * **Line 1 (Debit):** `Bank Account - [Operating Bank]` (Bank Accounts) — Net Amount
  * **Line 2 (Credit):** `Stripe Clearing Account` (Asset) — Net Amount

### 2.4 Stripe Refund
* **Voucher Type:** `Credit Note`
* **Voucher Amount:** Refund amount
* **Double-Entry Lines:**
  * **Line 1 (Debit):** `Sales Refunds & Allowances` (Revenue Adjustment) — Refund Amount
  * **Line 2 (Credit):** `Stripe Clearing Account` (Asset) — Refund Amount

---

## 3. Shopify E-Commerce Specification

Shopify orders combine product sales, inventory adjustments, shipping fees, and sales tax.

### 3.1 Order Ingestion
* **Voucher Type:** `Sales`
* **Voucher Amount:** Total Order Value
* **Double-Entry Lines:**
  * **Line 1 (Debit):** `Shopify Payments Clearing` — Total Order Value
  * **Line 2 (Credit):** `Product Sales Revenue` — Subtotal Product Amount
  * **Line 3 (Credit):** `Shipping Income` — Shipping Collected
  * **Line 4 (Credit):** `Sales Tax Payable` — Tax Collected
* **Inventory Lines (`tally.voucher_inventory_lines`):** Itemized breakdown of products sold, quantity, rate, and SKU linked to `tally.stock_items`.

---

## 4. Automated Bank Feed Specification

Bank feeds deliver raw debit/credit transactions. Unmatched items route to a designated reconciliation account.

### 4.1 Inflow (Customer Payment / Direct Deposit)
* **Voucher Type:** `Receipt`
* **Line 1 (Debit):** `Bank Account` — Inflow Amount
* **Line 2 (Credit):** `Party Account / Accounts Receivable` (or `Suspense Account` if unidentified) — Inflow Amount

### 4.2 Outflow (Vendor Payment / Wire Expense)
* **Voucher Type:** `Payment`
* **Line 1 (Debit):** `Party Account / Expense Ledger` (or `Uncategorized Expense`) — Outflow Amount
* **Line 2 (Credit):** `Bank Account` — Outflow Amount

---

## 5. Standard JSONB Metadata Schema

For all non-Tally sources, the `metadata` JSONB column MUST contain the following standard envelope structure:

```json
{
  "external_id": "ch_3Mv123456789",
  "source_event": "charge.succeeded",
  "gateway": "stripe",
  "customer": {
    "id": "cus_Nsd123",
    "email": "customer@example.com",
    "name": "Acme Corp"
  },
  "fee_details": {
    "amount": "3.20",
    "currency": "USD"
  },
  "raw_payload_hash": "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"
}
```

---

## 6. Verification Plan

1. **Deterministic UUID Test:** Verify that ingesting the same Stripe charge ID `ch_123` twice produces identical UUIDs and updates the record via `ON CONFLICT` without generating duplicate vouchers.
2. **Double-Entry Balance Verification:** Ensure synthetic Stripe and Shopify voucher builders produce balanced entries that pass `ValidateDoubleEntry` and trigger `trg_voucher_balance_check` cleanly.
