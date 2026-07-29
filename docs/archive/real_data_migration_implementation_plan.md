# Real Data Migration — Implementation Plan

**Created:** 2026-07-24  
**Status:** Ready for implementation  
**Prerequisite:** `docs/reviews/code_review_2.md` and `docs/reviews/web_frontend_review_1.md` are implemented first  
**Reference:** `docs/pending/real_data_migration_plan_handoff.md`

---

## Context

This plan assumes both review documents (`code_review_2.md`, `web_frontend_review_1.md`) have already been fully implemented. That means the following are already done by the time this cleanup starts:

- All API errors are surfaced to the user (no more `.catch(() => null)`)
- The double API call guard (`if (!companyId) return;`) is in place on all report pages
- `selectSearchResult` correctly omits `?company_id=` when no company is selected
- `LogStreamer` initialises with an empty array
- `handlePostCompanies` LIMIT 1 fallback is removed
- `ReconcileCompanyOpenStatus` is tenant-scoped
- `ReconcileTombstones` inverted guard is fixed (and its test updated)
- Missing body size limits are added to all five handlers
- Google Fonts (`Inter`, `JetBrains Mono`) are loaded in `app.html`
- `embed.go` fallback no longer uses a CWD-relative disk path

**What this plan adds on top of that:** remove all fictitious/demo data entry points, wire every static page to real endpoints, and build the missing auth, credential, and admin flows that make the application usable with a real Tally company from day one.

The target path is: **Login → Generate connector key → Real Tally sync → Real data in UI**

---

## How to Read This Plan

Each phase is independently deployable and testable. Implement in order. Each section names the file, states the problem, and states the fix. Derive exact implementation from the existing code patterns in the file rather than inventing new patterns.

---

## Phase 1 — Strip All Hardcoded Demo Values

**Goal:** Make it impossible for the system to authenticate or run with fake credentials. Every hardcoded demo string must be removed. Where the value is required, the application must fail loudly if it is absent — not silently use a fake default.

### 1.1 `cmd/tally_connector/main.go`

**Problem — line ~47:** Falls back to `"demo_connector_key_123"` when `CONNECTOR_API_KEY` env var is absent.  
**Fix:** Remove the fallback entirely. If `CONNECTOR_API_KEY` is empty at startup, `log.Fatalf` and exit. The connector cannot do anything useful without a real key.

**Problem — lines ~117, ~344, ~532:** Falls back to `"Demo Company"` in three places when Tally company discovery returns nothing or an empty name.  
**Fix:** Remove all three fallbacks. When discovery returns nothing, log the result clearly (`"no companies currently open in Tally"`) and skip the sync cycle. Do not invent a company name.

### 1.2 `web/server/src/lib/api.ts`

**Problem — lines 3–8:** `getJWTToken()` falls back to `'demo_token_123'` when `localStorage` has no token.  
**Fix:** Return an empty string when no token is present. Update `request()` to omit the `Authorization` header when the token is empty (rather than sending `Bearer `). The route guard added in Phase 5 will prevent unauthenticated users from reaching any page that calls the API, so this code path only runs if someone bypasses the guard — in which case the server's 401 response will be surfaced as an error (already handled by the review implementation).

### 1.3 `web/connector/src/components/ConfigDrawer.svelte`

**Problem — line ~12:** `apiKey` state initialised to `'demo_connector_key_123'`.  
**Fix:** Initialise to `''`. The `type="password"` input will render blank, prompting the user to enter a real key generated via the admin UI (Phase 6).

### 1.4 `.env.example`

**Problem — line 39:** `CONNECTOR_API_KEY=demo_connector_key_123` ships as a working default.  
**Fix:** Change to `CONNECTOR_API_KEY=` with a comment: `# Generate via Admin UI → Companies → Generate Connector Key`. No demo value should appear in example config.

---

## Phase 2 — Remove the Seed Script

**Goal:** Eliminate the mechanism that writes fake financial data into the database.

### 2.1 Delete `cmd/seed/`

Delete the entire `cmd/seed/` directory and the compiled `seed.exe` from the project root. The seed script creates a demo user, demo company, the `demo_connector_key_123` credential, fake ledgers, and fake vouchers. Once deleted, no automated path exists to re-introduce fictitious data.

Check the project for any `Makefile`, `README.md`, or CI script targets that reference `cmd/seed` or `seed.exe` and remove or update them.

### 2.2 `.env.example` — remove demo `COMPANY_ID`

**Problem:** Line 44 ships with `COMPANY_ID=00000000-0000-0000-0000-000000000001` — the fixed UUID of the demo company created by the seed script. After deleting the seed script, this UUID points to nothing and will mislead developers trying to configure a real environment.  
**Fix:** Remove the `COMPANY_ID` line from `.env.example` entirely, or replace it with a comment: `# COMPANY_ID=<uuid> — set to a real company UUID after first sync`.

---

## Phase 3 — Replace Every Static Frontend Page with a Real Data Fetch

**Goal:** No page in the UI should display hardcoded rows, amounts, or log lines. If the backing endpoint does not exist yet, render a clear empty state — never fake data.

### 3.1 `web/server/src/routes/admin/sync-runs/+page.svelte`

**Problem:** The page displays three hardcoded rows (`RUN-9812`, `RUN-9811`, `RUN-9810` for "Acme Enterprise Ltd"). No API call is made.  
**Fix:** Replace the hardcoded rows with a `$effect` that calls `api.admin.syncRuns(companyId)`. Guard with `if (!companyId) return;`. Render a loading skeleton while fetching, and an empty-state row when the array is empty. The backend endpoint for this is built in Phase 4.1.

### 3.2 `web/server/src/routes/admin/system-logs/+page.svelte`

**Problem:** Hardcoded log lines reference `"Acme Enterprise Ltd"`, `cfo@acme.com`, `demo-company-1`. No API fetch.  
**Fix:** Remove all hardcoded rows. Render a "No server logs available" empty state. If a real log endpoint is built in a later iteration, this page can be wired up then. Do not leave fictitious company names in the UI under any circumstance.

### 3.3 `web/server/src/routes/audit/statutory/+page.svelte`

**Problem:** Hardcoded GST/TDS figures (₹225,000 CGST, ₹180,000 SGST, ₹450,000 IGST, etc.). There is no backend endpoint for statutory summaries.  
**Fix:** Remove all hardcoded figures. Render an empty state: "Statutory compliance summary is not yet available." This is deferred functionality — do not wire to a non-existent endpoint.

### 3.4 `web/server/src/routes/dashboard/readiness/+page.svelte`

**Problem:** Shows `"PostgreSQL: Connected (12 connections)"`, `"AlterID Watermark: 15,420"`, `"gpt-4o: Structured Schema Valid"` as static strings. None reflect actual system state.  
**Fix:** Wire to `GET /v1/admin/health` (built in Phase 4.3). Show real pool stats, last sync watermark, and connector credential status. Render a loading skeleton while fetching, and fallback labels ("Unknown") for values that cannot be determined.

### 3.5 `web/server/src/routes/dashboard/overview/+page.svelte`

**Problem:** All metric card state is initialised to zeroes and never updated — there is no `$effect` and no API call. The page is purely decorative.  
**Fix:** Add a `$effect` guarded with `if (!companyId) return;` that calls `api.dashboard.overview(companyId)` and populates `overviewData`. Render loading skeletons while fetching. The backend endpoint is built in Phase 4.2.

### 3.6 `web/server/src/routes/reports/ledgers/+page.svelte`

**Problem:** `ledgers` initialised as an empty array with no fetch — search works but has nothing to search.  
**Fix:** Add a `$effect` guarded with `if (!companyId) return;` that calls `api.reports.ledgers(companyId)`. The backend endpoint is built in Phase 4.4.

### 3.7 `web/server/src/routes/reports/vouchers/+page.svelte`

**Problem:** Same as ledgers — empty state, no API call.  
**Fix:** Add a `$effect` guarded with `if (!companyId) return;` that calls `api.reports.vouchers(companyId)`. The backend endpoint is built in Phase 4.5.

### 3.8 `web/server/src/routes/reports/trial-balance/+page.svelte`

**Problem — lines ~62–64:** Summary row totals are hardcoded (`₹ 8,450,000.00` for both Dr and Cr). These do not reflect the actual fetched `nodes`.  
**Fix:** Compute summary totals as `$derived` values from the `nodes` array. Sum the numeric fields (`opening_balance`, `debit_total`, `credit_total`, `closing_balance`) across all nodes using `apd`-style precision if computing in Go, or `toFixed(2)` formatted display sums in the frontend. The summary row should show `₹ 0.00` when no data has loaded.

---

## Phase 4 — Build Missing Backend Endpoints

**Goal:** Provide real server-side data for every page wired in Phase 3. Each endpoint follows the existing handler pattern: authenticate via JWT middleware, scope via `WithTenantTx`, query the database, return JSON.

### 4.1 `GET /v1/admin/sync-runs`

Query `tally.sync_runs` for the authenticated company, ordered by `started_at DESC`, limit 50. Return fields: `run_id`, `status`, `started_at`, `completed_at`, `vouchers_synced`, `error_message`. The table already exists and is written to by `handlePostVouchers`. This is a read-only query — use `BEGIN READ ONLY` or a direct pool query rather than a write transaction.

Register the handler on the router in `cmd/server/main.go`.

### 4.2 `GET /v1/dashboard/overview`

Return aggregated KPIs for the authenticated company. Query the existing `reports.*` and `analytics.*` views. Suggested response shape:

```json
{
  "sales_revenue":    "0.00",
  "gross_margin_pct": "0.00",
  "net_profit":       "0.00",
  "anomalies_count":  0,
  "recent_vouchers":  []
}
```

Return zeroes and empty arrays for any section that has no data — never return null for a numeric field that the frontend will format as currency.

### 4.3 `GET /v1/admin/health` (extended)

Extend or replace the existing `/v1/health` endpoint with an admin-scoped route requiring JWT. Return:

```json
{
  "db_pool": { "acquired": 2, "idle": 3, "max": 25 },
  "last_sync_alter_id": 15420,
  "last_sync_at": "2026-07-24T10:00:00Z",
  "connector_credential_exists": true
}
```

- Pool stats from `pgxpool.Pool.Stat()`
- Last sync watermark from `tally.sync_cursors` for the authenticated company
- Connector credential existence from `tally.connector_credentials`

The existing public `/v1/health` (returns `{ status: "ok" }`) should remain untouched — this is a new admin-only route.

### 4.4 `GET /v1/reports/ledgers`

Query `tally.ledgers` for the authenticated company. Return `name`, `group_name`, `opening_balance`, `closing_balance`. Support optional `?search=` query parameter for name filtering (`ILIKE '%search%'`). Follow the pattern of the existing `handleGetTrialBalance` handler.

### 4.5 `GET /v1/reports/vouchers`

Query `tally.vouchers` for the authenticated company, optionally filtered by `?fiscal_year=` and `?type=`. Return the 500 most recent vouchers. Include header fields (`voucher_number`, `voucher_type`, `vch_date`, `amount`, `narration`) — do not join `voucher_lines` for the list view; save that for a future detail endpoint.

### 4.6 `POST /v1/auth/login`

Check whether this endpoint already exists in `cmd/server/main.go` before building it. If it does not exist: accept `{ email, password }` JSON body, query `tally.users` for the email, verify the password against `password_hash` using `bcrypt.CompareHashAndPassword`, return a signed JWT using the existing `internal/auth` JWT infrastructure. Return `401` on any failure with a generic `"Invalid credentials"` message — do not distinguish between "user not found" and "wrong password".

### 4.7 `POST /v1/admin/credentials`

Accept a JWT-authenticated request (no body required). Generate a 32-byte cryptographically random key using `crypto/rand`. Compute the SHA-256 hash. Insert into `tally.connector_credentials` linked to the authenticated company (`is_active = TRUE`). Return the plaintext key once in the response body. It is never stored in plaintext and cannot be retrieved again.

### 4.8 Extend `web/server/src/lib/api.ts`

Add client methods for all new endpoints following the existing `request<T>(...)` pattern. Since the review implementation has already replaced `.catch(() => null)` with proper error propagation, new methods should use the same improved pattern — not the old swallow-and-return-null approach.

Methods to add:
- `api.auth.login(email, password)` — no auth header needed for this call
- `api.admin.syncRuns(companyId)`
- `api.admin.healthExtended()`
- `api.admin.generateCredential()` — maps to `POST /v1/admin/credentials`
- `api.dashboard.overview(companyId)`
- `api.reports.ledgers(companyId, search?)`
- `api.reports.vouchers(companyId, fiscalYear?, type?)`

---

## Phase 5 — Authentication UI

**Goal:** Users must log in before reaching any data page. There is currently no login page, no login flow, and no route guard in the `web/server/` source tree.

### 5.1 `web/server/src/routes/login/+page.svelte` [NEW FILE]

Create a login page at the `/login` route. It should:
- Have an email and password form
- Call `api.auth.login(email, password)` on submit
- On success: store the returned JWT in `localStorage` under key `'jwt_token'`, then `goto('/app/dashboard/overview')` (or the originally requested URL if preserved)
- On failure: display an inline error message ("Invalid credentials") — use the same error state pattern established by the review implementation
- The login page must be excluded from the route guard (see 5.2)

The login page does not need an elaborate design — a centred card with the application logo, email field, password field, and a submit button is sufficient.

### 5.2 Route guard — `web/server/src/routes/+layout.svelte`

Add an `onMount` block at the top of the layout component that checks `localStorage.getItem('jwt_token')`. If absent, call `goto('/login')` from `$app/navigation` immediately — before any API calls are made.

Do NOT put this in `+layout.ts` `load()` — SvelteKit's `redirect()` helper is for SSR. This app uses `ssr = false` (adapter-static), so the redirect must be done client-side via `goto()`.

This guard covers the **initial page load** case (no token in storage). Mid-session token expiry (a 401 response after the page has loaded) is handled separately in Phase 7.1.

### 5.3 First admin user — bootstrap without a seed script

With the seed script deleted, the very first user cannot log in because no user record exists. Provide an alternative:

**Recommended — `cmd/admin/main.go` (new CLI command):**  
A minimal `create-user` command that accepts `--email` and `--password` flags, hashes the password with `bcrypt`, and inserts a single row into `tally.users`. No financial data is created. This is a one-time operator command run during initial deployment. It is explicitly not a seed script — it creates only an account, not demo data.

This command lives in a new `cmd/admin/` directory. The binary should be named `admin` and documented in `README.md` under a "First-time setup" section.

---

## Phase 6 — Connector Credential Creation UI

**Goal:** A real connector API key must be generatable through the UI without direct database access.

### 6.1 Admin UI — generate connector key

Add a "Generate Connector Key" action to the admin companies page (`admin/companies/+page.svelte`) or a new `admin/credentials/+page.svelte`. The flow:

1. User clicks "Generate Connector Key" for a given company
2. A confirmation modal opens with a warning: "This key will only be shown once. Copy it before closing."
3. On confirm, call `api.admin.generateCredential()`
4. Display the returned plaintext key in a read-only input with a copy-to-clipboard button
5. On modal close, the key is gone — the user must generate a new one if lost

### 6.2 `admin/companies/+page.svelte` — wire the "Add New Company" button

The existing "Add New Company" button has no click handler. Wire it to a modal or inline form that calls `POST /v1/companies` (if that endpoint exists) or at minimum displays a "not yet implemented" notice. Do not leave a non-functional button on an admin page.

---

## Phase 7 — 401 Redirect Behaviour

**Note:** General error surfacing (blank-page-vs-error-state problem) is already handled by the review implementation. This phase covers the specific behaviour needed when fictitious tokens are removed: a 401 response must redirect to login, not just show an error panel.

### 7.1 `web/server/src/lib/api.ts` — intercept 401 globally

In the `request()` function, after the `if (!response.ok)` check, add a special case before throwing: if `response.status === 401`, call `localStorage.removeItem('jwt_token')` to clear the stale token, then `goto('/login')`. This ensures any mid-session token expiry triggers a clean logout and re-auth flow rather than showing an error panel on every data page.

This is a targeted addition to the existing `request()` error-throw path already established by the review implementation. The Phase 5.2 `onMount` guard handles the case where there is no token at all on initial load; this handles the case where the token exists but is expired or revoked.

---

## Production-Readiness Checklist

Before considering the cleanup complete, verify each item manually:

- [ ] `cmd/seed/` directory deleted; `seed.exe` deleted
- [ ] `CONNECTOR_API_KEY=demo_connector_key_123` removed from `.env.example`
- [ ] `COMPANY_ID=00000000-0000-0000-0000-000000000001` removed from `.env.example`
- [ ] `"demo_token_123"` does not appear anywhere in the codebase (`grep -r "demo_token" .`)
- [ ] `"demo_connector_key_123"` does not appear anywhere (`grep -r "demo_connector_key" .`)
- [ ] `"Demo Company"` does not appear anywhere (`grep -r "Demo Company" .`)
- [ ] `"Acme Enterprise"` does not appear in any frontend file (`grep -r "Acme" web/`)
- [ ] `/login` route exists and redirects to overview on success
- [ ] `cmd/admin create-user` works end-to-end against a fresh database
- [ ] After running `create-user`, logging in gives a valid JWT and loads the dashboard with real (empty) data
- [ ] Generating a connector key via the UI and configuring the connector produces a real sync
- [ ] After a real sync, trial balance, P&L, and balance sheet pages show real data
- [ ] After removing the JWT from localStorage, refreshing any page redirects to `/login`

---

## Best Practices Going Forward

These rules exist to prevent the same class of problems from being reintroduced. Any AI coding tool working on this codebase should treat these as standing constraints, not suggestions.

### BP-1 — No Hardcoded Fallback Credentials, Ever

If a required configuration value is absent, the component must fail at startup — not silently substitute a demo value. Hardcoded fallback credentials are not a development convenience; they are a security vulnerability waiting to reach production.

**Pattern to follow:** Read from env, validate at startup, `log.Fatalf` if absent.  
**Pattern to reject:** `os.Getenv("KEY") || "demo_key_123"`

### BP-2 — No Static Data in Frontend Pages

A page that exists in the route tree must either fetch from a real endpoint or render a defined empty state. There is no middle ground where hardcoded rows stand in as "placeholder" data. Hardcoded rows are indistinguishable from live data to users and create false confidence in a system's correctness.

**Pattern to follow:** `$effect(() => { if (!companyId) return; api.x(companyId).then(...) })` + empty state component.  
**Pattern to reject:** Hard-coded arrays of `{ id: "RUN-9812", company: "Acme Enterprise Ltd" }` in frontend state.

### BP-3 — All API Errors Must Be Observable

Swallowing errors with `.catch(() => null)` converts server failures, auth errors, and network timeouts into silent blank pages. Users cannot distinguish "no data" from "something is broken". Once the error is swallowed, it is also unloggable and undebuggable.

**Pattern to follow:** Propagate errors to state; render an error panel with the message; log to console in development.  
**Pattern to reject:** `.catch(() => null)`, `.catch(() => ({ data: [] }))`, `_ = err` on the Go side.

### BP-4 — Every Database Query in a Multi-Tenant System Must Be Tenant-Scoped

Any `UPDATE`, `DELETE`, or `SELECT` that does not include a `WHERE owner_user_id = $1` or `WHERE company_id = $1` clause (or is not already inside a `WithTenantTx` RLS context) is a cross-tenant data hazard. Even if there is currently only one tenant, write the query as if there are a hundred.

**Pattern to follow:** Use `WithTenantTx` for all data access; for queries that operate across all companies (e.g., company discovery), always pass `owner_user_id` as a parameter.  
**Pattern to reject:** `UPDATE tally.companies SET currently_open = FALSE` with no WHERE clause.

### BP-5 — No `LIMIT 1` Without `ORDER BY` in Multi-Tenant Queries

`SELECT id FROM tally.users LIMIT 1` is non-deterministic — it returns whichever row the query planner happens to visit first. In a multi-tenant context this silently assigns data to a random user. When a fallback lookup is genuinely needed, it must be explicit about which row it wants.

**Pattern to follow:** Either require the calling context to supply the owner explicitly, or fail with an error if the owner cannot be determined.  
**Pattern to reject:** `LIMIT 1` as a fallback for "I don't know which user this should belong to".

### BP-6 — Seed Scripts Must Not Mix Account Setup with Demo Data

A seed script that creates both a user account AND financial demo data (ledgers, vouchers, companies) conflates two different concerns: bootstrapping the system for real use vs. populating it with fake data for demos. These must be separate:

- Account bootstrapping: a `cmd/admin create-user` CLI — creates only a user, no financial records
- Demo data: explicitly named, clearly labelled, never auto-run, never referenced in production deployment docs

Any new script that writes financial records to the database must be named with `demo_` or `fixture_` and must not be part of any production deployment checklist.

### BP-7 — Auth Bypass Modes Must Be Visibly Dangerous

Dev-only authentication bypass (`ALLOW_DEV_ANONYMOUS=true`) must print a loud startup warning every time the server starts in that mode. It must never be the default. It must not appear in `.env.example` as a suggested configuration.

**Pattern to follow:**
```go
if cfg.AllowDevAnonymous {
    log.Println("⚠️  WARNING: ALLOW_DEV_ANONYMOUS=true — all JWT authentication is bypassed. NEVER run in production.")
}
```

### BP-8 — New Frontend Routes Require Three Things

When adding any new route to `web/server/src/routes/`:

1. **A real data fetch** — a `$effect` with a `if (!companyId) return;` guard calling an API method
2. **A loading state** — a skeleton or spinner shown while `loading = true`
3. **An error state** — an error panel shown when the API call fails

A route that is missing any of these three is not production-ready and should not be merged.

### BP-9 — Connector Fallback Behaviour Must Degrade Gracefully, Not Silently

When the Tally connector cannot find a company, cannot reach the server, or gets an auth error, it must:
- Log the condition clearly with enough context to diagnose from logs alone
- Skip the current sync cycle
- NOT invent a company name or use a demo credential

Exponential backoff (already implemented) handles transient failures. Permanent configuration errors (missing key, unknown company) must terminate the sync cycle and alert loudly — not retry forever with a fake value.

### BP-10 — Tests Must Cover the Failure Path, Not Just the Happy Path

A test that only verifies `err == nil` is not testing the function's correctness — it is testing that the function does not panic. Critical store functions must have tests that:
- Verify the correct data was written (not just that no error occurred)
- Verify that unrelated data was NOT affected (especially for multi-tenant operations)
- Exercise the error path with invalid or missing inputs

For any new store function touching `tally.companies` or cross-tenant data, add a test that inserts two companies under different owners and asserts that operating on one does not affect the other.

---

## Implementation Order

```
Phase 1 → Phase 2 → Phase 3 + Phase 4 (together) → Phase 5 → Phase 6 → Phase 7
  Strip      Delete    Wire pages &                   Auth       Cred       401
  demo vals  seed      build APIs                     UI         UI         redirect
```

Phases 3 and 4 are tightly coupled — for each page being wired, build its endpoint first, then wire the page. Phase 5 is independent of Phase 4 but must be done before Phase 6 is meaningful. Phase 7 is a small addition to `api.ts` and can be done at any point after Phase 5.
