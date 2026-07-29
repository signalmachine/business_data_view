# Web Frontend Testing Enhancements Roadmap

This document outlines the testing architecture and future testing enhancements for the `web/server/` (SvelteKit Reporting Portal) and `web/connector/` (Svelte Desktop Connector Panel) frontend applications.

---

## 1. Current Testing Architecture

| Layer | Tooling / Command | Scope | Status |
|---|---|---|---|
| **Diagnostic Type Checking** | `svelte-check` (`npm run check`) | Svelte 5 runes, TypeScript types, prop contracts | ✅ Configured in both apps |
| **Production Build Validation** | Vite / `adapter-static` (`npm run build`) | Bundle generation, SSR/SPA dist compilation | ✅ Configured in both apps |
| **Embedded SPA Route Unit Tests** | `go test ./...` (`web/server/embed_test.go`) | Embedded `/app/*` SPA routes, fallback headers | ✅ Implemented in Go test suite |

---

## 2. Short-Term Enhancements (Unit & Store Testing)

### 2.1 Vitest Setup for `web/server/` & `web/connector/`

Add `vitest` and `@testing-library/svelte` dependencies to package configurations:

```json
"devDependencies": {
  "vitest": "^2.1.8",
  "@testing-library/svelte": "^5.2.4",
  "jsdom": "^25.0.1"
}
```

Add test scripts to `package.json`:
```json
"scripts": {
  "test": "vitest run",
  "test:watch": "vitest"
}
```

### 2.2 Client API Unit Tests (`api.test.ts`)

Create `web/server/src/lib/api.test.ts`:
- **JWT Token Retrieval:** Test `getJWTToken()` behavior when `localStorage` is unpopulated vs when `jwt_token` exists. Verify fallback returns empty string (no hardcoded demo fallback).
- **Request Headers:** Verify `Authorization: Bearer <token>` header is conditionally set only when token is present.
- **Error Propagation:** Mock HTTP 401 and 500 server responses and verify explicit errors are thrown without being swallowed into `null` or `{ data: [] }`.

### 2.3 Store Mechanics Tests (`stores.svelte.test.ts`)

Create `web/server/src/lib/stores.svelte.test.ts`:
- **Company List Equality:** Verify `AppState.setCompanies()` detects company reordering or name mutations using deep comparison.
- **URL Parameter Sync:** Verify `syncFromURL()` correctly sets `activeCompanyId` when valid `?company_id=` search parameters are present in URL.

---

## 3. Medium-Term Enhancements (Component Integration Tests)

### 3.1 Statement Summary Calculations (`trial-balance.test.ts`)

Create `web/server/src/routes/reports/trial-balance/trial-balance.test.ts`:
- **Dynamic Footer Totals:** Render `trial-balance/+page.svelte` with mock `TrialBalanceNode[]` data. Verify summary row debit (`totalDebit`) and credit (`totalCredit`) table footers match exact sums of ledger nodes dynamically.
- **Imbalance Warning Badge:** Verify error badge `⚠ Imbalance: ₹...` renders when total debit does not equal total credit, and success badge `✓ Net Balanced: ₹0.00` renders when balanced.

### 3.2 Form Validation & Status Banner Tests (`ConfigDrawer.test.ts` & `SyncControl.test.ts`)

- **Port Range Validation:** Render `ConfigDrawer.svelte`. Test that Tally Port input restricts values to `1..65535` and rejects non-numeric input.
- **Action Feedback Banners:** Render `SyncControl.svelte`. Mock API return values for `triggerManualBackfill` (`ok: true` vs `ok: false`) and verify success/error status banners display accurately.

### 3.3 Auth Route Guard Tests (`layout.test.ts`)

Create `web/server/src/routes/layout.test.ts`:
- **Unauthenticated Redirect:** Test `LayoutLoad` in `+layout.ts` when `jwt_token` is missing. Verify it throws HTTP 307 redirect to `/login`.
- **Search Navigation Query Guard:** Test `selectSearchResult()` when `activeCompanyId` is empty. Verify target URL omits trailing `?company_id=`.

---

## 4. Long-Term Enhancements (End-to-End E2E Testing with Playwright)

### 4.1 Playwright Test Suite (`tests/e2e/`)

Add Playwright to the workspace root for browser automation across embedded Go binaries:

```powershell
npm install -D @playwright/test
npx playwright install chromium
```

### 4.2 Critical E2E User Journeys

1. **Authentication Flow:**
   - Unauthenticated browser visits `http://localhost:8080/app/dashboard/overview`.
   - Expect automatic redirect to `http://localhost:8080/app/login`.
   - User inputs credentials and submits form.
   - Expect token stored in `localStorage` and redirect to `/app/dashboard/overview`.

2. **Report Navigation & Company Context:**
   - Switch active company in header dropdown.
   - Navigate via Ctrl+K search modal to Trial Balance.
   - Verify active company parameter `?company_id=...` is preserved in URL and table header.

3. **Connector Operations Control:**
   - Open Connector Control Panel (`http://localhost:9000`).
   - Trigger Manual Backfill and verify log stream terminal appends heartbeat/sync entries.

---

## 5. Continuous Integration (CI) Pipeline Integration

Incorporate web frontend checks into `.github/workflows/ci.yml`:

```yaml
name: Continuous Integration

on: [push, pull_request]

jobs:
  frontend-check:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v4
      - uses: actions/setup-node@v4
        with:
          node-version: 20
      - name: Svelte Type Check (Server)
        run: |
          cd web/server
          npm ci
          npm run check
          npm run build
      - name: Svelte Type Check (Connector)
        run: |
          cd web/connector
          npm ci
          npm run check
          npm run build
```
