# Session Handoff — Real Data Migration Implementation Plan

**Created:** 2026-07-24  
**Status:** Pending — implementation plan to be prepared in a new session  
**Requested by:** User (conversation 8714a6ae-a188-42a7-aabb-92f4a6912e53)

---

## Background

The application currently works well with fictitious/demo data (seeded users, companies, credentials, hardcoded frontend numbers). When a real Tally company is connected, problems emerge because the fictitious data was acting as a safety net that masked real integration gaps.

The user's position is:
- All fictitious data must be removed from the application and from every source through which it enters the system.
- Anything the application genuinely needs beyond what the Tally connector syncs automatically (e.g. user accounts, connector API keys) must be creatable through the web frontend — not through seed scripts or hardcoded defaults.
- The reasoning: by forcing real data through the UI, every gap in the application becomes immediately visible as a blank page, a missing endpoint, or a broken flow — rather than being hidden behind fake numbers.

---

## What Needs to Be in the Implementation Plan

The plan should cover two things:

### 1. Strip all fictitious data and its entry points

| Source | What it does |
|---|---|
| `cmd/seed/main.go` | Directly inserts a demo user, demo company, `demo_connector_key_123` credential, fake ledgers, and fake vouchers into the DB |
| `cmd/tally_connector/main.go` (line 47) | Falls back to `"demo_connector_key_123"` if the `CONNECTOR_API_KEY` env var is absent — the connector silently authenticates with the demo key |
| `cmd/tally_connector/main.go` (lines 117, 344, 532) | Falls back to `"Demo Company"` as the Tally company name in three separate places when company discovery returns nothing or the name is empty — subsequent sync cycles run against a non-existent company |
| `web/server/src/lib/api.ts` | Falls back to `'demo_token_123'` JWT when `localStorage` has no token |
| `web/connector/src/components/ConfigDrawer.svelte` | Pre-fills connector API key field with `'demo_connector_key_123'` |
| `web/server/src/routes/admin/sync-runs/+page.svelte` | Hardcoded sync run rows (RUN-9812, RUN-9811...) |
| `web/server/src/routes/admin/system-logs/+page.svelte` | Hardcoded server log lines (Acme Enterprise Ltd, `cfo@acme.com`, `demo-company-1`) — no API fetch |
| `web/server/src/routes/audit/statutory/+page.svelte` | Hardcoded GST/TDS figures (₹225,000 CGST etc.) |
| `web/server/src/routes/dashboard/readiness/+page.svelte` | Hardcoded "12 connections", "AlterID: 15,420", "gpt-4o ready" |
| `web/server/src/routes/reports/trial-balance/+page.svelte` | Hardcoded summary row totals (₹8,450,000.00) |
| `web/server/src/routes/dashboard/overview/+page.svelte` | State initialised to zeroes, never fetches from API |
| `web/connector/src/components/LogStreamer.svelte` | 4 hardcoded Acme Enterprise log lines pre-seeded |
| `.env.example` | Ships with `CONNECTOR_API_KEY=demo_connector_key_123` |
| `cmd/server/main.go` | `handlePostCompanies` falls back to `SELECT id FROM tally.users LIMIT 1` when no owner is provided |

### 2. Build what replaces the fictitious data

These are the missing UI flows and backend endpoints that need to exist for the application to work with real data only:

**Missing UI flows (frontend):**
- Login page (`/login`) with JWT acquisition and redirect logic
- Route guard in `+layout.ts` that redirects unauthenticated users to `/login`
- Connector credential creation UI (generate a real API key, display it once for copy)
- `admin/sync-runs` wired to a real backend endpoint
- `dashboard/readiness` wired to a real health/status endpoint
- `dashboard/overview` wired to real aggregated KPI endpoint
- `reports/ledgers` and `reports/vouchers` wired to real list endpoints
- `audit/statutory` — clarify whether this comes from real data or is deferred
- Trial balance summary row computed from actual fetched nodes, not hardcoded
- LogStreamer starts empty, no pre-seeded fake lines
- ConfigDrawer API key field starts empty

**Missing backend endpoints (server):**
- `POST /v1/auth/login` — authenticate user, return JWT (verify if exists or needs to be built)
- `GET /v1/admin/sync-runs` — return real sync run history from `tally.sync_runs`
- `GET /v1/dashboard/overview` — aggregated sales, margin, net profit, anomaly count for a company
- `GET /v1/reports/ledgers` — ledger list for a company
- `GET /v1/reports/vouchers` — voucher register for a company
- `GET /v1/admin/health` (extended) — return real pool status, last sync watermark, connector reachability

**User/admin bootstrap flow:**
- The plan should address how the very first admin user is created without a seed script. Options: a one-time CLI command that creates only the first user (not fake financial data), or a setup page shown when no users exist.

---

## Related Issues to Include in the Plan

These were identified in the frontend review (`web_frontend_review_1.md`) and are closely related:

- **Error handling** — all API calls swallow errors silently (`.catch(() => null)`). When fictitious data is removed, blank pages will be the result of real errors. Error states need to be surfaced before the strip.
- **Double API call on initial load** — `$effect` fires with empty `company_id` before the company list loads. Guard: `if (!companyId) return;`
- **`selectSearchResult` appends empty `?company_id=`** — causes 400 Bad Request when no company is selected yet.
- **Google Fonts not loaded** — `Inter` and `JetBrains Mono` declared in CSS but no `<link>` tag in `app.html`.

---

## Reference Documents

- `docs/reviews/code_review_2.md` — full backend review (22 findings + test suite review)
- `docs/reviews/web_frontend_review_1.md` — full frontend review (19 findings)

---

## Output Expected from the New Session

A single implementation plan document at:  
`docs/reviews/real_data_migration_implementation_plan.md`

The plan should be phased (not all at once), with each phase being independently deployable and testable, starting from the minimum viable real-data path:

> **Login → Connector credential → Real Tally sync → Real data appears in UI**
