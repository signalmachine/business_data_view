# Code Review — business_data_view

**Reviewed:** 2026-07-22  
**Reviewer:** Antigravity  
**Scope:** All packages under `internal/`, `cmd/`, `migrations/`, and all test files  
**Go Version:** 1.23  
**Revision:** v2 — 3 additional findings, 2 finding corrections, updated schema notes

---

## Overview

The codebase is well-structured with a clean separation of concerns across a multi-binary monorepo.
Core accounting invariants (double-entry arithmetic via APD, RLS tenant isolation, deterministic
UUIDv5 generation, streaming XML parsing) are solidly built. The schema design is production-grade —
composite primary keys, deferred constraint triggers for voucher balance, partial indexes, and
soft-delete tombstone tracking all reflect deliberate design choices.

Several issues warrant attention before this system handles production accounting data, ranging
from correctness bugs to security vulnerabilities and test coverage gaps.

---

## Finding Index

| # | Severity | Category | File | Short Description |
|---|----------|----------|------|-------------------|
| [1](#1-ingestvoucher-spurious-alteration-log-due-to-string-comparison-of-numeric) | 🔴 Critical | Correctness | `store/voucher.go` | Spurious alteration log: string comparison of NUMERIC amount |
| [2](#2-silent-apd-errors-on-inventory-and-batch-qty-parsing) | 🔴 Critical | Correctness | `store/voucher.go` | Silent APD errors on inventory qty strings |
| [3](#3-syncmaster-sends-raw-xml-to-a-json-endpoint-master-sync-always-fails) | 🔴 Critical | Correctness | `cmd/tally_connector/main.go` | Master sync sends XML to JSON endpoint — always HTTP 400 |
| [4](#4-handleanomalies-inner-query-errors-silently-swallowed) | 🔴 Critical | Correctness | `cmd/server/main.go` | Anomaly query errors silently discarded — silent HTTP 200 failure |
| [5](#5-handleanomalies-rowserr-never-checked-after-row-iteration) | 🔴 Critical | Correctness | `cmd/server/main.go` | `rows.Err()` never checked — partial read errors silently lost |
| [6](#6-jwt-middleware-does-not-validate-signing-algorithm) | 🟠 Security | Auth | `auth/jwt_auth.go` | JWT algorithm confusion attack vector |
| [7](#7-dev-anonymous-access-defaults-to-enabled-full-multi-tenant-data-exposure) | 🟠 Security | Auth | `cmd/server/main.go` | Dev-anonymous ON by default — full multi-tenant financial data exposure |
| [8](#8-internal-db-error-details-leaked-in-http-responses) | 🟠 Security | Info Leak | `cmd/server/main.go` | PostgreSQL error internals exposed in HTTP error bodies |
| [9](#9-ai-digest-handler-decodes-body-without-size-limit) | 🟠 Security | DoS | `cmd/server/main.go` | AI digest body unbounded — memory exhaustion risk |
| [10](#10-totalvchamt-is-wrong-for-split-vouchers-with-multiple-debit-legs) | 🟡 Logic | Accounting | `tallyxml/parser.go` | `totalVchAmt` wrong for split vouchers |
| [11](#11-reconciletombstones-fiscalyear-silently-ignored-for-non-voucher-types) | 🟡 Logic | API Design | `store/voucher.go` | `fiscalYear` silently ignored for non-voucher tombstones |
| [12](#12-reconcilemonth-client-failure-masks-mismatch-as-balanced) | 🟡 Logic | Reconcile | `service/reconcile.go` | Tally client error silently masks mismatch |
| [13](#13-reconcilemonth-apd-string-representation-inconsistency-in-result) | 🟡 Logic | Numeric | `service/reconcile.go` | APD representation inconsistency in result amounts |
| [14](#14-store-struct-is-a-dead-abstraction-never-used-by-the-server) | 🟡 Logic | Design | `internal/store/store.go` | `Store` struct bypassed entirely — dead abstraction |
| [15](#15-parseport-is-dead-code) | 🟤 Minor | Cleanup | `cmd/server/main.go` | `parsePort` function defined but never called |
| [16](#16-resolvemultisourceuuid-duplicates-storeresolve-uuid) | 🟤 Minor | Duplication | `internal/multisource/` | `ResolveMultiSourceUUID` is an exact copy of `store.ResolveUUID` |
| [17](#17-backoff-goroutine-blocks-the-ticker-causing-burst-retries-after-recovery) | 🟤 Minor | Reliability | `cmd/tally_connector/main.go` | Sync backoff blocks ticker, causes burst on recovery |
| [18](#18-openai-go-alpha-uses-chat-completions-api-not-responses-api) | 🟤 Minor | Dependency | `go.mod`, `cmd/server/main.go` | Uses Chat Completions API (alpha); project rules require Responses API |
| [19](#19-ingestvoucher-has-zero-test-coverage) | 🔵 Test Gap | Testing | `store/` | Most critical store function has no unit test |
| [20](#20-reconcilemonth-happy-path-is-never-tested) | 🔵 Test Gap | Testing | `service/reconcile_test.go` | Only invalid input format is covered |
| [21](#21-totalvchamt-not-asserted-in-teststreamparsevouchers) | 🔵 Test Gap | Testing | `tallyxml/parser_test.go` | Buggy `totalVchAmt` field not asserted in parser test |
| [22](#22-groupsgodowns-server-handlers-not-tested) | 🔵 Test Gap | Testing | `cmd/server/server_test.go` | Groups and Godowns handlers omitted from server tests |
| [23](#23-connectorauthmiddleware-only-tests-missing-header-case) | 🔵 Test Gap | Testing | `auth/auth_test.go` | Connector auth tests only one of three paths |
| [24](#24-reconcilemonth-pool-nil-guard-path-not-tested) | 🔵 Test Gap | Testing | `service/reconcile_test.go` | `pool == nil` guard path never exercised |

---

## 🔴 Critical / Correctness Bugs

---

### 1. `IngestVoucher`: Spurious Alteration Log Due to String Comparison of NUMERIC

**File:** [`internal/store/voucher.go:92`](../../../internal/store/voucher.go#L92)

```go
// current — fragile
if hadPrev && prev.Amount != v.Amount {
    if err := logAlteration(...); err != nil { ... }
}
```

**Problem:** `prev.Amount` is obtained by scanning `amount::TEXT` from PostgreSQL, where the column type is `NUMERIC(28,10)`. PostgreSQL renders this as `"1000.0000000000"` (10 decimal places). The incoming wire value `v.Amount` from Tally or multi-source builders may be `"1000.00"` or `"1000"`. These are numerically identical but string-unequal, so **a false alteration log entry is created on every re-sync** of unchanged vouchers with non-normalised amount strings.

**Fix:**
```go
prevD, _, err := apd.NewFromString(prev.Amount)
if err != nil {
    return "", fmt.Errorf("failed to parse stored amount: %w", err)
}
newD, _, err := apd.NewFromString(v.Amount)
if err != nil {
    return "", fmt.Errorf("failed to parse incoming amount: %w", err)
}
if hadPrev && prevD.Cmp(newD) != 0 {
    if err := logAlteration(ctx, db, companyID, voucherGUID,
        prev.AlterID, v.AlterID, "amount", prev.Amount, v.Amount); err != nil {
        return "", fmt.Errorf("failed to log voucher alteration: %w", err)
    }
}
```

---

### 2. Silent APD Errors on Inventory and Batch Qty Parsing

**File:** [`internal/store/voucher.go:184–195`](../../../internal/store/voucher.go#L184-L195)

```go
// current — all parse errors silently discarded
bQty, _, _ := apd.NewFromString(item.BilledQty)
aQty, _, _ := apd.NewFromString(item.ActualQty)
amt,  _, _ := apd.NewFromString(item.Amount)
```

The same pattern repeats for batch allocations (lines 193–195).

**Problem:** Tally sends quantity fields as strings like `"10 Pcs"` or `"5 Nos"` (quantity-with-unit). `apd.NewFromString` cannot parse these and returns `apd.New(0, 0)` on failure — **silently inserting zero for all quantities**. The parser test at `parser_test.go:152` itself uses `BilledQty: "10 Pcs"` as an expected output, confirming that these raw strings reach `IngestVoucher` without sanitisation.

The `parseCleanAmount` function in `tallyxml/parser.go` handles monetary amounts (strips sign, removes commas) but does **not** strip unit suffixes from quantity fields.

**Fix (two-part):**

Part A — in the XML parser, strip unit suffixes from quantity strings:
```go
// parseCleanQty strips trailing unit strings from Tally qty fields.
// "10 Pcs" -> "10", "-5 Nos" -> "5"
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
    return num
}
```

Part B — add proper error handling in `IngestVoucher`:
```go
bQty, _, err := apd.NewFromString(item.BilledQty)
if err != nil {
    return "", fmt.Errorf("invalid billed_qty %q on inventory line %d: %w", item.BilledQty, invIdx, err)
}
```

---

### 3. `syncMaster`: Sends Raw XML to a JSON Endpoint — Master Sync Always Fails

**File:** [`cmd/tally_connector/main.go:158–163`](../../../cmd/tally_connector/main.go#L158-L163)

```go
// current — posts raw XML bytes with application/xml content type
req, err := http.NewRequestWithContext(ctx, "POST", url, bytes.NewBuffer(xmlBytes))
req.Header.Set("Content-Type", "application/xml")
```

**Problem:** The server handlers for `/api/v1/masters/ledgers`, `/api/v1/masters/groups`, etc. all call `json.NewDecoder(r.Body).Decode(...)`. They accept **JSON only**. Posting raw Tally XML will always result in HTTP 400 Bad Request. This means **no master data (ledgers, groups, stock items, godowns) is ever synced** via the connector. Voucher sync is unaffected because `syncVouchers` correctly parses the XML into Go structs and re-serialises as JSON before posting — but `syncMaster` is missing this transformation step entirely.

**Fix:** Parse the XML for each master type into typed Go structs, wrap in the expected JSON payload, and post as `application/json`. For example, for ledgers:

```go
// After reading xmlBytes from Tally, parse and transform:
type tallyLedgerXML struct {
    Name           string `xml:"NAME"`
    AlterID        int64  `xml:"ALTERID"`
    Parent         string `xml:"PARENT"`
    // ... other fields
}
// ... unmarshal, build []tallywire.LedgerEntry, marshal to JSON
jsonPayload, _ := json.Marshal(map[string]any{"ledgers": ledgerEntries})
req, err := http.NewRequestWithContext(ctx, "POST", url, bytes.NewBuffer(jsonPayload))
req.Header.Set("Content-Type", "application/json")
```

Alternatively, since the XML parsing structs already exist in `tallyxml` for vouchers, extend that package to cover masters similarly.

---

### 4. `handleAnomalies`: Inner Query Errors Silently Swallowed

**File:** [`cmd/server/main.go:688–800`](../../../cmd/server/main.go#L688-L800)

```go
// current — error from Query is silently ignored
rows1, err := tx.Query(r.Context(), `SELECT ... FROM analytics.gst_tax_mismatch ...`)
if err == nil {
    for rows1.Next() { ... }
    rows1.Close()
}
// err from Query is discarded; rows2, rows3 ... same pattern
```

**Problem:** If any analytics view (`analytics.gst_tax_mismatch`, `analytics.cash_threshold_violations`, etc.) is missing, has a schema mismatch, or returns a query error, the error is **completely discarded**. The handler returns HTTP 200 with an empty `[]` anomaly list, indistinguishable from a legitimate "no anomalies found" response. These views were already the subject of migration `0003_compliance_view_fixes`, meaning they have changed at least once — this silent failure pattern makes debugging extremely hard.

**Fix:** Propagate query errors within the `WithTenantTx` closure:
```go
err = store.WithTenantTx(r.Context(), pool, companyID, func(tx pgx.Tx) error {
    rows1, err := tx.Query(r.Context(), `SELECT party_ledger, mismatch_reason FROM analytics.gst_tax_mismatch WHERE company_id = $1`, companyID)
    if err != nil {
        return fmt.Errorf("gst_tax_mismatch query failed: %w", err)
    }
    defer rows1.Close()
    for rows1.Next() {
        // ...
    }
    if err := rows1.Err(); err != nil {
        return err
    }
    // repeat for rows2 ... rows7
    return nil
})
```

---

### 5. `handleAnomalies`: `rows.Err()` Never Checked After Row Iteration

**File:** [`cmd/server/main.go:691–800`](../../../cmd/server/main.go#L691-L800)

This is a companion to Finding #4 and distinct from it. Even in the current code where `err == nil` guards the iteration, **`rows.Err()` is never called** after the `rows.Next()` loop ends:

```go
// current — rows.Err() completely absent
if err == nil {
    for rows1.Next() {
        var party, reason string
        if rows1.Scan(&party, &reason) == nil {
            items = append(items, ...)
        }
    }
    rows1.Close()  // no rows1.Err() check
}
```

**Problem:** In `pgx/v5`, `rows.Next()` returns `false` both when all rows are consumed normally *and* when a network or server error occurs mid-stream. The only way to distinguish these is to call `rows.Err()` after the loop. Without this check, a mid-result network error silently produces a **truncated anomaly list** — some rows returned, the rest silently missing — with no indication to the caller that the result is incomplete. Given that this is a compliance audit feature, partial results presented as complete is a meaningful correctness failure.

**Fix:** Always check `rows.Err()` after every iteration loop (this applies to all seven query blocks in this handler):
```go
for rows1.Next() {
    // scan ...
}
if err := rows1.Err(); err != nil {
    return fmt.Errorf("error iterating gst_tax_mismatch rows: %w", err)
}
```

Note: `rows.Close()` should be called via `defer` rather than manually at the end — this ensures the connection is released even when returning early on error.

---

## 🟠 Security Issues

---

### 6. JWT Middleware Does Not Validate Signing Algorithm

**File:** [`internal/auth/jwt_auth.go:36–38`](../../../internal/auth/jwt_auth.go#L36-L38)

```go
// current — no algorithm check
token, err := jwt.ParseWithClaims(tokenStr, claims, func(t *jwt.Token) (any, error) {
    return jwtSecret, nil
})
```

**Problem:** The key function returns the HMAC secret without verifying that the token's `alg` header matches the expected signing method. This is vulnerable to the [JWT algorithm confusion attack](https://auth0.com/blog/critical-vulnerabilities-in-json-web-token-libraries/):

- An attacker could forge a token with `"alg": "none"` (accepted by some older library versions).
- Or present an RS256-signed token using the HMAC secret as the public key input.

**Fix:**
```go
token, err := jwt.ParseWithClaims(tokenStr, claims, func(t *jwt.Token) (any, error) {
    if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok {
        return nil, fmt.Errorf("unexpected signing method: %v", t.Header["alg"])
    }
    return jwtSecret, nil
})
```

---

### 7. Dev-Anonymous Access Defaults to Enabled — Full Multi-Tenant Financial Data Exposure

**File:** [`cmd/server/main.go:79`](../../../cmd/server/main.go#L79)

```go
// current — defaults to TRUE when env var is unset
allowDevAnon := os.Getenv("ALLOW_DEV_ANONYMOUS") != "false"
```

**Problem:** If `ALLOW_DEV_ANONYMOUS` is not set in the environment (e.g., a freshly deployed Docker container without an explicit `.env` file), `os.Getenv` returns `""`, and `"" != "false"` is `true`.

The full exposure chain is:
1. `allowDevAnon = true` → `JWTAuthMiddleware` places `uuid.Nil` in context instead of rejecting the request.
2. `ValidateUserCompanyAccess` in `tenant.go` has an explicit bypass: `if userID == uuid.Nil { return true, nil }`.
3. A `company_id` UUID must still be provided as a query parameter — but this is public and guessable (or enumerable via UUID scanning).
4. **Result:** Any unauthenticated client that knows or guesses a `company_id` can read the full trial balance, P&L, balance sheet, and all compliance anomalies for that company without any credentials.

This is a complete multi-tenant financial data exposure, not just an access control bypass. The `uuid.Nil` bypass in `ValidateUserCompanyAccess` compounds the problem — it was likely introduced for dev convenience but is now the enabling mechanism for this vulnerability.

**Fix:** Invert the logic to require an explicit opt-in:
```go
allowDevAnon := os.Getenv("ALLOW_DEV_ANONYMOUS") == "true"
```

Also review whether the `uuid.Nil` bypass in `ValidateUserCompanyAccess` should be removed or restricted to a separate dev-only build tag.

---

### 8. Internal DB Error Details Leaked in HTTP Responses

**File:** [`cmd/server/main.go`](../../../cmd/server/main.go) — multiple handlers

```go
// repeated pattern in handlePostLedgers, handleTrialBalance, handlePnL, etc.
http.Error(w, err.Error(), http.StatusInternalServerError)
```

**Problem:** `err.Error()` can include raw PostgreSQL error text, revealing internal schema details such as table names, column names, constraint names, and query fragments. This is a standard CWE-209 (Information Exposure Through Error Messages) vulnerability.

A second form of this leak exists in `handlePostVouchers`: failed vouchers are returned in the `rejected` JSON array with `"reason": fmt.Sprintf("ingestion failure: %v", err)`. This exposes the full internal error string (including any PostgreSQL detail) to the caller through a 200 OK response body.

**Fix:** Log the detailed error server-side and return a generic message to clients:
```go
log.Printf("[Handler Error]: %v", err)
http.Error(w, "Internal server error", http.StatusInternalServerError)
```

For the rejected voucher list, use a sanitised reason string:
```go
log.Printf("[Voucher Ingest Error] GUID %s: %v", identifier, err)
rejected = append(rejected, rejectedItem{
    GUID:   identifier,
    Reason: "ingestion failure", // do not include err.Error() here
})
```

This applies to all handler functions: `handlePostVouchers`, `handlePostLedgers`, `handlePostStockItems`, `handlePostGroups`, `handlePostGodowns`, `handleGetSyncStatus`, `handleTrialBalance`, `handlePnL`, `handleBalanceSheet`, `handleAnomalies`.

---

### 9. AI Digest Handler Decodes Body Without Size Limit

**File:** [`cmd/server/main.go:828`](../../../cmd/server/main.go#L828)

```go
// current — no body size limit, decode error also discarded
json.NewDecoder(r.Body).Decode(&req)
```

**Problem:** Unlike `handlePostVouchers` (which applies `http.MaxBytesReader(w, r.Body, 32<<20)`), the AI digest handler reads `r.Body` without any size constraint. A client can POST an arbitrarily large `anomaly_json` string, exhausting server memory before the payload is forwarded to OpenAI. The decode error is also silently discarded, so malformed JSON is transparently sent as an empty prompt.

**Fix:**
```go
r.Body = http.MaxBytesReader(w, r.Body, 1<<20) // 1 MB limit

var req struct {
    AnomalyJSON string `json:"anomaly_json"`
}
if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
    http.Error(w, "Invalid request body", http.StatusBadRequest)
    return
}
```

---

## 🟡 Logic / Design Issues

---

### 10. `totalVchAmt` Is Wrong for Split Vouchers with Multiple Debit Legs

**File:** [`internal/tallyxml/parser.go:131–133`](../../../internal/tallyxml/parser.go#L131-L133)

```go
// current — overwrites on each positive (debit) leg
if totalVchAmt == "0.00" || isPos {
    totalVchAmt = cleanAmt
}
```

**Problem:** For a split-payment voucher with multiple debit lines (e.g., debit Bank 500, debit Cash 500, credit Party 1000), `totalVchAmt` is overwritten each time a debit line is encountered. The resulting `totalVchAmt` is `"500"` (the last debit amount), not `"1000"` (the correct total). The `amount` column on `tally.vouchers` will be incorrect for any voucher with more than one debit leg.

The parser test at `parser_test.go:76` only exercises a single debit + single credit case and would not catch this regression.

**Fix:** Accumulate all debit amounts using APD with proper error handling:
```go
apdCtx := apd.BaseContext.WithPrecision(34)
totalAmt := apd.New(0, 0)
for _, le := range v.LedgerEntries {
    isPos := parseBoolDeemed(le.IsDeemedPositive)
    if isPos {
        cleanedAmt := parseCleanAmount(le.Amount)
        lineAmt, _, err := apd.NewFromString(cleanedAmt)
        if err != nil {
            return fmt.Errorf("invalid amount %q on debit leg: %w", cleanedAmt, err)
        }
        if _, err := apdCtx.Add(totalAmt, totalAmt, lineAmt); err != nil {
            return fmt.Errorf("arithmetic error accumulating voucher total: %w", err)
        }
    }
    // ... build lines
}
totalVchAmt = totalAmt.String()
```

> **Note:** The original fix proposed in an earlier draft of this review used `_, _, _` on the `apd.NewFromString` call inside the loop — the same error-suppression pattern as Finding #2. The fix above corrects this.

---

### 11. `ReconcileTombstones`: `fiscalYear` Silently Ignored for Non-Voucher Types

**File:** [`internal/store/voucher.go:257–261`](../../../internal/store/voucher.go#L257-L261)

```go
if recordType == "voucher" {
    rows, err = db.Query(ctx, selectQuery, companyID, fiscalYear)
} else {
    rows, err = db.Query(ctx, selectQuery, companyID)  // fiscalYear silently ignored
}
```

**Problem:** The function signature accepts `fiscalYear string` for all record types, but it is silently dropped for `ledger`, `stock_item`, and `group`. A caller passing a fiscal year for master tombstoning will get no error and no indication that the parameter was ignored. While masters are not FY-scoped (which makes this factually correct), the API is misleading.

**Fix:** Document explicitly in the function signature, or remove the `fiscalYear` parameter and require the caller to pass `""` for non-voucher types with a runtime check:
```go
if recordType != "voucher" && fiscalYear != "" {
    return 0, fmt.Errorf("fiscalYear must be empty for non-voucher record type %q", recordType)
}
```

---

### 12. `ReconcileMonth`: Client Failure Masks Mismatch as "Balanced"

**File:** [`internal/service/reconcile.go:76–88`](../../../internal/service/reconcile.go#L76-L88)

```go
if s.client != nil {
    tallyRep, err := s.client.FetchTallyMonthlyTotals(ctx, start, end)
    if err == nil && tallyRep != nil {
        tallyDebitStr  = tallyRep.DebitTotal
        tallyCreditStr = tallyRep.CreditTotal
    }
    // error is silently discarded
}
// fallback: use local DB values as "Tally totals"
if tallyDebitStr == "" {
    tallyDebitStr = localDebitStr
}
```

**Problem:** When the Tally client fails (network error, Tally offline, etc.), the service silently substitutes local DB values as the Tally reference totals. The comparison then always produces `HasMismatch: false` — **a connectivity failure is indistinguishable from a balanced reconciliation**. This defeats the purpose of the reconcile check.

**Fix:** Return an error when live comparison is unavailable:
```go
if s.client != nil {
    tallyRep, err := s.client.FetchTallyMonthlyTotals(ctx, start, end)
    if err != nil {
        return ReconcileResult{}, fmt.Errorf("tally client unavailable for reconciliation: %w", err)
    }
    if tallyRep != nil {
        tallyDebitStr  = tallyRep.DebitTotal
        tallyCreditStr = tallyRep.CreditTotal
    }
}
```

---

### 13. `ReconcileMonth`: APD String Representation Inconsistency in Result

**File:** [`internal/service/reconcile.go:51`](../../../internal/service/reconcile.go#L51)

The SQL uses `CAST(COALESCE(SUM(...), 0) AS VARCHAR)` which returns `"0"` (no decimal places) when the sum is zero. A non-zero sum returns the PostgreSQL NUMERIC representation (e.g., `"1500.5000000000"`). The `ReconcileResult` fields (`LocalDebit`, `LocalCredit`, etc.) will have inconsistent string representations depending on whether the value is zero or non-zero. This can confuse API consumers expecting a uniform decimal format.

**Fix:** Normalise to two decimal places before storing in the result:
```go
ctx := apd.BaseContext.WithPrecision(28)
// after parsing:
var rounded apd.Decimal
ctx.Quantize(&rounded, dLocalDebit, -2)
res.LocalDebit = rounded.String()
```

---

### 14. `Store` Struct Is a Dead Abstraction — Never Used by the Server

**File:** [`internal/store/store.go`](../../../internal/store/store.go)

`store.go` defines a `Store` struct with a `New()` constructor, pool configuration (max 25 conns, min 5, with lifetime/idle tuning), and `Pool()` / `Close()` methods — a proper production-tuned pool wrapper:

```go
type Store struct { pool *pgxpool.Pool }

func New(ctx context.Context, dsn string) (*Store, error) {
    config.MaxConns = 25
    config.MinConns = 5
    // ... pool tuning
    return &Store{pool: pool}, nil
}
```

However, `cmd/server/main.go` **never calls `store.New()`**. Instead it calls `pgxpool.New(ctx, dsn)` directly with no pool configuration, bypassing all the `MaxConns`, `MinConns`, `MaxConnLifetime`, and `MaxConnIdleTime` tuning:

```go
// cmd/server/main.go:57 — bypasses Store entirely
pool, err := pgxpool.New(ctx, dsn)
```

The result is that:
1. The `Store` struct, `New()`, `Pool()`, and `Close()` methods are dead code in the main binary.
2. The server runs with pgx's default pool settings (unlimited connections, no idle timeout) rather than the tuned settings in `store.New()`.
3. Under high load, the server may open far more than 25 connections, overwhelming a PostgreSQL instance with default `max_connections = 100`.

**Fix:** Use `store.New()` in `cmd/server/main.go` and thread the pool through handlers via `s.Pool()`:
```go
s, err := store.New(ctx, dsn)
if err != nil {
    log.Fatalf("FATAL: Failed to initialize database store: %v", err)
}
defer s.Close()
pool := s.Pool()
```

---

## 🟤 Minor / Style Issues

---

### 15. `parsePort` Is Dead Code

**File:** [`cmd/server/main.go:857–860`](../../../cmd/server/main.go#L857-L860)

```go
func parsePort(portStr string) int {
    p, _ := strconv.Atoi(portStr)
    return p
}
```

This function is defined but never called. The `port` variable is used directly as a string (`":" + port`). Remove this function.

---

### 16. `ResolveMultiSourceUUID` Duplicates `store.ResolveUUID`

**File:** [`internal/multisource/multisource.go:13–20`](../../../internal/multisource/multisource.go#L13-L20)

`multisource.ResolveMultiSourceUUID` is a character-for-character copy of `store.ResolveUUID`:

```go
// store/voucher.go
func ResolveUUID(dataSource, rawID string) uuid.UUID {
    parsed, err := uuid.Parse(rawID)
    if err == nil { return parsed }
    ns := uuid.MustParse("6ba7b810-9dad-11d1-80b4-00c04fd430c8")
    return uuid.NewSHA1(ns, []byte(dataSource+":"+rawID))
}

// multisource/multisource.go — identical
func ResolveMultiSourceUUID(dataSource, rawID string) uuid.UUID { ... }
```

The `multisource_test.go` already imports `store` (for `ValidateDoubleEntry`), so it can call `store.ResolveUUID` directly. Remove `ResolveMultiSourceUUID` and update callers.

---

### 17. Backoff Goroutine Blocks the Ticker, Causing Burst Retries After Recovery

**File:** [`cmd/tally_connector/main.go:307–328`](../../../cmd/tally_connector/main.go#L307-L328)

`handleSyncErrorWithBackoff` is called **synchronously** inside the `startConnectorDaemon` select loop. During backoff (up to 10 minutes), the main goroutine is blocked in `time.After`. The ticker continues firing at its normal interval, and since no one is reading from `ticker.C`, ticks accumulate in the channel buffer (size 1). When backoff ends and the goroutine returns to the select loop, it immediately fires a sync cycle again — defeating the backoff purpose for the first recovery cycle.

**Fix:** Run the backoff in its own goroutine, or use `ticker.Reset()` after recovery:
```go
go func() {
    handleSyncErrorWithBackoff(ctx, err)
}()
```

---

### 18. `openai-go` Alpha Uses Chat Completions API, Not Responses API

**File:** [`go.mod:12`](../../../go.mod#L12), [`cmd/server/main.go:833`](../../../cmd/server/main.go#L833)

```go
// go.mod
github.com/openai/openai-go v0.1.0-alpha.59

// main.go
chatCompletion, err := client.Chat.Completions.New(r.Context(), ...)
```

The `openai-go` dependency is an alpha release. More importantly, the AI digest handler uses the **Chat Completions API** (`client.Chat.Completions.New`), while the project engineering rules mandate using the **Responses API** exclusively.

**Fix:** Upgrade to a stable release if available and migrate to `client.Responses.New(...)` with the Responses API parameters.

---

## 🔵 Test Coverage Gaps

---

### 19. `IngestVoucher` Has Zero Test Coverage

**File:** [`internal/store/`](../../../internal/store/)

`IngestVoucher` is the most complex and most critical function in the store package (~200 lines). It handles:
- TOCTOU snapshot query
- Conditional upsert with alter_id watermark guard
- Alteration log on amount changes
- Delete-and-reinsert of voucher lines via `CopyFrom`
- Bill allocations and cost centers via `CopyFrom`
- Inventory lines and batch allocations via `CopyFrom`
- `hadPrev` state tracking and return values (`"inserted"` / `"updated"` / `"skipped"`)

None of this is tested. The only store tests cover `ResolveUUID` and `ValidateDoubleEntry`.

**Recommendation:** Add integration tests using `pgx` against a test database (e.g., using `testcontainers-go` or a locally running Postgres instance guarded by a build tag), or extract the pure-logic portions into testable functions. At minimum, add unit tests for `logAlteration` and the alteration-comparison logic.

---

### 20. `ReconcileMonth` Happy Path Is Never Tested

**File:** [`internal/service/reconcile_test.go`](../../../internal/service/reconcile_test.go)

The only test is `TestReconcileMonth_InvalidYearMonth`, covering five invalid `yearMonth` format strings. There are no tests for:
- A balanced reconciliation (expected: `HasMismatch: false`)
- A mismatched reconciliation (expected: `HasMismatch: true`)
- A Tally client error (expected: should propagate error per Finding #12)

The mock `mockTallyClient` defined in the test file is never exercised in a meaningful scenario.

---

### 21. `totalVchAmt` Not Asserted in `TestStreamParseVouchers`

**File:** [`internal/tallyxml/parser_test.go:60–81`](../../../internal/tallyxml/parser_test.go#L60-L81)

The first parser test (`TestStreamParseVouchers`) checks `v.TallyGUID`, `v.VchDate`, `v.FiscalYear`, `v.AlterID`, and `v.Lines[0].Amount` and `Side` — but never checks `v.Amount` (the top-level voucher amount). This field is computed by the fragile `totalVchAmt` logic (Finding #10). Adding a `v.Amount` assertion would immediately catch regressions there.

**Add to test:**
```go
if v.Amount != "11800.00" {
    t.Errorf("expected voucher amount '11800.00', got %s", v.Amount)
}
```

---

### 22. Groups/Godowns Server Handlers Not Tested

**File:** [`cmd/server/server_test.go`](../../../cmd/server/server_test.go)

`TestHandlePostMasters_PayloadParsing` covers `handlePostLedgers` and `handlePostStockItems` for both the unauthorised and invalid-JSON cases. `handlePostGroups` and `handlePostGodowns` are omitted, leaving two handlers with no test coverage.

---

### 23. `ConnectorAuthMiddleware` Only Tests Missing-Header Case

**File:** [`internal/auth/auth_test.go:134–150`](../../../internal/auth/auth_test.go#L134-L150)

`TestConnectorAuthMiddleware_MissingHeader` tests only one scenario: a request with no `X-Connector-API-Key` header. The middleware also has:
- An API key present but not found in DB → should return 401
- An API key present and valid → should call next handler with `company_id` in context
- A database error during lookup → should return 500

These paths are untested. Consider extracting the DB lookup into an injectable function or interface for easier mocking.

---

### 24. `ReconcileMonth`: `pool == nil` Guard Path Not Tested

**File:** [`internal/service/reconcile_test.go`](../../../internal/service/reconcile_test.go)

`ReconcileMonth` has an explicit guard at line 38:
```go
if s == nil || s.pool == nil {
    return ReconcileResult{}, fmt.Errorf("database pool is uninitialized")
}
```

The test calls `service.NewReconcileService(nil, &mockTallyClient{})` for the format-validation cases, but those tests return an error at the `time.Parse` step *before* reaching the pool check. There is no test that passes a valid `yearMonth` with a nil pool to exercise this guard specifically. While the guard is correct, it is untested.

---

## Schema / Migration Notes

The migration SQL in `0001_init.up.sql` is well-designed overall. A few observations:

1. **Balance trigger uses `REFERENCING NEW TABLE AS new_table OLD TABLE AS old_table`** (line 361) — this is a statement-level trigger referencing transition tables. This is correct PostgreSQL syntax, but note that `REFERENCING OLD TABLE` is only available for `UPDATE` and `DELETE`, not `INSERT`. For an `INSERT`-only operation, `old_table` will be empty — the trigger handles this gracefully since it unions both tables and groups. Verified correct.

2. **RLS policy references `app.company_id` via `current_setting`** — the `SET LOCAL` approach used in `WithTenantTx` is correct: `SET LOCAL` scopes the setting to the current transaction, and the connection is returned to the pool after the transaction ends, preventing cross-tenant bleed. Verified correct.

3. **`tally.ledgers` missing `data_source` index** — ledgers are filtered by `data_source` in multi-source scenarios but there is no index on `(company_id, data_source)`. Low priority, but worth adding if multi-source ledger queries are frequent.

4. **`tally.voucher_alteration_log` has no FK to `tally.vouchers`** — the log references `voucher_guid` without a foreign key constraint. If a voucher is hard-deleted (outside normal soft-delete flow), orphan log entries would accumulate silently.

5. **`tally.godowns` has no `data_source` column** — `tally.ledgers`, `tally.vouchers`, and `tally.stock_items` all have a `data_source` column with a `CHECK` constraint (allowing `'tally'`, `'stripe'`, `'shopify'`, `'bank_feed'`, `'manual'`). `tally.groups` and `tally.godowns` do not. `IngestGodown` and `IngestGroup` also have no `dataSource` parameter path. If multi-source godown or group management is ever needed, this will require a migration. Currently consistent with the intent (godowns and groups are Tally-only master data), but the asymmetry is worth documenting.

---

## Positive Observations

These are done well and should be preserved:

- **APD arithmetic throughout** — all monetary amounts use `github.com/cockroachdb/apd/v3` with 34-digit precision. No floats anywhere in financial paths. ✅
- **Deferred constraint trigger** — the DB-level voucher balance check (`trg_voucher_balance_check`, `DEFERRABLE INITIALLY DEFERRED`) provides a hard invariant beyond application-level validation. ✅
- **Deterministic UUIDv5 for external IDs** — Stripe/Shopify IDs are mapped via SHA1-based namespace UUIDs, making re-ingestion idempotent. ✅
- **Streaming XML parser** — `StreamParseVouchers` uses `xml.NewDecoder` + `DecodeElement` per voucher, avoiding loading the full Tally XML response into memory. ✅
- **Alter-ID watermark guards** — the `ON CONFLICT DO UPDATE ... WHERE EXCLUDED.alter_id > ...` pattern prevents stale replays from overwriting newer data. ✅
- **Savepoint-per-voucher in batch ingest** — the `tx.Begin()` savepoint pattern in `handlePostVouchers` allows one bad voucher to be rolled back without aborting the entire batch transaction. ✅
- **Table-driven tests** — all tests use table-driven style with `t.Run`, consistent with Go best practices. ✅
- **`context` propagated throughout** — all DB calls use `ctx`, enabling proper timeout and cancellation support. ✅
