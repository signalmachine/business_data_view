# Phase Specification: Server Reporting & Analytics Portal

This document defines the technical specification, UI architecture, navigation layout, design system, and API integration for the **Server Reporting Portal** (`web/server`).

---

## 1. Scope & Objective

The Server Reporting Portal is the multi-tenant web application accessed by business owners, chief financial officers, accountants, and external auditors.

- **Primary Goal:** Provide high-precision, real-time views of double-entry ledger books, statutory statements, tax compliance anomaly alerts, and AI-driven conversational digests.
- **Tech Stack:** Vite + SvelteKit with Svelte 5 Runes (`$state`, `$derived`, `$effect`), Inter + JetBrains Mono typography, custom HSL flat-panel enterprise design system (replacing legacy glassmorphism).
- **Deployment Target:** Embedded directly into the `finance_server` binary via `//go:embed` from `web/server/dist`.

---

## 2. Navigation Architecture (Top Bar + Contextual Left Sidebar)

Modeled after the proven pattern in `tally_mirror_database`, the UI shell uses a 2-tier dual navigation structure:

### 2.1 Navigation Layout Flow & Refined Visual Ergonomics
1. **App Header (`.app-header`):**
   - Far Left: Brand logo & name (`width: var(--sidebar-width)` for crisp vertical alignment). Includes live backend health status pulse dot (`●`).
   - Middle: Top Navigation Category Tabs (`.top-nav` with `.top-nav-item`). Active category tabs feature a **subtle primary background tint (`rgba(79, 70, 229, 0.08)`)**, medium weight text (`font-weight: 500`), and a crisp primary accent underline (`border-bottom: 2px solid var(--primary)`).
   - Far Right: Active Company Selector (`.company-selector` dropdown), search shortcut indicator (`Ctrl + K`), and user profile context.
2. **Contextual Sidebar (`.sidebar`):**
   - Width: `200px` (`var(--sidebar-width)`).
   - Dynamically re-renders sub-navigation links depending on which top category tab is selected.
   - **Active Sub-Item Styling:** Active links display a prominent **left accent indicator bar (`border-left: 3px solid var(--primary)`)**, soft background highlight (`var(--primary-focus)`), and vibrant active icons.
   - Section headers render with subtle uppercase tracking (`letter-spacing: 0.06em`).
3. **Main Content (`.content`):** Scrollable container holding executive reporting dashboards, double-entry statement tree-tables, and compliance audit cards.

### 2.2 Category & Sub-Item Navigation Definition

```ts
type NavItem = {
    label: string;
    path: string;
    icon: string;
    group?: string;
    comingSoon?: boolean;
};

type NavSection = {
    id: string;
    label: string;
    items: NavItem[];
};

const topNav: NavSection[] = [
    {
        id: 'dashboard',
        label: 'Dashboard',
        items: [
            { label: 'Executive Overview', path: '/dashboard/overview', icon: '...' },
            { label: 'System Readiness', path: '/dashboard/readiness', icon: '...' }
        ]
    },
    {
        id: 'reports',
        label: 'Reports',
        items: [
            { label: 'Trial Balance', path: '/reports/trial-balance', group: 'Financial Statements', icon: '...' },
            { label: 'Profit & Loss', path: '/reports/pnl', group: 'Financial Statements', icon: '...' },
            { label: 'Balance Sheet', path: '/reports/balance-sheet', group: 'Financial Statements', icon: '...' },
            { label: 'Ledger Explorer', path: '/reports/ledgers', group: 'Books & Registers', icon: '...' },
            { label: 'Vouchers', path: '/reports/vouchers', group: 'Books & Registers', icon: '...' }
        ]
    },
    {
        id: 'audit',
        label: 'Audit & AI',
        items: [
            { label: 'Anomaly Feed', path: '/audit/anomalies', group: 'Compliance', icon: '...' },
            { label: 'GST / TDS Audit', path: '/audit/statutory', group: 'Compliance', icon: '...' },
            { label: 'AI Executive Digest', path: '/audit/ai-digest', group: 'Intelligence', icon: '...' }
        ]
    },
    {
        id: 'admin',
        label: 'Admin',
        items: [
            { label: 'Company Access', path: '/admin/companies', group: 'Access Control', icon: '...' },
            { label: 'Sync Health', path: '/admin/sync-runs', group: 'Monitoring', icon: '...' },
            { label: 'System Logs', path: '/admin/system-logs', group: 'Monitoring', icon: '...' }
        ]
    }
];
```

### 2.3 Reactive Navigation Logic (`+layout.svelte`)

Using Svelte 5 runes:
```svelte
<script lang="ts">
    import { page, navigating } from '$app/stores';
    import { goto } from '$app/navigation';
    import { appState } from '$lib/stores.svelte';

    // Derive active section reactively from current URL pathname
    let activeSection = $derived.by(() => {
        const path = $page.url.pathname;
        if (path.includes('/reports')) return 'reports';
        if (path.includes('/audit')) return 'audit';
        if (path.includes('/admin')) return 'admin';
        return 'dashboard';
    });

    // Derive contextual sub-items for active section
    let currentSectionItems = $derived(
        topNav.find((s) => s.id === activeSection)?.items || []
    );

    function navigateToSection(section: NavSection) {
        const firstItem = section.items[0];
        if (!firstItem) return;
        const target = `${firstItem.path}${appState.activeCompanyId ? `?company_id=${appState.activeCompanyId}` : ''}`;
        goto(target);
    }
</script>

{#if $navigating}
    <div class="nav-progress-bar"></div>
{/if}
```

---

## 3. Advanced Feature Specifications & Executive Views

Distinct from lower-level database mirror applications, the Server Reporting Portal provides an executive-grade financial and audit intelligence experience:

### 3.1 Double-Entry Financial Statement Tree-Tables
- **Trial Balance (`/reports/trial-balance`):**
  - Multi-level hierarchical tree-table with collapsible Primary Groups, Sub-Groups, and individual Ledgers.
  - Columns: Group/Ledger Name, Opening Balance (Dr/Cr), Total Debit, Total Credit, Closing Balance (Dr/Cr).
  - Net Balance Verification Badge: Real-time calculation verifying that Total Debits equal Total Credits (`Net Balanced: ₹0.00`).
- **Profit & Loss Statement (`/reports/pnl`):**
  - Sectional breakdown of Sales Revenue, Direct Cost of Goods Sold, Gross Profit Margin Gauge, Indirect Operating Expenses, and Net Operating Profit/Loss.
- **Balance Sheet (`/reports/balance-sheet`):**
  - Side-by-side or stacked Assets vs. Liabilities double-entry comparison with working capital metrics.
- **Global Financial Period Selector:**
  - Integrated header control providing Financial Year selection (e.g., FY 2024-25), Quarter shortcuts (Q1-Q4), and custom date range pickers (`from_date`, `to_date`).

### 3.2 Statutory Tax & Audit Compliance Anomaly Feed (`/audit/anomalies`)
- **Severity-Coded Risk Feed:** Categorized alert cards with priority badges (High Risk: Red, Medium Risk: Amber, Low Risk: Slate).
- **Statutory Audit Rules:**
  1. **GST Tax Mismatch:** Cross-references Tax Ledgers against outward/inward voucher tax rates.
  2. **TDS PAN Missing:** Identifies party ledgers with TDS deductions lacking valid PAN numbers.
  3. **Benford's Law Fraud Check:** Analyzes leading digit distributions across high-value payment vouchers to highlight statistical anomalies.
  4. **Cash Payment Statutory Limit Check:** Flags individual cash vouchers exceeding the ₹10,000 threshold (Section 40A(3) of the Income Tax Act).

### 3.3 AI-Powered Executive Audit Digest (`/audit/ai-digest`)
- **Google Go ADK v2 Integration:** Sends structured anomaly and financial ratio payloads to the backend `POST /api/v1/ai/digest` endpoint powered by Vertex AI Gemini.
- **Interactive Markdown Drawer:** Renders natural-language executive summaries, highlighting critical audit risks, liquidity concerns, and actionable remediation steps.

---

## 4. Styling & Web UI Design System

### 4.1 CSS Design Tokens (`app.css`)
```css
:root {
    /* Brand & Accent */
    --primary: #4f46e5;
    --primary-hover: #4338ca;
    --primary-focus: rgba(79, 70, 229, 0.08);

    /* Clean Flat Surfaces */
    --bg-app: #f8fafc;
    --bg-surface: #ffffff;
    --bg-surface-hover: #f1f5f9;
    --border-color: #e2e8f0;

    /* Text Hierarchy */
    --text-main: #0f172a;
    --text-sub: #334155;
    --text-muted: #64748b;
    --text-faint: #94a3b8;

    /* Status Indicators */
    --success: #10b981;
    --success-bg: rgba(16, 185, 129, 0.1);
    --warning: #f59e0b;
    --warning-bg: rgba(245, 158, 11, 0.1);
    --error: #ef4444;
    --error-bg: rgba(239, 68, 68, 0.1);

    /* Typography */
    --font-sans: 'Inter', system-ui, -apple-system, sans-serif;
    --font-mono: 'JetBrains Mono', 'Fira Code', monospace;

    /* Layout Dimensions */
    --header-height: 48px;
    --sidebar-width: 200px;

    /* Transitions */
    --transition-fast: 150ms cubic-bezier(0.4, 0, 0.2, 1);
}
```

### 4.2 Key Visual Components
- **Flat Panels (`.glass-panel`):** Clean white cards with crisp 1px borders (`#e2e8f0`) and subtle shadows.
- **Financial Tables (`.table-container`):** Dense tables using Inter for header descriptions and JetBrains Mono (`.font-mono`) for right-aligned numerical amounts (Debit, Credit, Closing Balance).
- **Status Badges (`Badge.svelte`):** Soft pill-shaped badges (`.badge-success`, `.badge-warning`, `.badge-error`).
- **Loading Indicators:** Fixed top navigation progress bar (`.nav-progress-bar` with animated pulse gradient).

---

## 5. Page & Component Structure

```
web/server/src/
├── app.css                       # Global design system tokens & reset styles
├── app.html                      # HTML shell with Google Fonts (Inter & JetBrains Mono)
├── lib/
│   ├── api.ts                    # REST client with JWT header injection & error handling
│   ├── stores.svelte.ts          # Svelte 5 $state appState (activeCompanyId, activeCompany)
│   ├── types.ts                  # TypeScript interfaces for Ledgers, Vouchers, Companies
│   └── components/
│       ├── Badge.svelte          # Reusable status badge with variant colors
│       ├── Button.svelte         # Primary and outline button components
│       ├── Input.svelte          # Form inputs and custom styled select controls
│       └── Table.svelte          # High-density financial table snippet wrapper
└── routes/
    ├── +layout.svelte            # Top Bar + Contextual Left Sidebar Master Shell
    ├── +layout.ts                # Initial data loader (Companies, Health status)
    ├── dashboard/
    │   ├── overview/
    │   └── readiness/
    ├── reports/
    │   ├── trial-balance/
    │   ├── pnl/
    │   └── balance-sheet/
    ├── audit/
    │   ├── anomalies/
    │   └── ai-digest/
    └── admin/
        ├── companies/
        ├── sync-runs/
        └── system-logs/
```

---

## 6. API Endpoints & RLS Integration

### 6.1 RLS Context Propagation
- Company selector updates `appState.activeCompanyId`.
- Navigation helper maintains `?company_id={id}` query parameter on all sub-route transitions.
- HTTP client attaches `Authorization: Bearer <JWT>` header on all API calls to enforce PostgreSQL RLS policies.

### 6.2 Key API Hooks
- `GET /api/v1/companies`: Retrieves list of accessible companies for dropdown.
- `GET /api/v1/reports/trial-balance?company_id={id}`: Returns ledger tree balances.
- `GET /api/v1/reports/pnl?company_id={id}`: Returns Profit & Loss statement breakdown.
- `GET /api/v1/anomalies?company_id={id}`: Returns audit compliance risk items.
- `POST /api/v1/ai/digest`: Invokes Google Go ADK v2 agent for natural language financial summaries via Vertex AI Gemini.

---

## 7. Build, Deployment & Static Adapter Pipeline

### 7.1 SvelteKit Static SPA Configuration (`svelte.config.js`)
```js
import adapter from '@sveltejs/adapter-static';
import { vitePreprocess } from '@sveltejs/vite-plugin-svelte';

/** @type {import('@sveltejs/kit').Config} */
const config = {
	preprocess: vitePreprocess(),
	kit: {
		adapter: adapter({
			fallback: 'index.html'
		}),
		paths: {
			base: '/app'
		}
	}
};

export default config;
```

### 7.2 Client-Side SPA Mode (`routes/+layout.ts`)
```ts
import { api } from '$lib/api';
import type { LayoutLoad } from './$types';

// Disable SSR globally for client-side Go static binary embedding
export const ssr = false;

export const load: LayoutLoad = async () => {
	try {
		const [compRes, healthRes] = await Promise.all([
			api.companies.list(),
			api.health()
		]);
		return { companies: compRes.data, health: healthRes };
	} catch (e) {
		return { companies: [], health: null };
	}
};
```

### 7.3 Environment Base API Resolver (`lib/api.ts`)
```ts
// Vite dev server proxies /api to backend Go server. In production embedded mode, relative root is used.
const BASE = import.meta.env.DEV ? '/api' : '';

async function get<T>(path: string, params?: Record<string, string>): Promise<T> {
	const url = params ? `${BASE}${path}?${new URLSearchParams(params)}` : `${BASE}${path}`;
	const res = await fetch(url, { headers: { 'Authorization': `Bearer ${getJWTToken()}` } });
	if (!res.ok) throw new Error(`HTTP ${res.status}`);
	return res.json();
}
```

### 7.4 Go Embed Implementation (`cmd/server/ui.go`)
```bash
# Build Svelte 5 static dist output
cd web/server
npm run build
```

Go embedding implementation in `web/server/embed.go`:
```go
package serverui

import (
	"embed"
	"io/fs"
	"net/http"
	"strings"
)

//go:embed all:dist
var dist embed.FS

func Handler() http.Handler {
	sub, err := fs.Sub(dist, "dist")
	if err != nil {
		return http.FileServer(http.Dir("web/server/dist"))
	}
	fileServer := http.FileServer(http.FS(sub))

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := strings.TrimPrefix(r.URL.Path, "/app")
		if path == "" || path == "/" {
			path = "/index.html"
		}

		f, err := sub.Open(strings.TrimPrefix(path, "/"))
		if err != nil {
			r.URL.Path = "/app/index.html"
			http.StripPrefix("/app", fileServer).ServeHTTP(w, r)
			return
		}
		_ = f.Close()

		http.StripPrefix("/app", fileServer).ServeHTTP(w, r)
	})
}
```

Delegation in `cmd/server/ui.go`:
```go
package main

import (
	"net/http"

	serverui "business_data_view/web/server"
)

func ServeServerUI() http.Handler {
	return serverui.Handler()
}
```


