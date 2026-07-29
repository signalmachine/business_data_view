# Technical Implementation Plan: Anonymous Read-Only Demo Mode

This document outlines the detailed technical design and implementation plan to support an **Anonymous Read-Only Demo Mode** for the **Business Data View** Cloud Core application when deployed to platforms like Google Cloud Run.

---

## 1. Executive Summary & Goals

### Objectives
- **Zero-Friction Public Demo:** Allow unauthenticated visitors accessing the application URL to immediately view live, interactive financial reports (Dashboard, Trial Balance, P&L, Balance Sheet, Ledger Summaries, Vouchers) in read-only mode without logging in.
- **Strict Read-Only Enforcement:** Restrict all write, mutation, configuration, and data ingestion operations (`POST`, `PUT`, `DELETE`) for anonymous sessions, returning `401 Unauthorized` or `403 Forbidden` with a structured `demo_read_only` error response.
- **Seamless Upgrade Path:** Provide a global demo banner and contextual login prompts so visitors can seamlessly click "Log In" to access their own private tenant data.
- **Tenant Isolation Safety:** Ensure demo sessions execute against a dedicated, isolated `DEMO_COMPANY_ID` using PostgreSQL Row-Level Security (RLS) and `READ ONLY` database transaction boundaries.

---

## 2. Environment & System Architecture

### Environment Variables
The application will accept two new configuration settings:

| Variable | Type | Default | Description |
| :--- | :--- | :--- | :--- |
| `ALLOW_DEMO_MODE` | `bool` | `false` | Enables unauthenticated read-only access for visitors. |
| `DEMO_COMPANY_ID` | `uuid` | `00000000-0000-0000-0000-000000000001` | The dedicated tenant company ID containing sample demo accounting data. |

---

## 3. Backend Changes (`cmd/server/` & `internal/auth/`)

### A. Context & Middleware (`internal/auth/auth.go`)
1. Extend `r.Context()` keys to track demo session state:
   - `auth.IsDemoKey` (`bool`)
2. Update `JWTAuthMiddleware`:
   - If `Authorization: Bearer <token>` is present and valid: set `UserIDKey` and standard auth flags (`IsDemo = false`).
   - If no token is present AND `ALLOW_DEMO_MODE=true`:
     - Set `UserIDKey` to a synthetic `DemoUserID` (`00000000-0000-0000-0000-000000000000`).
     - Set `CompanyIDKey` to `DEMO_COMPANY_ID`.
     - Set `IsDemoKey = true`.
   - If no token is present AND `ALLOW_DEMO_MODE=false`: return `HTTP 401 Unauthorized`.

### B. HTTP Handler Read-Only Enforcement (`cmd/server/main.go`)
1. **Startup Security Warning (Rule #20):**
   - When `ALLOW_DEMO_MODE=true` is detected on startup, `cmd/server/main.go` MUST print a loud security warning log:
     ```text
     [SECURITY WARNING]: Server starting in DEMO MODE (ALLOW_DEMO_MODE=true).
     Unauthenticated visitors can read sample data for company ID 00000000-0000-0000-0000-000000000001.
     ```
2. **Reporting & Read Endpoints (`GET`):**
   - Endpoints like `GET /api/v1/dashboard/overview`, `GET /api/v1/reports/*`, `GET /api/v1/vouchers`, `GET /api/v1/companies`, `GET /api/v1/masters/*` allow demo context (`IsDemo = true`).
   - Query execution uses `DEMO_COMPANY_ID` and sets RLS tenant context (`SELECT set_config('app.company_id', $1, true)`) inside `READ ONLY` database transactions per **Rule #32**.
2. **Mutation Endpoints (`POST`, `PUT`, `DELETE`):**
   - Endpoints performing data modification (e.g. `POST /api/v1/vouchers`, `POST /api/v1/masters/*`, `POST /api/v1/admin/*`, `POST /api/v1/sync/*`) check for `IsDemo == true`.
   - If `IsDemo == true`, return `HTTP 403 Forbidden`:
     ```json
     {
       "error": "demo_read_only",
       "message": "Demo mode is read-only. Please log in to perform write operations."
     }
     ```

---

## 4. Frontend SPA Changes (`web/server/`)

### A. Session & Route Guard Adjustments (`src/routes/+layout.ts`)
- Update initial auth probe logic:
  - If `localStorage` has no valid JWT token, issue `GET /api/v1/auth/status` or `GET /api/v1/health`.
  - If server reports `ALLOW_DEMO_MODE=true`, set active frontend company context to `DEMO_COMPANY_ID` instead of immediately redirecting to `/login`.

### B. Global Demo Banner & UI Affordances (`src/routes/+layout.svelte`)
- Render a top banner when in demo mode:
  > 🎮 **Live Demo Mode** — You are exploring sample accounting data in Read-Only Mode. `[ Log In ]` to manage your own Tally Prime data.
- Hide or disable administrative controls (e.g. "Delete Company", "Generate Connector Key").

### C. Action Gate Modals (`src/lib/api.ts`)
- Intercept API responses returning `{ error: "demo_read_only" }`.
- Automatically trigger a user-friendly modal dialog: *"Log In Required — To add or edit transactions, please log into your account."* with a direct link to `/login`.

---

## 5. Seed Data & Bootstrapping

### Demo Tenant Seed CLI (`cmd/admin`)
Add a seed command to populate realistic demo data under `DEMO_COMPANY_ID`:
```powershell
go run ./cmd/admin seed-demo-company --company-id=00000000-0000-0000-0000-000000000001
```
The seeder creates:
- **Company:** "Acme Enterprise Ltd (Demo)"
- **Master Ledgers:** Bank Accounts, Sales Revenue, GST Output/Input, Sundry Debtors/Creditors.
- **Vouchers:** 100+ balanced vouchers across sales, purchase, receipt, payment, and journal types across FY2026-FY2027.

---

## 6. Verification & Safety Checklist

- [ ] **No Leakage of Private Tenants:** Assert that demo sessions can only access `DEMO_COMPANY_ID` via RLS constraints.
- [ ] **Zero Database Mutations:** Assert that `POST /api/v1/vouchers` returns HTTP 403 when called without a valid JWT token in Demo Mode.
- [ ] **Automated Integration Tests:**
  - `TestDemoMode_ReadAccess_Success`
  - `TestDemoMode_WriteAccess_Forbidden`
  - `TestDemoMode_DisabledByEnvironment`
- [ ] **Race Detector:** `go test -race ./...` passes cleanly with demo middleware enabled.
