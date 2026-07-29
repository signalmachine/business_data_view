# Technical Implementation Plan: Minimal Anonymous Read-Only Demo Mode (v2)

This document outlines the revised, non-intrusive technical design to support an **Anonymous Read-Only Demo Mode** for the **Business Data View** Cloud Core application.

---

## 1. Executive Summary & Core Philosophy

### Philosophy
- **Zero Schema & Zero Seed Changes:** Avoid creating synthetic companies (`DEMO_COMPANY_ID`) or artificial seed data scripts. Demo mode operates directly on live, real ingested Tally Prime data.
- **Minimal Architectural Delta:** Leverage the application's existing authentication and tenant access infrastructure (`ALLOW_DEV_ANONYMOUS` / `uuid.Nil` patterns) with surgical, minimal touch points.
- **Strict Read-Only Enforcement:** Public visitors accessing the URL without logging in can inspect interactive financial reports (`GET /api/v1/reports/*`, Dashboard, Companies), but all write/mutation requests (`POST`, `PUT`, `DELETE`) are strictly blocked with `HTTP 403 Forbidden`.

---

## 2. Configuration Settings

| Variable | Type | Default | Description |
| :--- | :--- | :--- | :--- |
| `ALLOW_DEMO_MODE` | `bool` | `false` | Enables unauthenticated read-only access for visitors to view real synced Tally data. |

---

## 3. Surgical Touch Points

### Touch Point 1: Backend Middleware (`internal/auth/jwt_auth.go`)
1. Extend `JWTAuthMiddleware`:
   - If `Authorization: Bearer <token>` is missing and `ALLOW_DEMO_MODE=true`:
     - **For `GET` requests:** Set `UserIDKey = uuid.Nil` in `r.Context()` and set `IsDemoReadOnly = true`. Pass control to the handler.
     - **For non-`GET` requests (`POST`, `PUT`, `DELETE`):** Immediately reject with `HTTP 403 Forbidden`:
       ```json
       {
         "error": "demo_read_only",
         "message": "Demo mode is read-only. Please log in to perform write operations."
       }
       ```
   - If `ALLOW_DEMO_MODE=false` and no token is present: Return `HTTP 401 Unauthorized`.

2. **Startup Security Warning (`cmd/server/main.go`):**
   - When `ALLOW_DEMO_MODE=true` is set on server launch, print a clear log:
     ```text
     [SECURITY WARNING]: Server starting in DEMO MODE (ALLOW_DEMO_MODE=true). Unauthenticated visitors can view real active company reports in READ-ONLY mode.
     ```

---

### Touch Point 2: Active Company Resolution (`cmd/server/main.go`)
1. Update `handleGetCompanies`:
   - When `userID == uuid.Nil` in demo mode: query and return all active companies (`SELECT company_id, display_name, tally_guid, books_begin_from, currently_open FROM tally.companies WHERE is_active = TRUE ORDER BY display_name`).
   - This allows unauthenticated visitors to select and view real active Tally companies immediately upon visiting the application URL.
2. Financial Reporting Handlers (`handleTrialBalance`, `handlePnL`, `handleBalanceSheet`, `handleGetVouchers`, `handleGetLedgers`):
   - Continue using `store.ValidateUserCompanyAccess(ctx, pool, userID, companyID)`.
   - `ValidateUserCompanyAccess` in `internal/store/tenant.go` already allows `uuid.Nil` access when demo mode is active.

---

### Touch Point 3: Frontend SPA (`web/server/`)
1. **Session & Route Guard Adjustments (`src/routes/+layout.ts`):**
   - If `localStorage` has no valid JWT token:
     - Check system status (`GET /api/v1/health` or `/api/v1/auth/status`).
     - If `ALLOW_DEMO_MODE=true`, proceed without forcing immediate redirect to `/login`.
2. **Global Demo Banner & UI Affordances (`src/routes/+layout.svelte`):**
   - Render a top notification bar when viewing in demo mode:
     > 🎮 **Live Demo Mode** — You are exploring real accounting data in Read-Only Mode. `[ Log In ]` to manage your account.
3. **Action Gate Interceptor (`src/lib/api.ts`):**
   - Intercept `{ "error": "demo_read_only" }` 403 API responses and trigger an action gate modal dialog prompting the user to sign in.

---

## 4. Architectural Non-Goals & Invariants

- **No Database Migrations:** No schema modifications or table DDL changes.
- **No Fictitious Seeding:** No demo seed CLI or dummy voucher generators.
- **No Modification to SQL Reporting Logic:** All double-entry reporting views and functions remain untouched.

---

## 5. Verification Plan

- [ ] **Read Access Verification:** Unauthenticated `GET /api/v1/companies` and `GET /api/v1/reports/trial-balance` return HTTP 200 with real data when `ALLOW_DEMO_MODE=true`.
- [ ] **Write Access Restriction:** Unauthenticated `POST /api/v1/vouchers` or admin mutations return HTTP 403 (`demo_read_only`).
- [ ] **Disabled Mode Security:** With `ALLOW_DEMO_MODE=false`, all unauthenticated requests return HTTP 401.
- [ ] **Automated Tests:**
  - `TestDemoMode_GET_Success`
  - `TestDemoMode_POST_Forbidden`
  - `TestDemoMode_DisabledByDefault`
- [ ] **Race Detector:** `go test -race ./...` passes cleanly.
