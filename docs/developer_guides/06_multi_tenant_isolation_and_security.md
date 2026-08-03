# Developer Guide 06: Multi-Tenant Isolation & Security

**Target Audience:** Security Engineers, Backend Engineers, and Infrastructure Specialists.  
**Scope:** Multi-tenant isolation, PostgreSQL Row-Level Security (RLS), authentication models (JWT & Connector API Keys), SHA-256 secret hashing, header resolution scoping (`X-Company-GUID`), Denial of Service (CWE-400) body limits, and SQL REPL security guards.

---

## 1. Multi-Tenant Isolation Model

`business_data_view` isolates data per tenant (`company_id`) owned by system users (`owner_user_id`).

### Isolation Guarantee:
Under no circumstances may a user or connector key belonging to Tenant A access, read, or mutate data belonging to Tenant B. Isolation is enforced at the database layer (PostgreSQL RLS) and the HTTP middleware layer.

```
┌────────────────────────────────────────────────────────────────────────┐
│                        TENANT SECURITY BOUNDARY                        │
│                                                                        │
│   Tenant User A (user_id_A)  ─────────►  Company A (company_id_A)     │
│                                          │                             │
│                                          ▼ RLS: app.company_id = A     │
│                                          tally.vouchers (Tenant A)     │
│                                                                        │
│ ────────────────────────────────────────────────────────────────────── │
│                                                                        │
│   Tenant User B (user_id_B)  ─────────►  Company B (company_id_B)     │
│                                          │                             │
│                                          ▼ RLS: app.company_id = B     │
│                                          tally.vouchers (Tenant B)     │
└────────────────────────────────────────────────────────────────────────┘
```

---

## 2. Authentication & Authorization Layers

The Cloud Core API (`cmd/server`) provides two distinct authentication mechanisms depending on the caller:

### 2.1 Web Application Auth (JWT Bearer Token)
Used by human users interacting with the Reporting Portal (`web/server`).
* **Endpoint:** `POST /api/v1/auth/login`
* **Payload:** `{"email": "...", "password": "..."}`
* **Verification:** Verifies password against `bcrypt` hash in `tally.users`.
* **Token:** Issues a signed JWT token containing `UserID uuid.UUID` and standard `jwt.RegisteredClaims` signed with `JWT_SECRET`.
* **Middleware:** `JWTAuthMiddleware(jwtSecret []byte, allowDevAnonymous bool, allowDemoMode bool)` extracts `Authorization: Bearer <token>`, verifies signature, and injects `user_id` into `r.Context()`. Supports environment-driven dev/demo mode bypasses (`ALLOW_DEV_ANONYMOUS`, `ALLOW_DEMO_MODE`).

### 2.2 Desktop Connector Auth (Connector API Key)
Used by `tally_connector` daemons running at customer desktop locations.
* **Key Format:** 64-character hexadecimal random string generated via `crypto/rand`.
* **Database Storage:** Plaintext key is **never** saved. Stored as a SHA-256 hash (`hashed_key`) in `tally.connector_credentials`.
* **Header:** Passed via `X-Connector-API-Key: <64_char_hex>`.
* **Middleware (`ConnectorAuthMiddleware`):**
  1. Computes `SHA256(X-Connector-API-Key)`.
  2. Queries `tally.connector_credentials` (or checks in-memory `keyCache`).
  3. Resolves bound `user_id` and target `company_id`.
  4. Injects `company_id` and `user_id` into request context.

---

## 3. Dynamic Multi-Company Header Resolution (`X-Company-ID` & `X-Company-GUID`)

When a customer operates Tally Prime with multiple open companies under a single account:
1. `tally_connector` sends the target company in the request header:
   * `X-Company-ID: <company_uuid>` (Direct UUID resolution)
   * `X-Company-GUID: <tally_guid>` (Tally Prime GUID resolution)
2. `ConnectorAuthMiddleware` invokes `resolveCompanyID()` in `internal/auth/connector_auth.go`:
   ```sql
   -- For X-Company-ID:
   SELECT COUNT(*) FROM tally.companies 
   WHERE company_id = $1 AND owner_user_id = $2 AND is_deleted = FALSE

   -- For X-Company-GUID:
   SELECT company_id FROM tally.companies 
   WHERE tally_guid = $1 AND owner_user_id = $2 AND is_deleted = FALSE
   ```
3. Verifies that the requested company or `tally_guid` is owned by the authenticated `user_id`.
4. Overrides the request's target `company_id` context dynamically.
5. If header resolution returns no rows or the header is missing, `resolveCompanyID()` falls back to the default `company_id` bound to the connector credential. If the credential is unbound (`company_id IS NULL`), write handlers explicitly reject the request with HTTP `401 Unauthorized`.

---

## 4. PostgreSQL Row-Level Security (RLS) Mechanics

RLS is enabled across 15 core data tables (`vouchers`, `voucher_lines`, `ledgers`, `groups`, `stock_items`, `godowns`, `voucher_bill_allocations`, `voucher_cost_centers`, `voucher_inventory_lines`, `voucher_batch_allocations`, `sync_cursors`, `sync_runs`, `voucher_alteration_log`, `tombstone_log`, `fiscal_year_sync_state`) and `tally.company_access`.

### RLS Policy Definition Standard:
```sql
ALTER TABLE tally.vouchers ENABLE ROW LEVEL SECURITY;

CREATE POLICY tenant_vouchers_isolation ON tally.vouchers
    USING (company_id = NULLIF(current_setting('app.company_id', true), '')::uuid)
    WITH CHECK (company_id = NULLIF(current_setting('app.company_id', true), '')::uuid);
```

### Mandatory DB Execution Pattern (`store.WithTenantTx`):
Every database query against RLS tables **must** execute inside `store.WithTenantTx`:

```go
err := store.WithTenantTx(ctx, pool, companyID, func(tx pgx.Tx) error {
    // tx.Exec("SELECT set_config('app.company_id', $1, true)", companyID) is run automatically
    rows, err := tx.Query(ctx, "SELECT * FROM tally.vouchers")
    return err
})
```

> [!WARNING]
> Running direct pool queries (`pool.Query(...)`) on RLS tables without setting `app.company_id` will cause PostgreSQL to evaluate `company_id = NULL` and return zero rows silently.

---

## 5. API Resource Protection & Denial of Service Defense (CWE-400)

To prevent Memory Exhaustion (OOM) and Uncontrolled Resource Consumption attacks:

### 5.1 Request Body Byte Limits (`http.MaxBytesReader`)
Every HTTP handler reading a JSON request body **must** wrap `r.Body` with `http.MaxBytesReader` before decoding:

```go
// Enforce 32MB limit on voucher payload requests
r.Body = http.MaxBytesReader(w, r.Body, 32<<20)

// Enforce 8MB limit on master payload requests
r.Body = http.MaxBytesReader(w, r.Body, 8<<20)

// Enforce 1MB limit on AI request payloads
r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
```

### 5.2 Pre-Service Structural Payload Validation
JSON parameters must be structurally validated (e.g., `json.Valid([]byte(req.RawJSON))`) **before** invoking external APIs (Vertex AI Gemini) or entering pipeline processing.

---

## 6. Interactive SQL REPL Security Guard (`cmd/repl`)

The interactive developer REPL CLI (`cmd/repl`) allows executing custom SQL queries while guarding against destructive mutations.

### REPL Query Guard Rules (`internal/repl`):
1. **Word Boundary Regex:** Enforces strict word boundaries (`\b(DROP|ALTER|INSERT|UPDATE|DELETE|TRUNCATE|GRANT|REVOKE|SET)\b`).
2. **Comment Stripping:** Strips SQL comments (`/* ... */`, `--`) before pattern matching to prevent keyword obfuscation.
3. **Execution Context:** All REPL queries execute in read-only transaction mode.
