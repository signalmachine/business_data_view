# Implementation Architecture & Reference: Dual Web Frontends

This document serves as the authoritative post-implementation reference for the dual web frontends architecture built within the `business_data_view` monorepo.

---

## 1. Monorepo Architecture Overview

The `business_data_view` project provides two independent web frontends tailored for distinct user personas:

1. **Server Reporting & Analytics Portal ([`web/server/`](file:///d:/TALLY_PROJECTS/business_data_view/web/server)):**
   - **Target Audience:** Business Owners, CFOs, Financial Analysts, Statutory Auditors.
   - **Key Capabilities:** Multi-tenant company selection, double-entry financial statement tree-tables (Trial Balance, Profit & Loss, Balance Sheet), statutory audit anomaly feeds (GST, TDS, Benford's Law, Cash Limits), and AI-driven conversational digests.
   - **Runtime Listener:** `http://0.0.0.0:8080/app/` embedded into [`server.exe`](file:///d:/TALLY_PROJECTS/business_data_view/server.exe).

2. **Desktop Connector Local Control Panel ([`web/connector/`](file:///d:/TALLY_PROJECTS/business_data_view/web/connector)):**
   - **Target Audience:** Local IT Administrators, Desktop Accountants.
   - **Key Capabilities:** Tally Prime XML HTTP port status monitor (`http://localhost:9000`), AlterID sync watermarks table, manual historical backfill triggers, tombstone GUID sweep triggers, live terminal log streaming, and local configuration editor.
   - **Runtime Listener:** `http://127.0.0.1:9090` embedded into [`tally_connector.exe`](file:///d:/TALLY_PROJECTS/business_data_view/tally_connector.exe).

---

## 2. Shared Design System & Ergonomics

Both applications enforce a uniform enterprise UI design system:

- **2-Tier Dual Navigation Layout:**
  - **Top Category Navigation Bar:** Major high-level sections. Active tabs feature a subtle primary background tint (`rgba(79, 70, 229, 0.08)`), bold accent text, and a crisp bottom accent line (`border-bottom: 2px solid var(--primary)`).
  - **Contextual Left Sidebar (200px):** Active items receive a **left accent indicator bar (`border-left: 3px solid var(--primary)`)**, soft background highlight (`var(--primary-focus)`), and grouped category titles.
- **Typography:** **Inter** (`font-sans`) for general controls/headers and **JetBrains Mono** (`font-mono`) for monetary balances, ledgers, and transaction codes.
- **Color Tokens:**
  - Primary Accent: Deep Indigo (`#4f46e5`, hover `#4338ca`).
  - Surface Hierarchy: Flat App Background (`#f8fafc`), White Cards (`#ffffff`), Subtle Slate Borders (`#e2e8f0`).
  - Status Pills: Soft background badges for Success (`#10b981`), Warning (`#f59e0b`), and Error (`#ef4444`).

---

## 3. Server Reporting Portal Specs ([`web/server`](file:///d:/TALLY_PROJECTS/business_data_view/web/server))

### 3.1 Tech Stack & Configuration
- **Framework:** Svelte 5 with Runes (`$state`, `$derived.by`, `$effect`, snippets) + SvelteKit 2 + Vite 6.
- **Build Adapter:** `@sveltejs/adapter-static` configured with `fallback: 'index.html'` and `paths.base: '/app'`.
- **Client-Side Rendering (CSR):** SSR globally disabled in `src/routes/+layout.ts` (`export const ssr = false;`).

### 3.2 Navigation & Route Structure
- `/dashboard/overview`: Executive overview cards & high-value vouchers.
- `/dashboard/readiness`: System database & connector readiness.
- `/reports/trial-balance`: Double-entry tree-table with equality verification (`✓ Net Balanced: ₹0.00`).
- `/reports/pnl`: Profit & Loss statement breakdown.
- `/reports/balance-sheet`: Assets vs. Liabilities double-entry view.
- `/reports/ledgers`: Searchable ledger register.
- `/reports/vouchers`: Transaction voucher browser.
- `/audit/anomalies`: Severity-coded tax & compliance risk feed.
- `/audit/statutory`: GSTR-1/3B & Form 26Q/27Q TDS audit.
- `/audit/ai-digest`: Interactive Google Go ADK v2 (Vertex AI Gemini) AI audit digest viewer.
- `/admin/companies`: Multi-tenant company access control.
- `/admin/sync-runs`: Historical sync run audit logs.
- `/admin/system-logs`: Backend event viewer.

### 3.3 Enterprise SaaS UI Enhancements (`src/lib/components/`)
- **[Chart.svelte](file:///d:/TALLY_PROJECTS/business_data_view/web/server/src/lib/components/Chart.svelte):** Pure SVG visualizer supporting Area/Line charts (Monthly turnover vs. expenses), Donut charts (Asset/liability composition), and Bar charts (Net cash flow movement).
- **[DataGrid.svelte](file:///d:/TALLY_PROJECTS/business_data_view/web/server/src/lib/components/DataGrid.svelte):** Generic typed Svelte 5 enterprise grid with global searching, multi-column interactive sorting (`▲`/`▼`), pagination (10, 25, 50, 100 rows per page), and multi-format exports (CSV, Excel `.xls`, and Print/PDF).
- **[CommandPalette.svelte](file:///d:/TALLY_PROJECTS/business_data_view/web/server/src/lib/components/CommandPalette.svelte):** Keyboard-navigable dialog (`Ctrl+K` / `Cmd+K`) indexing navigation routes, ledgers, vouchers, anomaly audits, and administrative actions.
- **[EmptyState.svelte](file:///d:/TALLY_PROJECTS/business_data_view/web/server/src/lib/components/EmptyState.svelte):** Guided onboarding component with custom vector graphics and primary call-to-action (CTA) buttons.

---

## 4. Desktop Connector Control Panel Specs ([`web/connector`](file:///d:/TALLY_PROJECTS/business_data_view/web/connector))

### 4.1 Tech Stack & Configuration
- **Framework:** Svelte 5 SPA + Vite 6.
- **Build Output:** Production bundle placed in `web/connector/dist`.

### 4.2 Local REST API Endpoints (`http://127.0.0.1:9090`)
- `GET /api/status`: Health gauges for local Tally Prime XML HTTP endpoint and Cloud API latency.
- `GET /api/cursors`: AlterID watermark table for Vouchers, Ledgers, Stock Items, Groups, and Godowns.
- `POST /api/sync/trigger`: Triggers manual historical backfill.
- `POST /api/tombstones/trigger`: Initiates GUID universe export to reconcile deleted records.
- `POST /api/config`: Updates local Connector API Key and Cloud Server URL.
- `GET /api/logs/stream`: SSE endpoint streaming live daemon logs.

---

## 5. Go Embedding Package Architecture

To ensure strict compliance with Go's `//go:embed` specification (which prohibits relative `..` path specifiers), embedding is handled via subpackages within the respective frontend source directories:

```
web/server/embed.go      -> package serverui (embeds all:dist)
web/connector/embed.go   -> package connectorui (embeds all:dist)
```

- **Server Embedding Wiring ([`cmd/server/ui.go`](file:///d:/TALLY_PROJECTS/business_data_view/cmd/server/ui.go)):**
  ```go
  package main
  import serverui "business_data_view/web/server"
  
  func ServeServerUI() http.Handler {
      return serverui.Handler()
  }
  ```

- **Connector Embedding Wiring ([`cmd/tally_connector/ui.go`](file:///d:/TALLY_PROJECTS/business_data_view/cmd/tally_connector/ui.go)):**
  ```go
  package main
  import connectorui "business_data_view/web/connector"
  
  func StartControlPanelServer(addr string) error {
      mux := http.NewServeMux()
      mux.Handle("/", http.FileServer(connectorui.FS()))
      // ... API endpoints
      return http.ListenAndServe("127.0.0.1:"+addr, mux)
  }
  ```

---

## 6. Build & Operational Commands

### Frontend Build Commands
```bash
# Build Server Reporting Portal static dist
cd web/server
npm install
npm run build

# Build Connector Control Panel static dist
cd web/connector
npm install
npm run build
```

### Go Binary Compilation & Verification
```bash
# Build Go binaries with embedded static assets
go build -o server.exe ./cmd/server
go build -o tally_connector.exe ./cmd/tally_connector

# Run monorepo test suite
go test ./...
```
