<script lang="ts">
    import '../app.css';
    import { page, navigating } from '$app/stores';
    import { goto } from '$app/navigation';
    import { base } from '$app/paths';
    import { appState } from '$lib/stores.svelte';
    import { onMount } from 'svelte';
    import CommandPalette from '$lib/components/CommandPalette.svelte';

    interface NavItem {
        label: string;
        path: string;
        group?: string;
    }

    interface NavSection {
        id: string;
        label: string;
        items: NavItem[];
    }

    const topNav: NavSection[] = [
        {
            id: 'home',
            label: 'Home',
            items: [
                { label: 'Dashboard', path: '/dashboard/overview', group: 'Overview' },
                { label: 'System Readiness', path: '/dashboard/readiness', group: 'Overview' }
            ]
        },
        {
            id: 'reports',
            label: 'Reports',
            items: [
                { label: 'Dashboard', path: '/reports/dashboard', group: 'Overview' },
                { label: 'Trial Balance', path: '/reports/trial_balance', group: 'Financial Statements' },
                { label: 'Profit & Loss', path: '/reports/pnl', group: 'Financial Statements' },
                { label: 'Balance Sheet', path: '/reports/balance_sheet', group: 'Financial Statements' },
                { label: 'Day Book', path: '/reports/day_book', group: 'Registers & Books' },
                { label: 'Cash & Bank Books', path: '/reports/cash_bank_books', group: 'Registers & Books' },
                { label: 'Sales Register', path: '/reports/sales_register', group: 'Registers & Books' },
                { label: 'Purchase Register', path: '/reports/purchase_register', group: 'Registers & Books' },
                { label: 'Ledger Explorer', path: '/reports/ledgers', group: 'Ledgers & Vouchers' },
                { label: 'Ledger Vouchers', path: '/reports/ledger_vouchers', group: 'Ledgers & Vouchers' },
                { label: 'Vouchers List', path: '/reports/vouchers', group: 'Ledgers & Vouchers' }
            ]
        },
        {
            id: 'analytics',
            label: 'Analytics',
            items: [
                { label: 'Dashboard', path: '/analytics/dashboard', group: 'Overview' },
                { label: 'Anomaly Feed', path: '/analytics/anomalies', group: 'Compliance' },
                { label: 'GST & TDS Audit', path: '/analytics/statutory', group: 'Compliance' },
                { label: 'Pattern Audits', path: '/analytics/patterns', group: 'Audits' }
            ]
        },
        {
            id: 'ai_agent',
            label: 'AI Agent',
            items: [
                { label: 'Dashboard', path: '/ai_agent/dashboard', group: 'Overview' },
                { label: 'AI Executive Digest', path: '/ai_agent/digest', group: 'Intelligence' },
                { label: 'AI Risk Insights', path: '/ai_agent/insights', group: 'Intelligence' }
            ]
        },
        {
            id: 'admin',
            label: 'Admin',
            items: [
                { label: 'Dashboard', path: '/admin/dashboard', group: 'Overview' },
                { label: 'Company Access', path: '/admin/companies', group: 'Access Control' },
                { label: 'Sync Runs', path: '/admin/sync_runs', group: 'Monitoring' },
                { label: 'System Logs', path: '/admin/system_logs', group: 'Monitoring' }
            ]
        }
    ];

    let activeSection = $derived.by(() => {
        const path = $page.url.pathname;
        if (path.includes('/reports')) return 'reports';
        if (path.includes('/analytics')) return 'analytics';
        if (path.includes('/ai_agent')) return 'ai_agent';
        if (path.includes('/admin')) return 'admin';
        return 'home';
    });

    let currentSectionItems = $derived(
        topNav.find((s) => s.id === activeSection)?.items || []
    );

    let groupedItems = $derived.by(() => {
        const groups: Record<string, NavItem[]> = {};
        for (const item of currentSectionItems) {
            const grp = item.group || 'General';
            if (!groups[grp]) groups[grp] = [];
            groups[grp].push(item);
        }
        return groups;
    });

    function navigateToSection(section: NavSection) {
        const firstItem = section.items[0];
        if (!firstItem) return;
        const target = `${base}${firstItem.path}${appState.activeCompanyId ? `?company_id=${appState.activeCompanyId}` : ''}`;
        goto(target);
    }

    let { data, children } = $props();

    let isSearchOpen = $state(false);
    let isMobileMenuOpen = $state(false);

    $effect(() => {
        if (data?.companies && data.companies.length > 0) {
            appState.setCompanies(data.companies);
        }
    });

    $effect(() => {
        appState.syncFromURL($page.url);
    });

    onMount(() => {
        const token = localStorage.getItem('jwt_token');
        const path = $page.url.pathname;
        if (!token && !data?.isDemo && !path.includes('/login')) {
            goto(`${base}/login`);
        }

        function handleKeydown(e: KeyboardEvent) {
            if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'k') {
                e.preventDefault();
                isSearchOpen = !isSearchOpen;
            } else if (e.key === 'Escape' && isSearchOpen) {
                isSearchOpen = false;
            }
        }
        window.addEventListener('keydown', handleKeydown);
        return () => window.removeEventListener('keydown', handleKeydown);
    });

    function onCompanyChange(e: Event) {
        const target = e.target as HTMLSelectElement;
        const newId = target.value;
        appState.setActiveCompany(newId);
        const newUrl = new URL($page.url);
        newUrl.searchParams.set('company_id', newId);
        goto(newUrl.pathname + newUrl.search, { replaceState: true });
    }

    function selectSearchResult(path: string) {
        isSearchOpen = false;
        const target = `${base}${path}${appState.activeCompanyId ? `?company_id=${appState.activeCompanyId}` : ''}`;
        goto(target);
    }
</script>

{#if $navigating}
    <div class="nav-progress-bar"></div>
{/if}

{#if $page.url.pathname.endsWith('/login')}
    {#if children}
        {@render children()}
    {/if}
{:else}
    <div class="app-container">
        {#if data?.isDemo}
            <div class="demo-banner">
                <span>🎮 <strong>Live Demo Mode:</strong> You are exploring live accounting data in Read-Only Mode.</span>
                <a href="{base}/login" class="demo-login-btn">Log In</a>
            </div>
        {/if}
        <!-- Top Header -->
        <header class="app-header">
            <div class="brand-section">
                <button
                    type="button"
                    class="mobile-toggle-btn"
                    onclick={() => isMobileMenuOpen = !isMobileMenuOpen}
                    aria-label="Toggle Navigation Drawer"
                >
                    <svg width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
                        <line x1="3" y1="12" x2="21" y2="12"/>
                        <line x1="3" y1="6" x2="21" y2="6"/>
                        <line x1="3" y1="18" x2="21" y2="18"/>
                    </svg>
                </button>
                <span class="status-pulse {appState.isOnline ? '' : 'offline'}"></span>
                <span>Tally View</span>
            </div>

            <nav class="top-nav">
                {#each topNav as section}
                    <button
                        type="button"
                        class="top-nav-item {activeSection === section.id ? 'active' : ''}"
                        onclick={() => navigateToSection(section)}
                    >
                        {section.label}
                    </button>
                {/each}
            </nav>

            <div class="header-controls">
                <select
                    class="company-dropdown"
                    value={appState.activeCompanyId}
                    onchange={onCompanyChange}
                >
                    {#each appState.companies as comp}
                        <option value={comp.company_id || comp.guid}>{comp.company_name}</option>
                    {/each}
                </select>
                <button type="button" class="search-hint-btn" onclick={() => isSearchOpen = true}>
                    <svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" style="margin-right: 4px;">
                        <circle cx="11" cy="11" r="8"/>
                        <line x1="21" y1="21" x2="16.65" y2="16.65"/>
                    </svg>
                    Ctrl + K
                </button>
            </div>
        </header>

        <!-- App Body (Sidebar + Workbench) -->
        <div class="app-body">
            <aside class="sidebar {isMobileMenuOpen ? 'mobile-open' : ''}">
                {#each Object.entries(groupedItems) as [groupName, items]}
                    {#if Object.keys(groupedItems).length > 1 || groupName !== 'General'}
                        <div class="sidebar-group-title">{groupName}</div>
                    {/if}
                    {#each items as item}
                        <a
                            href="{base}{item.path}{appState.activeCompanyId ? `?company_id=${appState.activeCompanyId}` : ''}"
                            class="sidebar-item {$page.url.pathname === base + item.path ? 'active' : ''}"
                            onclick={() => isMobileMenuOpen = false}
                        >
                            {item.label}
                        </a>
                    {/each}
                {/each}
            </aside>

            <main class="content">
                {#if children}
                    {@render children()}
                {/if}
            </main>
        </div>
    </div>
{/if}

<CommandPalette
    isOpen={isSearchOpen}
    onClose={() => isSearchOpen = false}
    onSelect={(item) => selectSearchResult(item.path)}
/>

<style>
    .mobile-toggle-btn {
        display: none;
        background: transparent;
        border: none;
        color: var(--text-main);
        cursor: pointer;
        padding: 0.25rem;
    }

    @media (max-width: 640px) {
        .mobile-toggle-btn {
            display: flex;
            align-items: center;
        }

        .sidebar {
            display: flex !important;
            position: fixed;
            top: var(--header-height);
            bottom: 0;
            left: 0;
            z-index: 100;
            transform: translateX(-100%);
            transition: transform 200ms ease;
            box-shadow: var(--shadow-md);
        }

        .sidebar.mobile-open {
            transform: translateX(0);
        }
    }

    .company-dropdown {
        padding: 0.3125rem 0.625rem;
        background-color: var(--bg-surface-hover);
        border: 1px solid var(--border-color);
        border-radius: var(--radius-md);
        font-size: 0.8125rem;
        font-weight: 500;
        color: var(--text-main);
        outline: none;
    }

    .search-hint-btn {
        display: flex;
        align-items: center;
        font-size: 0.75rem;
        font-family: var(--font-mono);
        color: var(--text-muted);
        background-color: var(--bg-surface-hover);
        border: 1px solid var(--border-color);
        border-radius: var(--radius-md);
        padding: 0.25rem 0.625rem;
        cursor: pointer;
        transition: all 150ms;
    }

    .search-hint-btn:hover {
        background-color: var(--primary-focus);
        color: var(--primary);
        border-color: var(--primary-light);
    }

    .demo-banner {
        background: var(--bg-demo-banner);
        color: #ffffff;
        padding: 0.4rem 1.25rem;
        display: flex;
        align-items: center;
        justify-content: space-between;
        font-size: 0.85rem;
        font-weight: 500;
    }

    .demo-login-btn {
        background: #ffffff;
        color: #1d4ed8;
        padding: 0.2rem 0.65rem;
        border-radius: var(--radius-sm, 4px);
        text-decoration: none;
        font-weight: 600;
        font-size: 0.8rem;
        transition: opacity 150ms;
    }

    .demo-login-btn:hover {
        opacity: 0.9;
    }
</style>
