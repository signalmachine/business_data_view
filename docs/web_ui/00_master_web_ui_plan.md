# Master Implementation Plan: Dual Web Frontends Architecture

This document defines the master plan, architectural design system standards, and directory specifications for building two independent web frontends within the `business_data_view` monorepo:
1. **Server Reporting & Analytics Portal (`web/server`):** An executive-grade, multi-tenant financial reporting and compliance auditing portal for business owners, CFOs, accountants, and statutory auditors.
2. **Desktop Connector Local Control Panel (`web/connector`):** An industrial desktop dashboard running alongside Tally Prime for local IT operators and accountants.

> [!NOTE]
> **Architectural Philosophy:** While `business_data_view` borrows the proven structural layout ergonomics (Top Category Navigation Bar + Contextual Left Sidebar) from `tally_mirror_database`, the frontends in `business_data_view` serve a fundamentally different and far more advanced domain: double-entry financial statement analysis, statutory tax compliance auditing, anomaly detection, AI-driven conversational digests, and local sync execution monitoring.

---

## 1. Core UI Architecture & Navigation Standard

Both web frontends adopt the **dual navigation pattern** (Top Category Bar + Contextual Left Sidebar) inspired by `tally_mirror_database`, but built with a **significantly enhanced, premium enterprise design system**:

```
+---------------------------------------------------------------------------------------------------+
|  [Logo] Tally View [● Pulse]     |  (Dashboard)   [Reports]   [Audit & AI]   [Admin]  |  Company Dropdown |
+---------------------------------------------------------------------------------------------------+
| CONTEXTUAL SIDEBAR (200px)       | MAIN CONTENT WORKBENCH                                         |
|                                  |                                                                |
| CATEGORY: FINANCIAL REPORTS      | [Executive Metric Cards / Double-Entry Statement Tree-Table]   |
| ▌ 📊 Trial Balance               |                                                                |
|   📈 Profit & Loss               |                                                                |
|   📑 Balance Sheet               |                                                                |
|   🔍 Ledger Explorer             |                                                                |
+---------------------------------------------------------------------------------------------------+
```

### 1.1 Dual Navigation Layout Mechanism & Design Enhancements
- **Top Navigation Bar (`.top-nav` in `.app-header`):**
  - Houses major high-level functional categories.
  - Features **enhanced tab ergonomics**: active tabs receive a subtle primary tint background (`rgba(79, 70, 229, 0.08)`), bold accent text, and a crisp bottom accent line (`border-bottom: 2px solid var(--primary)`).
  - Header right section includes an active company dropdown, live connection status pulse dot (`●`), and quick search key binding hint (`Ctrl + K`).
- **Contextual Left Sidebar (`.sidebar` in `.app-body`):**
  - A narrow (`200px`) panel with elevated item state styling.
  - Active sub-navigation items feature a **left accent indicator bar (`border-left: 3px solid var(--primary)`)**, soft background highlight (`var(--primary-focus)`), and dual-tone active icon colors.
  - Section headers render with subtle uppercase tracking (`letter-spacing: 0.06em`).
- **Reactive Routing (`$derived` in Svelte 5):**
  - `activeSection`: Reactive derivation from `$page.url.pathname`.
  - `currentSectionItems`: Reactive lookup of sub-items belonging to `activeSection`.
  - Category switching automatically defaults to the category's primary route while preserving the active company context (`?company_id=...`).

---

## 2. Elevated Design System & Aesthetic Guidelines

Transitioning to a **state-of-the-art, high-contrast flat panel enterprise design system**:

### 2.1 Refined CSS Custom Properties & Design Tokens
- **Typography:** Modern UI typography using **Inter** (`wght@300..700`) for UI controls/navigation and **JetBrains Mono** (`font-mono`) for monetary figures, ledgers, and transaction codes.
- **Enhanced Color Palette (HSL/Hex):**
  - Primary Brand Accent: Deep Indigo (`#4f46e5`, hover `#4338ca`, focus tint `rgba(79, 70, 229, 0.08)`).
  - Slate Background Hierarchy: Flat App Background (`#f8fafc`), Surface Panels (`#ffffff`), Surface Hover (`#f1f5f9`).
  - Slate Borders: Crisp subtle borders (`#e2e8f0`) creating clear visual separation without clutter.
  - Text Hierarchy: Primary (`#0f172a`), Secondary (`#334155`), Muted (`#64748b`), Faint (`#94a3b8`).
  - Status Indicators: Soft background-tinted badges for Success (`#10b981`), Warning (`#f59e0b`), and Error (`#ef4444`).
- **Elevated Layout Tokens:** `--header-height: 48px`, `--sidebar-width: 200px`, scale-based `--space-*` grid, rounded panel borders (`--radius-lg: 0.5rem`), layered subtle box shadows (`--shadow-sm`, `--shadow-md`).
- **Micro-Animations & Slide Drawers:** Top navigation progress bar (`.nav-progress-bar`), slide-in detail drawers (`@keyframes slideInRight`), and button press dynamics (`transform: translateY(-1px)`).

### 2.2 SPA Build Configuration & SvelteKit Adaptation
Adopted directly from `tally_mirror_database`:
- **Static SPA Adapter:** Configured via `@sveltejs/adapter-static` with `fallback: 'index.html'` and `paths.base: '/app'`.
- **Client-Side Rendering (CSR):** Disabled SSR globally in root `+layout.ts` via `export const ssr = false;` to allow static binary embedding via Go `embed.FS`.
- **Environment API Proxying:**
  - Development (`npm run dev`): `vite.config.ts` proxies `/api` requests to backend Go server.
  - Production (`go:embed` static build): API client uses relative root `/` paths while static assets are served from `/app/`.

### 2.3 URL State Synchronization, Pagination & Data Invalidation
- **Debounced Search Inputs:** Search inputs debounce queries (400ms) before pushing updated `searchParams` (`?q=...&offset=0`) using `goto(..., { replaceState: true })`.
- **Pagination State:** Page offsets (`offset`, `limit`) are synchronized directly with URL search parameters for full bookmarking and deep-linking support.
- **Dynamic Invalidation:** Uses SvelteKit `invalidateAll()` post-mutation to automatically re-fetch active page `load` data without full browser reloads.
- **Component Snippets:** Svelte 5 snippets (`{#snippet head()}`, `{#snippet body()}`) used for declarative rendering in reusable UI components (`Table.svelte`).
- **Test Automation:** Unit testing with Vitest (`jsdom` environment) and E2E browser testing with Playwright.

---

## 3. Monorepo Directory Architecture

```
business_data_view/
├── cmd/
│   ├── tally_connector/          # Desktop Connector Entry Point (tally_connector.exe)
│   │   ├── main.go               # Serves local control panel on http://127.0.0.1:9090
│   │   └── ui.go                 # Delegates to web/connector package for embedded dist
│   └── server/                   # Server Entry Point (server.exe)
│       ├── main.go               # Serves server portal on http://0.0.0.0:8080/app/
│       └── ui.go                 # Delegates to web/server package for embedded dist
├── docs/
│   └── web_ui/                   # Documentation & Specs for Dual Frontends
│       ├── 00_master_web_ui_plan.md
│       ├── 01_server_reporting_portal_spec.md
│       ├── 02_connector_control_panel_spec.md
│       └── 03_web_ui_implementation_summary.md
└── web/                          # Source Code Root for Both Web Frontends
    ├── server/                   # Server Reporting Portal Frontend (SvelteKit + Svelte 5)
    │   ├── embed.go              # //go:embed all:dist (package serverui)
    │   ├── package.json
    │   ├── svelte.config.js
    │   ├── vite.config.ts
    │   ├── src/
    │   └── dist/                 # Static assets embedded into server.exe
    └── connector/                # Connector Control Panel Frontend (Svelte 5 SPA)
        ├── embed.go              # //go:embed all:dist (package connectorui)
        ├── package.json
        ├── vite.config.ts
        ├── src/
        └── dist/                 # Static assets embedded into tally_connector.exe
```

---

## 4. Summary of Frontend Targets

| Component | Target Binary | Runtime Listener | Primary Focus | Embedded FS Path | Implementation Status |
| :--- | :--- | :--- | :--- | :--- | :--- |
| **Server Portal** | `server.exe` | `0.0.0.0:8080/app/` | Multi-tenant financial statements, compliance audits, AI digests | `web/server/dist` | **Completed & Verified** |
| **Connector UI** | `tally_connector.exe` | `127.0.0.1:9090` | Tally XML port monitor, AlterID cursor gauges, manual backfill triggers, live log stream | `web/connector/dist` | **Completed & Verified** |

---

## 5. Implementation Specifications & Documentation

- **[01_server_reporting_portal_spec.md](file:///d:/TALLY_PROJECTS/business_data_view/docs/web_ui/01_server_reporting_portal_spec.md):** Detailed UI component hierarchy, top navigation categories, contextual left sidebar mappings, Svelte 5 state stores, high-density financial tables, and OpenAI Responses API digest interface.
- **[02_connector_control_panel_spec.md](file:///d:/TALLY_PROJECTS/business_data_view/docs/web_ui/02_connector_control_panel_spec.md):** Specification for local Tally connection health checks (`localhost:9000`), local credentials editor, live SSE sync log streamer, and manual execution triggers using the master design system.
- **[03_web_ui_implementation_summary.md](file:///d:/TALLY_PROJECTS/business_data_view/docs/web_ui/03_web_ui_implementation_summary.md):** Finalized technical implementation document detailing Svelte 5 rune state management, static SPA adapter build pipeline, Go embed subpackage architecture, API contracts, and operational verification commands.

