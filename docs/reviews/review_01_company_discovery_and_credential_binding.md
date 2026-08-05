# Code Review: Workflow 01 — Company Discovery & Dynamic Credential Auto-Binding

| Property | Value |
| :--- | :--- |
| **Review Date** | 2026-08-05 |
| **Workflow Reviewed** | `01_company_discovery_and_credential_binding` |
| **Workflow Doc** | [`docs/workflows/01_company_discovery_and_credential_binding.md`](file:///D:/TALLY_PROJECTS/business_data_view/docs/workflows/01_company_discovery_and_credential_binding.md) |
| **Reviewer** | Antigravity Code Review |
| **Severity Scale** | 🔴 Critical · 🟠 High · 🟡 Medium · 🔵 Low · ✅ Correct |

---

## 1. Summary

This review covers the full execution path of Workflow 01 across all six layers:

1. `cmd/tally_connector/main.go` → `syncCompanies()`
2. `internal/tallyxml/company.go` → `BuildCompanyDiscoveryExport()` / `ParseCompanyDiscovery()`
3. `internal/tallywire/types.go` → `CompanyEntry` DTO
4. `internal/auth/connector_auth.go` → `ConnectorAuthMiddleware()` / `ClearKeyCache()`
5. `internal/handler/ingestion.go` → `PostCompanies()`
6. `internal/store/company.go` → `IngestDiscoveredCompany()` / `ReconcileCompanyOpenStatus()`

**Overall Verdict**: The workflow is largely correct and its core invariants (deduplication via `tally_guid`, owner scoping in reconciliation, 401-on-unresolvable-owner, cache purge on binding) all hold. However, **seven notable issues** were found spanning a multi-tenant security flaw on the credential UPDATE, a Rule 23 race condition, a lock-under-I/O risk, a silently swallowed DB error, a doc vs code inconsistency, a non-goroutine-safe cache clear, and a missing test.

---

## 2. Findings

### 🔴 CRITICAL-01 — Credential UPDATE Inside Transaction May Bind Wrong Tenant's Credential

**Location**: [`internal/handler/ingestion.go:660`](file:///D:/TALLY_PROJECTS/business_data_view/internal/handler/ingestion.go#L660)

**Code**:
```go
_, _ = tx.Exec(ctx,
    `UPDATE tally.connector_credentials SET company_id = $1 WHERE company_id IS NULL OR company_id = $2`,
    discoveredID, tenantCompanyID)
```

**Issue**: The `WHERE` clause binds **any credential with `company_id IS NULL`** system-wide — it is not scoped to the `user_id` of the authenticated credential. Since `tally.connector_credentials` can have multiple unbound (`company_id IS NULL`) rows from different users (e.g. when multiple customers have generated API keys before their first discovery cycle), this UPDATE will bind **all** such unbound credentials across all tenants to the newly discovered company.

This violates **AGENTS.md Rule 2** ("Explicit Tenant Scoping") and **Rule 27** ("Dynamic Credential Auto-Binding"). A credential belonging to User B could be silently bound to a company owned by User A, granting User B access to User A's data on the next request.

**Expected Fix**: Scope the UPDATE to the `user_id` associated with this credential (already available as `ownerUserID`):
```sql
UPDATE tally.connector_credentials
SET company_id = $1
WHERE (company_id IS NULL OR company_id = $2)
  AND user_id = $3
```
where `$3 = ownerUserID`.

**Secondary Issue**: The workflow doc (Section 3.1, Step 5) describes the SQL as only `WHERE company_id IS NULL`, omitting the `OR company_id = $2` clause that is actually in the code. The doc is out of sync with the implementation.

---

### 🔴 CRITICAL-02 — Race Condition on `cloudURL`, `tallyURL`, `apiKey` Package Globals (Rule 23 Violation)

**Location**: [`cmd/tally_connector/main.go:24-51`](file:///D:/TALLY_PROJECTS/business_data_view/cmd/tally_connector/main.go#L24-L51)

**Code**:
```go
var (
    cloudURL     string
    tallyURL     string
    apiKey       string
    pollInterval time.Duration
    syncStateMu  sync.RWMutex       // protects the block below...
    lastActiveCompany string
    lastCursors  = make(map[string]int64)
)

func getCloudURL() string {
    syncStateMu.RLock()
    defer syncStateMu.RUnlock()
    return cloudURL              // reads cloudURL under the lock
}
```

**Issue**: `cloudURL`, `tallyURL`, and `apiKey` are read through mutex-protected accessors (`getCloudURL()`, `getTallyURL()`, `getAPIKey()`) and written through the mutex in `handleLocalConfigSave`. However, in `main()` (lines 72–86), all three variables are **written without holding the mutex** via `flag.StringVar` direct pointer writes and explicit assignments:

```go
flag.StringVar(&cloudURL, ...)   // writes cloudURL without lock
if cloudURL == "" {
    cloudURL = "http://localhost:8080"   // writes cloudURL without lock
}
```

At the time these writes happen, the control panel goroutine has already been launched (`go func() { StartControlPanelServer(...) }()`), which means HTTP requests can arrive and call `handleLocalStatus` → `getTallyURL()` concurrently with the unprotected writes in `main()`.

This directly violates **AGENTS.md Rule 23** ("No Partial Mutex Coverage"): the mutex protects some variables but the initial writes to `cloudURL`/`tallyURL`/`apiKey` bypass it entirely.

**Fix**: Move the control panel goroutine start to _after_ all variable initialization is complete, or ensure all writes (including from `main()`) go through the mutex.

---

### 🟠 HIGH-01 — `handleLocalCursors` Makes Outbound HTTP Calls While Holding Read Lock

**Location**: [`cmd/tally_connector/ui.go:126-167`](file:///D:/TALLY_PROJECTS/business_data_view/cmd/tally_connector/ui.go#L126-L167)

**Code**:
```go
func handleLocalCursors(w http.ResponseWriter, r *http.Request) {
    syncStateMu.RLock()
    defer syncStateMu.RUnlock()   // lock held for the entire function

    currCloudURL := getCloudURL()  // double-locks: getCloudURL also RLocks → deadlock on non-reentrant sync.RWMutex!
    client := &http.Client{Timeout: 3 * time.Second}
    for _, mType := range masterTypes {
        if cursorVal == 0 {
            resp, err := client.Do(req)   // outbound HTTP call under RLock
```

**Two issues**:

1. **Lock-under-I/O**: The RLock is held for up to 3 seconds per master type × 5 types = potentially 15 seconds, blocking `handleLocalConfigSave` (which needs a Write lock). If Cloud Core is slow or unreachable, the UI becomes unresponsive.

2. **Nested lock issue**: `handleLocalCursors` calls `getCloudURL()` which also calls `syncStateMu.RLock()`. Go's `sync.RWMutex` allows re-entrant RLocks from the same goroutine **only in some cases** — but calling `RLock()` inside an already-RLocked block on the _same goroutine_ can cause issues if there's a writer waiting between the two lock attempts. While Go's `sync.RWMutex` is documented to allow multiple concurrent RLocks and will not deadlock on re-entrant reads unless a write is waiting, the pattern is fragile and should be avoided.

**Fix**: Copy cursor state under a brief lock, release it, then make network calls outside the lock.

---

### 🟠 HIGH-02 — `PostCompanies` Handler: `ownerUserID` Resolution DB Error Silently Discarded

**Location**: [`internal/handler/ingestion.go:621`](file:///D:/TALLY_PROJECTS/business_data_view/internal/handler/ingestion.go#L621)

**Code**:
```go
if tenantCompanyID != uuid.Nil {
    _ = pool.QueryRow(ctx,
        `SELECT owner_user_id FROM tally.companies WHERE company_id = $1`,
        tenantCompanyID).Scan(&ownerUserID)   // error discarded with _
}
```

**Issue**: If the DB query fails for any reason other than "no rows" (e.g., transient connection error, context cancellation), `ownerUserID` remains `uuid.Nil` and the code silently falls through to the `userID`-based fallback path. The error is never logged or propagated.

In most scenarios the fallback is safe (the credential's `user_id` should be the owner). But a transient DB failure is masked, making operational debugging harder. At minimum, the error should be logged. If the failure is non-`ErrNoRows`, returning HTTP 500 is the correct behaviour.

---

### 🟡 MEDIUM-01 — Workflow Doc Claims `ParseCompanyDiscovery` Streams XML; Code Buffers Into RAM

**Location**:
- Doc: Section 3.1 Step 2 — "ParseCompanyDiscovery(reader) streams XML response"
- Code: [`cmd/tally_connector/main.go:471`](file:///D:/TALLY_PROJECTS/business_data_view/cmd/tally_connector/main.go#L471) + [`internal/tallyxml/company.go:51`](file:///D:/TALLY_PROJECTS/business_data_view/internal/tallyxml/company.go#L51)

**Issue**: The workflow doc describes `ParseCompanyDiscovery(reader)` as streaming from an `io.Reader`. In reality:
- `syncCompanies()` calls `io.ReadAll(resp.Body)` to get a `[]byte` buffer.
- `ParseCompanyDiscovery` accepts `[]byte` (not `io.Reader`) and uses `xml.Unmarshal` on the full buffer.

This is a **documentation inconsistency**. For company discovery the response is always small (a few records), so buffering is not a correctness problem. However it deviates from **AGENTS.md Rule 9** which mandates streaming XML parsing for Tally responses. The inconsistency should be resolved either by updating the doc or migrating to a streaming parser.

---

### 🟡 MEDIUM-02 — `ClearKeyCache()` Replaces `sync.Map` Via Non-Atomic Assignment

**Location**: [`internal/auth/connector_auth.go:31-33`](file:///D:/TALLY_PROJECTS/business_data_view/internal/auth/connector_auth.go#L31-L33)

**Code**:
```go
func ClearKeyCache() {
    keyCache = sync.Map{}
}
```

**Issue**: `keyCache` is a package-level `var keyCache sync.Map`. Assigning a new zero-value `sync.Map{}` to it via plain Go assignment is **not atomic**. Any goroutine concurrently calling `keyCache.Load(...)` or `keyCache.Store(...)` may be using the old map object while `ClearKeyCache()` is replacing the variable, creating a potential race condition detectable by `go test -race`.

The correct patterns are:
- `keyCache.Range(func(k, _ any) bool { keyCache.Delete(k); return true })` — range-delete (safe)
- Or wrap the `keyCache` variable itself in a `sync.Mutex`-protected struct.

In practice, `ClearKeyCache()` is only called once per company discovery cycle and the race window is tiny. But it is a Rule 23 violation and will be flagged by the race detector.

---

### 🔵 LOW-01 — Workflow Doc: `tally.credential_events` Schema Described Incorrectly

**Location**: [`docs/workflows/01_company_discovery_and_credential_binding.md`](file:///D:/TALLY_PROJECTS/business_data_view/docs/workflows/01_company_discovery_and_credential_binding.md) (Section 4.1)

**Issue**: The doc states `tally.credential_events` columns as:
> `event_id (BIGSERIAL PK), hashed_key, event_type ('authenticated', 'first_connected', 'expired'), created_at`

The actual schema in [`migrations/0005_multi_tenant_foundations.up.sql`](file:///D:/TALLY_PROJECTS/business_data_view/migrations/0005_multi_tenant_foundations.up.sql):
```sql
CREATE TABLE tally.credential_events (
    id          UUID        PRIMARY KEY DEFAULT gen_random_uuid(), -- NOT BIGSERIAL
    hashed_key  TEXT,
    event_type  TEXT CHECK (event_type IN (
                    'issued', 'first_connected', 'authenticated',
                    'company_bound', 'rotated', 'revoked', 'expired'
                )),
    occurred_at TIMESTAMPTZ DEFAULT now(),  -- NOT created_at
    metadata    JSONB
);
```

Three discrepancies: (1) PK is `UUID`, not `BIGSERIAL`; (2) timestamp column is `occurred_at` not `created_at`; (3) doc omits 4 of the 7 `event_type` values.

---

### 🔵 LOW-02 — Claimed Test `TestConnectorAuthMiddleware_PreBinding` Does Not Exist

**Location**: [`docs/workflows/01_company_discovery_and_credential_binding.md`](file:///D:/TALLY_PROJECTS/business_data_view/docs/workflows/01_company_discovery_and_credential_binding.md) (Section 7)

**Issue**: The workflow doc lists:
> **Auth Middleware Tests**: `internal/auth/auth_test.go` (`TestConnectorAuthMiddleware_PreBinding`)

This test **does not exist** in [`internal/auth/auth_test.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/auth/auth_test.go). The file contains `TestConnectorAuthMiddleware_MissingHeader` and `TestConnectorAuthMiddleware_InvalidKeyWithNilPool` — but no test validating the pre-binding scenario where a credential has `company_id IS NULL` but a valid `user_id`, and the middleware resolves `usrUUID` correctly to pass through to `PostCompanies`.

This is a **test coverage gap** at the auth middleware layer for the most security-critical path of this workflow.

---

## 3. Positive Observations

| Aspect | Assessment |
| :--- | :--- |
| ✅ `tally_guid` deduplication via `ON CONFLICT (tally_guid) DO UPDATE` | Correct. GSTIN/PAN preserved via `COALESCE(NULLIF(EXCLUDED.gstin,''), tally.companies.gstin)` — does not erase existing data. |
| ✅ `ownerUserID == uuid.Nil` → HTTP 401 | Compliant with AGENTS.md Rule 2. No `SELECT ... LIMIT 1` arbitrary user fallback. |
| ✅ `http.MaxBytesReader(w, r.Body, 8<<20)` on `PostCompanies` | Compliant with AGENTS.md Rule 4. |
| ✅ SHA-256 key hashing in `ConnectorAuthMiddleware` | No plaintext key persisted to DB or logs. |
| ✅ `ReconcileCompanyOpenStatus` always scoped by `owner_user_id` | Compliant with AGENTS.md Rule 2. Verified in store code and tested. |
| ✅ `TestReconcileCompanyOpenStatus_MultiTenantIsolation` exists | Integration test correctly verifies Company B is unaffected by Owner A's reconcile. |
| ✅ `CONNECTOR_API_KEY` startup guard (`log.Fatalf` if empty) | Compliant with AGENTS.md Rule 16. |
| ✅ `trg_auto_grant_company_owner` trigger documented and present in migration | Schema and doc agree on this trigger. |
| ✅ 60s cache TTL + DB `expires_at` check in `ConnectorAuthMiddleware` | Both cache and DB expiry paths are honoured. |
| ✅ `resolveCompanyID` verifies `X-Company-ID` against `owner_user_id` | Header-supplied company override is correctly scoped to the authenticated user's companies. |

---

## 4. Issue Summary Table

| ID | Severity | Category | File(s) | Description |
| :--- | :---: | :--- | :--- | :--- |
| CRITICAL-01 | 🔴 | Security / Multi-Tenant | `handler/ingestion.go:660` | Unscoped credential UPDATE binds any user's unbound credential to wrong tenant's company |
| CRITICAL-02 | 🔴 | Concurrency / Rule 23 | `cmd/tally_connector/main.go:72-86` | `cloudURL`/`tallyURL`/`apiKey` written unprotected after goroutine spawn |
| HIGH-01 | 🟠 | Concurrency / Liveness | `cmd/tally_connector/ui.go:126-167` | Outbound HTTP calls made while holding `syncStateMu.RLock()` |
| HIGH-02 | 🟠 | Error Handling | `handler/ingestion.go:621` | DB error from `owner_user_id` lookup silently discarded |
| MEDIUM-01 | 🟡 | Doc vs Code | `tallyxml/company.go` + `main.go:471` | Doc describes streaming XML; implementation uses `io.ReadAll` buffer |
| MEDIUM-02 | 🟡 | Concurrency | `auth/connector_auth.go:32` | `ClearKeyCache()` replaces `sync.Map` via plain assignment — not goroutine-safe |
| LOW-01 | 🔵 | Documentation | Workflow Doc Section 4.1 | `credential_events` schema wrong (PK type, column names, missing event types) |
| LOW-02 | 🔵 | Test Coverage | Workflow Doc Section 7 | `TestConnectorAuthMiddleware_PreBinding` claimed but absent; pre-binding path untested at middleware layer |

---

## 5. Recommended Remediation Priority

1. **CRITICAL-01** — Fix the unscoped credential `UPDATE` immediately. Scope it to `user_id = ownerUserID`. This is an active multi-tenant data isolation breach.
2. **CRITICAL-02** — Move the `StartControlPanelServer` goroutine launch to after all global variable initialization in `main()`, eliminating the concurrent write/read race.
3. **HIGH-01** — Refactor `handleLocalCursors`: copy cursor values under lock, release lock, then make network calls.
4. **MEDIUM-02** — Replace `keyCache = sync.Map{}` with a range-delete: `keyCache.Range(func(k, _ any) bool { keyCache.Delete(k); return true })`.
5. **HIGH-02** — Log and return HTTP 500 when the `owner_user_id` lookup returns a non-`ErrNoRows` error.
6. **LOW-02** — Add `TestConnectorAuthMiddleware_PreBinding` covering the `company_id IS NULL, user_id valid` auth path.
7. **LOW-01 / MEDIUM-01** — Update workflow doc to reflect actual implementation (buffer not stream, correct `credential_events` schema).

---

## 6. Files Reviewed

| File | Purpose |
| :--- | :--- |
| [`cmd/tally_connector/main.go`](file:///D:/TALLY_PROJECTS/business_data_view/cmd/tally_connector/main.go) | Daemon sync ticker, `syncCompanies()` |
| [`cmd/tally_connector/ui.go`](file:///D:/TALLY_PROJECTS/business_data_view/cmd/tally_connector/ui.go) | Local control panel HTTP server |
| [`internal/tallyxml/company.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/tallyxml/company.go) | TDL XML builder and parser |
| [`internal/tallywire/types.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/tallywire/types.go) | Wire DTO types including `CompanyEntry` |
| [`internal/auth/connector_auth.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/auth/connector_auth.go) | Connector API key auth middleware and cache |
| [`internal/auth/auth_test.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/auth/auth_test.go) | Auth middleware unit tests |
| [`internal/handler/ingestion.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/handler/ingestion.go) | `PostCompanies()` HTTP handler |
| [`internal/store/company.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/store/company.go) | `IngestDiscoveredCompany()`, `ReconcileCompanyOpenStatus()` |
| [`internal/store/store.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/store/store.go) | `DBTX` interface |
| [`internal/store/store_integration_test.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/store/store_integration_test.go) | Integration tests for company discovery |
| [`migrations/0001_init.up.sql`](file:///D:/TALLY_PROJECTS/business_data_view/migrations/0001_init.up.sql) | `tally.companies` and `tally.connector_credentials` schema |
| [`migrations/0005_multi_tenant_foundations.up.sql`](file:///D:/TALLY_PROJECTS/business_data_view/migrations/0005_multi_tenant_foundations.up.sql) | `tally.credential_events` table schema |
| [`migrations/0006_credential_user_id.up.sql`](file:///D:/TALLY_PROJECTS/business_data_view/migrations/0006_credential_user_id.up.sql) | `user_id` column added to `connector_credentials` |
