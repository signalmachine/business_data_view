# REST API Reference Documentation

This document provides the complete API specification for the **Business Data View** Cloud Core application (`server.exe`).

---

## 🔐 Authentication Methods

### 1. Connector API Key Authentication
Used by `tally_connector.exe` and external ingestion courier daemons.
- **Header:** `X-Connector-API-Key: <plain_api_key>`
- **Behavior:** The server hashes the API key via SHA-256 and resolves the bound `company_id`.

### 2. Human JWT Session Authentication
Used by human users interacting with the web portal and reporting services.
- **Header:** `Authorization: Bearer <jwt_token>`
- **Behavior:** Validates JWT claims and extracts `user_id`.
- **Production Security Enforcement:** Unless `ALLOW_DEV_ANONYMOUS=true` is enabled, `JWT_SECRET` must be set and contain at least 32 characters on server startup, or the process halts with `log.Fatalf`.

### 3. Anonymous Read-Only Demo Mode
When `ALLOW_DEMO_MODE=true` is set on the Cloud Core server:
- **Behavior:** Unauthenticated visitors accessing `GET` endpoints are permitted to inspect financial reports for active companies (`user_id` set to `uuid.Nil`). Any write/mutation request (`POST`, `PUT`, `DELETE`) returns `HTTP 403 Forbidden` (`{"error": "demo_read_only", "message": "Demo mode is read-only. Please log in to perform write operations."}`).

---

## 🔑 Auth & Session Endpoints

### 1. Get Auth / Demo Status
- **Endpoint:** `GET /api/v1/auth/status`
- **Auth:** Unauthenticated
- **Response:**
```json
{
  "demo_mode": true,
  "dev_mode": false
}
```

### 2. User Login
- **Endpoint:** `POST /api/v1/auth/login`
- **Auth:** Unauthenticated
- **Body:** `{"email": "admin@company.com", "password": "secretpassword"}`
- **Response:** `{"status": "success", "token": "<jwt_token>", "user_id": "<uuid>"}`

---

## 📥 Ingestion Endpoints (Connector Scope)

### 1. Ingest Voucher Batch
- **Endpoint:** `POST /api/v1/vouchers`
- **Auth:** Connector API Key required (`X-Connector-API-Key`)
- **Body:**
```json
{
  "vouchers": [
    {
      "tally_guid": "vch-guid-1001",
      "voucher_number": "INV/2026/001",
      "voucher_type": "Sales",
      "vch_date": "2026-04-15",
      "fiscal_year": "FY2027",
      "amount": "11800.00",
      "party_ledger": "Acme Corp Ltd",
      "party_ledger_guid": "lg-cust-acme",
      "alter_id": 10502,
      "lines": [
        {
          "ledger_guid": "lg-cust-acme",
          "ledger_name": "Acme Corp Ltd",
          "amount": "11800.00",
          "side": "debit",
          "is_deemed_positive": true
        },
        {
          "ledger_guid": "lg-sales-01",
          "ledger_name": "Sales Revenue",
          "amount": "10000.00",
          "side": "credit",
          "is_deemed_positive": false
        },
        {
          "ledger_guid": "lg-gst-01",
          "ledger_name": "CGST Output",
          "amount": "1800.00",
          "side": "credit",
          "is_deemed_positive": false
        }
      ]
    }
  ]
}
```
- **Response (200 OK):**
```json
{
  "status": "success",
  "run_id": 42,
  "counts": {
    "inserted": 1,
    "updated": 0,
    "skipped": 0,
    "rejected": 0
  },
  "rejected": [],
  "cursor": 10502
}
```

---

### 2. Fetch Sync Cursor Status
- **Endpoint:** `GET /api/v1/sync/status?record_type={voucher|ledger|stock_item|godown}`
- **Auth:** Connector API Key required (`X-Connector-API-Key`)
- **Response (200 OK):**
```json
{
  "company_id": "00000000-0000-0000-0000-000000000001",
  "record_type": "voucher",
  "last_alter_id": 10502
}
```

---

### 3. Ingest Master Ledgers Batch
- **Endpoint:** `POST /api/v1/masters/ledgers`
- **Auth:** Connector API Key required
- **Body:**
```json
{
  "ledgers": [
    {
      "tally_guid": "lg-cust-acme",
      "alter_id": 501,
      "name": "Acme Corp Ltd",
      "parent_group": "Sundry Debtors",
      "opening_balance": "0.00",
      "gstin": "27AAACA1234A1Z1",
      "pan": "AAACA1234A",
      "state": "Maharashtra"
    }
  ]
}
```

---

### 4. Ingest Master Stock Items Batch
- **Endpoint:** `POST /api/v1/masters/stock-items`
- **Auth:** Connector API Key required
- **Body:**
```json
{
  "stock_items": [
    {
      "tally_guid": "item-guid-101",
      "alter_id": 305,
      "name": "Widget Type A",
      "parent_group": "Primary",
      "base_units": "Pcs",
      "opening_balance": "100.00",
      "opening_value": "5000.00",
      "closing_balance": "120.00",
      "closing_value": "6000.00"
    }
  ]
}
```

---

### 5. Ingest Master Godowns Batch
- **Endpoint:** `POST /api/v1/masters/godowns`
- **Auth:** Connector API Key required
- **Body:**
```json
{
  "godowns": [
    {
      "tally_guid": "gw-wh-01",
      "alter_id": 102,
      "name": "Main Warehouse",
      "parent": "Primary"
    }
  ]
}
```

---

### 6. Ingest Discovered Companies Batch
- **Endpoint:** `POST /api/v1/masters/companies`
- **Auth:** Connector API Key required (`X-Connector-API-Key`)
- **Pre-Binding Requirement:** The API key MUST be bound to a discovered company. Unbound credentials (`company_id IS NULL`) will return `401 Unauthorized` instructing the connector to complete company discovery first.
- **Body:**
```json
{
  "companies": [
    {
      "tally_guid": "cmp-guid-001",
      "display_name": "Acme Enterprise Ltd",
      "company_number": "10099",
      "gstin": "27AAAAA0000A1Z5",
      "pan": "AAAAA0000A",
      "currently_open": true
    }
  ]
}
```

---

### 7. Reconcile Sync Tombstones Batch
- **Endpoint:** `POST /api/v1/sync/tombstones`
- **Auth:** Connector API Key required
- **Body:**
```json
{
  "record_type": "voucher",
  "fiscal_year": "FY2027",
  "active_guids": ["vch-guid-1001", "vch-guid-1002"]
}
```
*(Supported `record_type` values: `"voucher"`, `"ledger"`, `"group"`, `"stock_item"`, `"godown"`. Note: `fiscal_year` is ignored for non-voucher master types).*
- **Response (200 OK):**
```json
{
  "status": "success",
  "tombstoned_count": 0
}
```

---

## 📊 Statutory Financial Reporting Endpoints

### 1. Get Trial Balance Statement
- **Endpoint:** `GET /api/v1/reports/trial-balance?company_id={uuid}&hide_zero={true|false}&from_date={YYYY-MM-DD}&to_date={YYYY-MM-DD}`
- **Parameters:**
  - `company_id` (required): UUID of the tenant company.
  - `hide_zero` (optional, default `false`): When `true`, filters out zero-activity ledgers and zero-metric groups on the server.
  - `from_date` (optional): Start date of reporting period (`YYYY-MM-DD`). When supplied, opening balances reflect accumulated vouchers prior to `from_date`.
  - `to_date` / `as_of_date` (optional): End date of reporting period (`YYYY-MM-DD`).
- **Response (200 OK):**
```json
{
  "nodes": [
    {
      "id": "Bank Accounts",
      "name": "Bank Accounts",
      "is_ledger": false,
      "opening_balance": "50000.00",
      "opening_type": "Dr",
      "debit_total": "150000.00",
      "credit_total": "45000.00",
      "closing_debit": "155000.00",
      "closing_credit": "0.00",
      "closing_balance": "155000.00",
      "closing_type": "Dr",
      "children": [
        {
          "id": "HDFC Bank Checking",
          "name": "HDFC Bank Checking",
          "parent": "Bank Accounts",
          "is_ledger": true,
          "opening_balance": "50000.00",
          "opening_type": "Dr",
          "debit_total": "150000.00",
          "credit_total": "45000.00",
          "closing_debit": "155000.00",
          "closing_credit": "0.00",
          "closing_balance": "155000.00",
          "closing_type": "Dr"
        }
      ]
    }
  ],
  "total_closing_debit": "155000.00",
  "total_closing_credit": "155000.00",
  "net_difference": "0.00",
  "is_balanced": true
}
```

---

### 2. Get Profit & Loss (P&L) Statement
- **Endpoint:** `GET /api/v1/reports/pnl?company_id={uuid}&from_date={YYYY-MM-DD}&to_date={YYYY-MM-DD}`
- **Parameters:**
  - `company_id` (required): UUID of the tenant company.
  - `from_date` (optional): Start date of reporting period (`YYYY-MM-DD`).
  - `to_date` (optional): End date of reporting period (`YYYY-MM-DD`).
- **Response (200 OK):**
```json
{
  "sales_revenue": {
    "section_name": "Sales & Revenue",
    "total": "200000.00",
    "items": [
      {
        "name": "Sales Revenue - Domestic",
        "amount": "200000.00"
      }
    ]
  },
  "cost_of_goods_sold": {
    "section_name": "Cost of Goods Sold & Direct Expenses",
    "total": "50000.00",
    "items": []
  },
  "gross_profit": "150000.00",
  "indirect_expenses": {
    "section_name": "Indirect Expenses",
    "total": "20000.00",
    "items": []
  },
  "net_profit": "130000.00"
}
```

---

### 3. Get Balance Sheet Statement
- **Endpoint:** `GET /api/v1/reports/balance-sheet?company_id={uuid}&to_date={YYYY-MM-DD}`
- **Parameters:**
  - `company_id` (required): UUID of the tenant company.
  - `to_date` / `as_of_date` (optional): Cutoff evaluation date (`YYYY-MM-DD`).
- **Response (200 OK):**
```json
{
  "assets": [
    {
      "name": "HDFC Bank Checking",
      "amount": "155000.00"
    }
  ],
  "total_assets": "155000.00",
  "liabilities": [],
  "total_liabilities": "0.00",
  "working_capital": "155000.00",
  "is_balanced": true,
  "imbalance_amount": "0.00"
}
```

---

### 4. Get Compliance & Audit Anomalies
- **Endpoint:** `GET /api/v1/anomalies?company_id={uuid}`
- **Response (200 OK):**
```json
[
  {
    "category": "Cash Statutory Threshold",
    "severity": "HIGH",
    "description": "Cash payment of ₹15500.00 to party Global Suppliers Ltd exceeds Section 40A(3) threshold (₹10,000)"
  }
]
```

---

### 5. Generate AI Audit Digest
- **Endpoint:** `POST /api/v1/ai/digest`
- **Body:**
```json
{
  "anomaly_json": "[{\"category\":\"Cash Statutory Threshold\",\"severity\":\"HIGH\"}]"
}
```
- **Response (200 OK):**
```json
{
  "digest": "### Audit Summary\n\n- **High Risk Finding:** Cash payment exceeding ₹10,000 threshold under Section 40A(3).\n- **Action Item:** Review payment voucher for tax disallowance."
}
```

---

## 🔐 User Authentication & Administration Endpoints

### 1. User Authentication Login
- **Endpoint:** `POST /api/v1/auth/login`
- **Auth:** Public / Unauthenticated
- **Body:**
```json
{
  "email": "user@company.com",
  "password": "SecurePassword123"
}
```
- **Response (200 OK):**
```json
{
  "status": "success",
  "token": "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9...",
  "user_id": "11111111-1111-1111-1111-111111111111"
}
```

---

### 2. List Tenant Companies
- **Endpoint:** `GET /api/v1/companies`
- **Auth:** JWT Required (`Authorization: Bearer <jwt_token>`)
- **Response (200 OK):**
```json
{
  "data": [
    {
      "company_id": "a1b2c3d4-e5f6-7890-abcd-ef1234567890",
      "company_name": "Enterprise Trading Pvt Ltd",
      "guid": "cmp-guid-001",
      "books_starting_from": "2024-04-01",
      "last_altered_id": 15420,
      "currently_open": true
    }
  ]
}
```

---

### 3. Generate Connector API Key
- **Endpoint:** `POST /api/v1/admin/credentials`
- **Auth:** JWT Required
- **Body (Optional):**
```json
{
  "company_id": "a1b2c3d4-e5f6-7890-abcd-ef1234567890"
}
```
- **Response (200 OK):**
```json
{
  "status": "success",
  "credential_id": "cred-uuid-1234",
  "company_id": "a1b2c3d4-e5f6-7890-abcd-ef1234567890",
  "api_key": "4f9b8c2d1e0f3a... (Returned ONCE only)"
}
```

---

### 4. Fetch Executive Dashboard Overview
- **Endpoint:** `GET /api/v1/dashboard/overview?company_id={uuid}`
- **Auth:** JWT Required
- **Response (200 OK):**
```json
{
  "sales_revenue": "1250000.00",
  "gross_margin": 32.5,
  "net_profit": "406250.00",
  "anomalies_count": 2,
  "recent_vouchers": [
    {
      "date": "2026-04-15",
      "voucher_type": "Sales",
      "voucher_number": "INV/2026/001",
      "party_ledger_name": "Global Traders Ltd",
      "amount": "118000.00"
    }
  ]
}
```

---

### 5. Fetch Ledger Master Register
- **Endpoint:** `GET /api/v1/reports/ledgers?company_id={uuid}&search={query}`
- **Auth:** JWT Required
- **Response (200 OK):**
```json
{
  "data": [
    {
      "name": "HDFC Bank Account",
      "parent": "Bank Accounts",
      "pan": "AAACA1234A",
      "opening_balance": "50000.00",
      "closing_balance": "175000.00"
    }
  ]
}
```

---

### 6. Fetch Voucher Transaction Register
- **Endpoint:** `GET /api/v1/reports/vouchers?company_id={uuid}`
- **Auth:** JWT Required
- **Response (200 OK):**
```json
{
  "data": [
    {
      "date": "2026-04-15",
      "voucher_type": "Sales",
      "voucher_number": "INV/2026/001",
      "party_ledger_name": "Global Traders Ltd",
      "amount": "118000.00",
      "narration": "Sales of electronics goods"
    }
  ]
}
```

---

### 7. Fetch Day Book Register
- **Endpoint:** `GET /api/v1/reports/daybook?company_id={uuid}`
- **Auth:** JWT Required
- **Response (200 OK):**
```json
{
  "data": [
    {
      "voucher_guid": "vch-guid-1001",
      "date": "2026-04-15",
      "voucher_number": "INV/2026/001",
      "voucher_type": "Sales",
      "party_ledger_name": "Acme Corp Ltd",
      "party_ledger_guid": "lg-cust-acme",
      "amount": "11800.00",
      "narration": "Sales invoice billing"
    }
  ]
}
```

---

### 8. Fetch Cash & Bank Books Register
- **Endpoint:** `GET /api/v1/reports/cash-bank-books?company_id={uuid}`
- **Auth:** JWT Required
- **Response (200 OK):**
```json
{
  "data": [
    {
      "voucher_guid": "vch-guid-1002",
      "date": "2026-04-15",
      "voucher_number": "PAY/2026/005",
      "voucher_type": "Payment",
      "bank_cash_ledger": "HDFC Bank Account",
      "cash_flow_amount": "-15000.00",
      "line_narration": "Vendor payout"
    }
  ]
}
```

---

### 9. Fetch Sales Register
- **Endpoint:** `GET /api/v1/reports/sales-register?company_id={uuid}`
- **Auth:** JWT Required
- **Response (200 OK):**
```json
{
  "data": [
    {
      "voucher_guid": "vch-guid-1001",
      "date": "2026-04-15",
      "voucher_number": "INV/2026/001",
      "voucher_type": "Sales",
      "party_ledger_name": "Acme Corp Ltd",
      "amount": "11800.00",
      "narration": "Sales billing"
    }
  ]
}
```

---

### 10. Fetch Purchase Register
- **Endpoint:** `GET /api/v1/reports/purchase-register?company_id={uuid}`
- **Auth:** JWT Required
- **Response (200 OK):**
```json
{
  "data": [
    {
      "voucher_guid": "vch-guid-1003",
      "date": "2026-04-15",
      "voucher_number": "PUR/2026/012",
      "voucher_type": "Purchase",
      "party_ledger_name": "Supplier Apex",
      "amount": "45000.00",
      "narration": "Raw materials purchase"
    }
  ]
}
```

---

### 11. Fetch Ledger Voucher Cards
- **Endpoint:** `GET /api/v1/reports/ledger-vouchers?company_id={uuid}&ledger={name_or_guid}`
- **Auth:** JWT Required
- **Response (200 OK):**
```json
{
  "data": [
    {
      "ledger_guid": "lg-cust-acme",
      "ledger_name": "Acme Corp Ltd",
      "date": "2026-04-15",
      "voucher_number": "INV/2026/001",
      "voucher_type": "Sales",
      "party_ledger_name": "Acme Corp Ltd",
      "debit_amount": "11800.00",
      "credit_amount": "0.00",
      "narration": "Sales invoice"
    }
  ]
}
```

---

### 12. Fetch GST & TDS Statutory Audit Summary
- **Endpoint:** `GET /api/v1/analytics/statutory?company_id={uuid}`
- **Auth:** JWT Required
- **Response (200 OK):**
```json
{
  "cgst_output": 1800.0,
  "cgst_itc": 900.0,
  "sgst_output": 1800.0,
  "sgst_itc": 900.0,
  "igst_output": 0.0,
  "igst_itc": 0.0,
  "tds_sections": [
    {
      "section": "TDS 194C",
      "rate": "Standard Rate",
      "deposited": 2500.0
    }
  ]
}
```

---

### 13. Fetch Statistical Pattern Audits (Benford, Reversals, Structuring)
- **Endpoint:** `GET /api/v1/analytics/patterns?company_id={uuid}`
- **Auth:** JWT Required
- **Response (200 OK):**
```json
{
  "benford_digits": [
    {
      "ledger_name": "Sales Revenue",
      "first_digit": 1,
      "digit_occurrence": 45,
      "occurrence_percentage": 30.1
    }
  ],
  "same_day_reversals": [
    {
      "original_voucher_guid": "vch-1",
      "reversal_voucher_guid": "vch-2",
      "date": "2026-04-15",
      "ledger_name": "Suspense Account",
      "amount": "5000.00"
    }
  ],
  "structured_payments": [
    {
      "voucher_a": "vch-a",
      "voucher_b": "vch-b",
      "date_a": "2026-04-15",
      "date_b": "2026-04-16",
      "party_ledger_name": "Vendor Cash",
      "amount_a": "9500.00",
      "amount_b": "9800.00",
      "aggregate_amount": "19300.00"
    }
  ]
}
```

---

### 14. Generate AI Financial Risk Insights
- **Endpoint:** `POST /api/v1/ai/insights?company_id={uuid}`
- **Auth:** JWT Required
- **Response (200 OK):**
```json
{
  "insights": "Executive Summary:\n- Sales Revenue: ₹1250000.00\n- Net Profit: ₹406250.00\n- Compliance Anomalies: 2",
  "status": "ready"
}
```

---

### 7. Fetch Connector Sync Runs History
- **Endpoint:** `GET /api/v1/admin/sync-runs`
- **Auth:** JWT Required
- **Response (200 OK):**
```json
{
  "data": [
    {
      "id": "105",
      "timestamp": "2026-04-15T14:30:00Z",
      "company_name": "Enterprise Trading Pvt Ltd",
      "vouchers_processed": 45,
      "masters_processed": 0,
      "status": "Completed"
    }
  ]
}
```

---

## 🛠️ System & Operations Endpoints

### 1. Health Probe (Public)
- **Endpoint:** `GET /health`
- **Auth:** None (Public / Unauthenticated for load balancers)
- **Response (200 OK):**
```json
{
  "status": "healthy",
  "engine": "PostgreSQL unified multi-tenant accounting ledger"
}
```

---

### 2. Extended Operational Readiness Health Probe (Admin)
- **Endpoint:** `GET /api/v1/admin/health`
- **Auth:** JWT Required
- **Response (200 OK):**
```json
{
  "status": "healthy",
  "pool_connections": 2,
  "idle_connections": 8,
  "max_connections": 25,
  "alter_id": 15420,
  "connector_credential_exists": true
}
```
