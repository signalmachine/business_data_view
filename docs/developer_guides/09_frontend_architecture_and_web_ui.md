# Developer Guide 09: Frontend Architecture & Web UI

**Target Audience:** Frontend Engineers, Full-Stack Developers, and UI/UX Designers.  
**Scope:** Dual web application architecture, Server Reporting Portal (`web/server`), Connector Control Panel (`web/connector`), Svelte 5 Runes reactivity model (`$state`, `$derived`, `$effect`), SvelteKit static SPA embedding (`//go:embed`), route guards, authentication context separation, and SvelteKit base path handling (`$app/paths`).

---

## 1. Dual Frontend Architecture Overview

The monorepo contains two independent web application frontends built with **Svelte 5 Runes**:

```
┌────────────────────────────────────────────────────────────────────────┐
│                        DUAL FRONTEND ARCHITECTURE                      │
│                                                                        │
│   1. Server Reporting Portal (web/server)                              │
│      - Framework: SvelteKit 2 + Svelte 5 (Static SPA)                  │
│      - Embedding: Embedded directly into server.exe via //go:embed     │
│      - Listener: http://localhost:8080/app/                             │
│      - Auth Mechanism: JWT Bearer Token                                │
│                                                                        │
│   2. Desktop Connector Control Panel (web/connector)                  │
│      - Framework: Vite + Svelte 5 (SPA)                                │
│      - Embedding: Embedded directly into tally_connector.exe          │
│      - Listener: http://localhost:9090                                 │
│      - Auth Mechanism: 64-character Connector API Key                   │
└────────────────────────────────────────────────────────────────────────┘
```

> [!IMPORTANT]
> The auth mechanisms of `web/server` (JWT Bearer tokens) and `web/connector` (Connector API keys) are strictly separate. Sharing authentication logic or API client modules between the two frontends is prohibited.

---

## 2. Server Reporting Portal (`web/server`)

The Server Reporting Portal provides rich financial statement views, trial balance trees, P&L reports, balance sheets, statutory registers, compliance anomaly feeds, pattern audits, and AI executive audit digests.

### 2.0 Navigation Architecture & Snake_Case Routes
The application renders **5 top-bar category tabs** in `+layout.svelte`, with each section featuring a dedicated **Dashboard** page as the first left-bar navigation item:
- **`Home`**: `/dashboard/overview` (*Dashboard*), `/dashboard/readiness` (*System Readiness*)
- **`Reports`**: `/reports/dashboard` (*Dashboard*), `/reports/trial_balance`, `/reports/pnl`, `/reports/balance_sheet`, `/reports/day_book`, `/reports/cash_bank_books`, `/reports/sales_register`, `/reports/purchase_register`, `/reports/ledgers`, `/reports/ledger_vouchers`, `/reports/vouchers`
- **`Analytics`**: `/analytics/dashboard` (*Dashboard*), `/analytics/anomalies`, `/analytics/statutory`, `/analytics/patterns`
- **`AI Agent`**: `/ai_agent/dashboard` (*Dashboard*), `/ai_agent/digest`, `/ai_agent/insights`
- **`Admin`**: `/admin/dashboard` (*Dashboard*), `/admin/companies`, `/admin/sync_runs`, `/admin/system_logs`

All directory names and component file names follow strict **`snake_case`**.

### 2.1 SPA Embedding Mechanism (`//go:embed`)
SvelteKit is configured to build as a single-page application (`@sveltejs/adapter-static` with fallback `index.html`). The build output (`web/server/dist`) is embedded into `web/server/embed.go` (`package serverui`) using standard library `//go:embed`:

```go
package serverui

//go:embed all:dist
var dist embed.FS
```

`cmd/server/ui.go` imports `business_data_view/web/server` and delegates static file serving via `ServeServerUI()`, mounting the embedded SPA under the `/app/` route prefix.

### 2.2 SvelteKit Base Path Discipline (`$app/paths`)
Because the reporting portal is hosted under the `/app` subpath prefix, all navigation links and API redirect targets **must** use the SvelteKit `base` import from `$app/paths`:

```typescript
import { base } from '$app/paths';

// Redirect to login on session expiry
window.location.href = `${base}/login`;
```

Hardcoding literal path strings (e.g. `'/login'`) is strictly prohibited as it causes 404 loops when the deployment base path is non-empty.

---

## 3. Svelte 5 Runes & Reactive State Management

`business_data_view` uses Svelte 5 Runes for fine-grained reactive state control:

### 3.1 State Declaration (`$state`)
Declares reactive state variables in components or state modules:

```svelte
<script lang="ts">
    let loading = $state(true);
    let companyId = $state<string | null>(null);
    let trialBalance = $state<TrialBalanceNode[]>([]);
</script>
```

### 3.2 Derived Totals (`$derived`)
Calculates dynamic financial statement totals reactively from underlying tree nodes without hardcoding static HTML figures:

```svelte
<script lang="ts">
    let totalDebit = $derived(
        nodes.reduce((sum, n) => sum + (n.total_debit || 0), 0)
    );
    let totalCredit = $derived(
        nodes.reduce((sum, n) => sum + (n.total_credit || 0), 0)
    );
</script>
```

### 3.3 Context-Guarded API Effects (`$effect`)
All reactive `$effect` blocks triggering tenant-dependent API fetches **must** explicitly guard execution against empty tenant contexts:

```svelte
<script lang="ts">
    $effect(() => {
        // Guard against execution before tenant context is resolved
        if (!companyId) return;

        loading = true;
        api.reports.trialBalance(companyId)
            .then(res => { trialBalance = res.nodes; })
            .catch(err => { error = err.message; })
            .finally(() => { loading = false; });
    });
</script>
```

---

## 4. Frontend Route Completeness Triad

Every reporting route under `web/server/src/routes/` MUST implement all three states of the completeness triad:

```
                          ┌──────────────────────────┐
                          │   Route Initialization   │
                          └─────────────┬────────────┘
                                        │
                                        ▼
                          ┌──────────────────────────┐
                          │  1. Loading Skeleton UI  │
                          │     (loading = true)     │
                          └─────────────┬────────────┘
                                        │
                         Fetch Context-Guarded API
                                        │
                       ┌────────────────┴────────────────┐
                       ▼                                 ▼
         ┌──────────────────────────┐      ┌──────────────────────────┐
         │    2. Real Data UI       │      │  3. Diagnostic Error Panel│
         │ (Render reactive $state) │      │   (Render error banner)  │
         └──────────────────────────┘      └──────────────────────────┘
```

---

## 5. Global 401 Interceptor & Session Expiry (`web/server/src/lib/api.ts`)

API request wrapper intercepts HTTP `401 Unauthorized` responses globally, purges expired JWT tokens from `localStorage`, and redirects to the login route:

```typescript
async function request<T>(path: string, options: RequestInit = {}): Promise<T> {
    const headers = new Headers(options.headers || {});
    const token = getJWTToken();
    if (token) {
        headers.set('Authorization', `Bearer ${token}`);
    }

    const response = await fetch(`${BASE}${path}`, { ...options, headers });

    if (!response.ok) {
        if (response.status === 401 && typeof window !== 'undefined') {
            localStorage.removeItem('jwt_token');
            if (!window.location.pathname.endsWith('/login')) {
                window.location.href = `${base}/login`;
            }
        }
        let errorMsg = `HTTP ${response.status}: ${response.statusText}`;
        try {
            const errJson = await response.json();
            if (errJson && errJson.error) errorMsg = errJson.error;
        } catch {}
        throw new Error(errorMsg);
    }

    return response.json();
}
```
