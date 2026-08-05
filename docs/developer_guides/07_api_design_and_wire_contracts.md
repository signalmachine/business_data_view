# Developer Guide 07: API Design & Wire Contracts

**Target Audience:** API Developers, Frontend Developers, and Integration Specialists.  
**Scope:** Cloud Core REST API endpoints (`cmd/server`), JSON Data Transfer Objects (DTOs in `internal/tallywire`), authentication headers, HTTP status code semantics, and request body size constraints.

---

## 1. REST API Architecture & Standards

The Cloud Core server (`cmd/server`) provides a RESTful HTTP JSON API under the `/api/v1` namespace.

### Global Standards:
* **Content-Type:** `application/json` for success responses. Standard HTTP error handlers emit `text/plain; charset=utf-8`.
* **Date Formats:** ISO 8601 (`YYYY-MM-DD` for dates, `RFC3339` for timestamps).
* **Numeric Strings:** All monetary values and quantities are transmitted as unquoted or quoted exact string decimals (e.g. `"10050.50"` or `"0.00"`) to avoid float precision loss during JSON parsing.
* **Error Format:**
  * Standard Go HTTP errors emit plain text strings (e.g. `"Unauthorized"`, `"Invalid payload"`).
  * Specific endpoints (e.g., login failure, demo mode read-only guards) emit structured JSON error objects:
    ```json
    {
      "error": "Detailed error message describing the contract violation or failure"
    }
    ```

---

## 2. Authentication & Authorization Headers

| Header | Target Callers | Description |
| :--- | :--- | :--- |
| `Authorization: Bearer <token>` | Web Portal (`web/server`) | JWT authentication token issued by `POST /api/v1/auth/login`. |
| `X-Connector-API-Key: <key>` | Desktop Courier (`tally_connector`) | 64-character hex key matching `tally.connector_credentials`. |
| `X-Company-GUID: <guid>` | Multi-company Connector | Tally Prime company GUID to scope request context dynamically. |
| `X-Company-ID: <uuid>` | Web Portal / Admin | Explicit Cloud Core company UUID. |

---

## 3. Ingestion & Sync API Endpoints (`internal/handler/ingestion.go`)

### 3.1 Company Master Registration (`POST /api/v1/masters/companies`)
Registers or updates open Tally Prime companies and triggers auto-binding.
* **Auth:** `X-Connector-API-Key`
* **Request Limit:** `http.MaxBytesReader(w, r.Body, 8<<20)` (8 MB)
* **Request Payload:** `{"companies": []tallywire.CompanyEntry}`
  ```json
  {
    "companies": [
      {
        "tally_guid": "a1b2c3d4-e5f6-7890-abcd-ef1234567890",
        "display_name": "Dunder Mifflin Paper Co.",
        "company_number": "10001",
        "gstin": "27AAAAA0000A1Z5",
        "pan": "AAAAA0000A",
        "currently_open": true
      }
    ]
  }
  ```
* **Response:** `200 OK` `{"status": "success", "count": 1}`

### 3.2 Sync Status Watermarks (`GET /api/v1/sync/status`)
Returns current `last_alter_id` sync watermark for a given record type.
* **Auth:** `X-Connector-API-Key`
* **Query Params:** `?record_type=voucher` (or `ledger`, `group`, `stock_item`, `godown`)
* **Response:** `200 OK`
  ```json
  {
    "company_id": "9b1deb4d-3b7d-4bad-9bdd-2b0d7b3dcb6d",
    "record_type": "voucher",
    "last_alter_id": 14502
  }
  ```

### 3.3 Master Entity Batch Ingestion (`POST /api/v1/masters/{type}`)
Ingests chart of accounts and master entities (`type` = `groups`, `ledgers`, `stock-items`, `godowns`).
* **Auth:** `X-Connector-API-Key`
* **Request Limit:** `http.MaxBytesReader(w, r.Body, 8<<20)` (8 MB)
* **Request Payloads:** Wrapped JSON object matching entity type:
  * `/api/v1/masters/ledgers`: `{"ledgers": []tallywire.LedgerEntry}`
  * `/api/v1/masters/stock-items`: `{"stock_items": []tallywire.StockItemEntry}`
  * `/api/v1/masters/groups`: `{"groups": []tallywire.GroupEntry}`
  * `/api/v1/masters/godowns`: `{"godowns": []tallywire.GodownEntry}`
* **Example Payload (Ledgers):**
  ```json
  {
    "ledgers": [
      {
        "tally_guid": "11111111-2222-3333-4444-555555555555",
        "name": "Acme Supplies Ltd",
        "parent_group": "Sundry Creditors",
        "opening_balance": "50000.00",
        "gstin": "27BBBBB1111B1Z2",
        "pan": "BBBBB1111B"
      }
    ]
  }
  ```
* **Response:** `200 OK` `{"status": "success", "count": 1, "cursor": 840}`

### 3.4 Voucher Batch Ingestion (`POST /api/v1/vouchers`)
Ingests double-entry accounting vouchers in 250-voucher batches.
* **Auth:** `X-Connector-API-Key`
* **Request Limit:** `http.MaxBytesReader(w, r.Body, 32<<20)` (32 MB)
* **Request Payload:** `{"vouchers": []tallywire.VoucherEntry}`
  ```json
  {
    "vouchers": [
      {
        "tally_guid": "a1b2c3d4-e5f6-7890-abcd-ef1234567890",
        "voucher_number": "VCH-1001",
        "voucher_type": "Sales",
        "vch_date": "2026-04-01",
        "fiscal_year": "2026-2027",
        "amount": "1000.00",
        "lines": [...]
      }
    ]
  }
  ```
* **Response:** `200 OK`
  ```json
  {
    "status": "success",
    "run_id": 45,
    "results": {
      "inserted": 10,
      "updated": 2,
      "rejected": 0
    },
    "rejected": [],
    "cursor": 14502
  }
  ```

### 3.5 Tombstone Sync Sweeps (`POST /api/v1/sync/tombstones`)
Executes active GUID reconciliation and soft-deletes removed entities.
* **Auth:** `X-Connector-API-Key`
* **Request Limit:** `http.MaxBytesReader(w, r.Body, 8<<20)` (8 MB)
* **Request Payload:**
  ```json
  {
    "record_type": "voucher",
    "fiscal_year": "2026-2027",
    "active_guids": [
      "99999999-8888-7777-6666-555555555555"
    ]
  }
  ```
  *(Supported `record_type` values: `"voucher"`, `"ledger"`, `"group"`, `"stock_item"`, `"godown"`)*
* **Response:** `200 OK` `{"status": "success", "tombstoned_count": 0}`

---

## 4. Reporting, Admin, & Management Endpoints

### 4.1 Authentication & Company Endpoints
* `POST /api/v1/auth/login`: Authenticate user and obtain JWT token (`http.MaxBytesReader` limit 1 MB). Accepts `{"email": "...", "password": "..."}` or `{"username": "...", "password": "..."}`. Returns `{"status": "success", "token": "<jwt>", "user_id": "<uuid>"}`.
* `GET /api/v1/auth/status`: Check platform authentication mode. Returns `{"demo_mode": bool, "dev_mode": bool}`.
* `GET /api/v1/companies`: List accessible tenant companies for authenticated user. Returns `{"data": [...]}`.

### 4.2 Admin Management Endpoints
* `POST /api/v1/admin/users`: Admin creation of new tenant user accounts (1 MB limit). Accepts `{"email": "...", "password": "..."}`. Returns `{"status": "success", "user_id": "<uuid>", "email": "..."}`.
* `POST /api/v1/admin/credentials`: Generate 64-character Connector API Key linked to company (1 MB limit). Accepts `{"company_id": "...", "label": "...", "expires_at": "..."}`. Returns `{"status": "success", "key_hash": "...", "company_id": "...", "api_key": "<plaintext_hex>"}`.
* `GET /api/v1/admin/sync-runs`: Audit trail list of sync job executions. Returns `{"data": [...]}`.
* `GET /api/v1/health` (and `/health`): Engine database ping check. Returns `200 OK` or `503 Service Unavailable`.
* `GET /api/v1/admin/health`: Detailed database connection pool & credential diagnostics (`pool_connections`, `idle_connections`, `max_connections`, `alter_id`, `connector_credential_exists`).

### 4.3 Dashboard & Financial Reporting Endpoints
* `GET /api/v1/dashboard/overview?company_id=<uuid>`: Summary metrics (`sales_revenue`, `gross_margin`, `net_profit`, `anomalies_count`, `recent_vouchers`).
* `GET /api/v1/reports/trial-balance?company_id=<uuid>&hide_zero={true|false}&from_date={YYYY-MM-DD}&to_date={YYYY-MM-DD}`: Statutory Trial Balance tree report (`nodes`, `total_closing_debit`, `total_closing_credit`, `net_difference`, `is_balanced`).
* `GET /api/v1/reports/pnl?company_id=<uuid>&from_date={YYYY-MM-DD}&to_date={YYYY-MM-DD}`: Statutory Profit & Loss report (`sales_revenue`, `cost_of_goods_sold`, `gross_profit`, `indirect_expenses`, `net_profit`).
* `GET /api/v1/reports/balance-sheet?company_id=<uuid>&to_date={YYYY-MM-DD}`: Statutory Balance Sheet report (`assets`, `total_assets`, `liabilities`, `total_liabilities`, `working_capital`, `is_balanced`, `imbalance_amount`).
* `GET /api/v1/reports/daybook?company_id=<uuid>`: Chronological journal entries day book register.
* `GET /api/v1/reports/cash-bank-books?company_id=<uuid>`: Bank and cash account transaction cash-flow ledger.
* `GET /api/v1/reports/sales-register?company_id=<uuid>`: Sales invoice billing register.
* `GET /api/v1/reports/purchase-register?company_id=<uuid>`: Purchase bill procurement register.
* `GET /api/v1/reports/ledgers?company_id=<uuid>`: Drill-down ledger list report. Accepts optional `&search=<term>` parameter to filter ledgers by name.
* `GET /api/v1/reports/ledger-vouchers?company_id=<uuid>&ledger=<name_or_guid>`: Ledger voucher card transactions.
* `GET /api/v1/reports/vouchers?company_id=<uuid>`: Drill-down voucher list report (`data`: up to 500 recent vouchers).

### 4.4 Analytics & AI Agent Endpoints
* `GET /api/v1/anomalies?company_id=<uuid>`: Compliance anomaly scan across 7 statutory views (`gst_tax_mismatch`, `cash_threshold_violations`, `tds_no_pan_violations`, `structured_payments`, `related_party_proxies`, `same_day_reversals`, `benfords_law_check`). Returns `{"data": [...]}`.
* `GET /api/v1/analytics/statutory?company_id=<uuid>`: GST output vs Input Tax Credit (ITC) reconciliation and TDS section compliance summary.
* `GET /api/v1/analytics/patterns?company_id=<uuid>`: Benford's Law leading digit frequency, same-day reversing entries, and 3-day split cash payment structuring warnings.
* `POST /api/v1/ai/digest`: Generate AI executive audit digest using OpenAI ADK / Vertex AI (`1 MB` limit). Accepts `{"company_id": "<uuid>"}`. Returns `{"digest": "markdown summary"}`.
* `POST /api/v1/ai/insights?company_id=<uuid>`: Generate AI financial risk insights and narrative commentary (`1 MB` limit). Returns `{"insights": "narrative commentary"}`.

---

## 5. HTTP Status Code Reference

| Code | Status | Usage Context |
| :--- | :--- | :--- |
| `200` | OK | Successful query, master ingestion, or voucher batch sync. |
| `400` | Bad Request | Double-entry imbalance, invalid JSON, or missing required parameter. |
| `401` | Unauthorized | Missing or invalid JWT token or Connector API Key. |
| `403` | Forbidden | Cross-tenant access attempt (RLS or owner scoping failure). |
| `413` | Payload Too Large | Payload size exceeds `http.MaxBytesReader` limit (32MB / 8MB / 1MB). |
| `500` | Internal Server Error | Unhandled database error or transaction rollback. |
| `503` | Service Unavailable | Database ping failure during `/health` or `/api/v1/health` checks. |
