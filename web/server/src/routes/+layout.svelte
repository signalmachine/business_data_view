<script lang="ts">
    import '../app.css';
    import { page, navigating } from '$app/stores';
    import { goto } from '$app/navigation';
    import { base } from '$app/paths';
    import { appState } from '$lib/stores.svelte';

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
            id: 'dashboard',
            label: 'Dashboard',
            items: [
                { label: 'Executive Overview', path: '/dashboard/overview' },
                { label: 'System Readiness', path: '/dashboard/readiness' }
            ]
        },
        {
            id: 'reports',
            label: 'Reports',
            items: [
                { label: 'Trial Balance', path: '/reports/trial-balance', group: 'Financial Statements' },
                { label: 'Profit & Loss', path: '/reports/pnl', group: 'Financial Statements' },
                { label: 'Balance Sheet', path: '/reports/balance-sheet', group: 'Financial Statements' },
                { label: 'Ledger Explorer', path: '/reports/ledgers', group: 'Books & Registers' },
                { label: 'Vouchers', path: '/reports/vouchers', group: 'Books & Registers' }
            ]
        },
        {
            id: 'audit',
            label: 'Audit & AI',
            items: [
                { label: 'Anomaly Feed', path: '/audit/anomalies', group: 'Compliance' },
                { label: 'GST / TDS Audit', path: '/audit/statutory', group: 'Compliance' },
                { label: 'AI Executive Digest', path: '/audit/ai-digest', group: 'Intelligence' }
            ]
        },
        {
            id: 'admin',
            label: 'Admin',
            items: [
                { label: 'Company Access', path: '/admin/companies', group: 'Access Control' },
                { label: 'Sync Health', path: '/admin/sync-runs', group: 'Monitoring' },
                { label: 'System Logs', path: '/admin/system-logs', group: 'Monitoring' }
            ]
        }
    ];

    let activeSection = $derived.by(() => {
        const path = $page.url.pathname;
        if (path.includes('/reports')) return 'reports';
        if (path.includes('/audit')) return 'audit';
        if (path.includes('/admin')) return 'admin';
        return 'dashboard';
    });

    let currentSectionItems = $derived(
        topNav.find((s) => s.id === activeSection)?.items || []
    );

    // Group items by sub-group if present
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

    import { onMount } from 'svelte';

    let { data, children } = $props();

    let isSearchOpen = $state(false);
    let searchInputText = $state('');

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
        if (!token && !path.includes('/login')) {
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

    const allSearchableLinks = [
        { title: 'Trial Balance Statement', path: '/reports/trial-balance', category: 'Reports' },
        { title: 'Profit & Loss Statement', path: '/reports/pnl', category: 'Reports' },
        { title: 'Balance Sheet Statement', path: '/reports/balance-sheet', category: 'Reports' },
        { title: 'Ledger Explorer', path: '/reports/ledgers', category: 'Reports' },
        { title: 'Voucher Register', path: '/reports/vouchers', category: 'Reports' },
        { title: 'Anomaly Risk Feed', path: '/audit/anomalies', category: 'Audit' },
        { title: 'GST / TDS Compliance Audit', path: '/audit/statutory', category: 'Audit' },
        { title: 'AI Executive Audit Digest', path: '/audit/ai-digest', category: 'Audit' },
        { title: 'System Readiness Dashboard', path: '/dashboard/readiness', category: 'Dashboard' }
    ];

    let searchResults = $derived(
        searchInputText.trim() === ''
            ? allSearchableLinks
            : allSearchableLinks.filter(l => l.title.toLowerCase().includes(searchInputText.toLowerCase()))
    );

    function selectSearchResult(path: string) {
        isSearchOpen = false;
        searchInputText = '';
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
        <!-- Top Header -->
        <header class="app-header">
            <div class="brand-section">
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
                    Ctrl + K
                </button>
            </div>
        </header>

        <!-- App Body (Sidebar + Workbench) -->
        <div class="app-body">
            <aside class="sidebar">
                {#each Object.entries(groupedItems) as [groupName, items]}
                    {#if Object.keys(groupedItems).length > 1 || groupName !== 'General'}
                        <div class="sidebar-group-title">{groupName}</div>
                    {/if}
                    {#each items as item}
                        <a
                            href="{base}{item.path}{appState.activeCompanyId ? `?company_id=${appState.activeCompanyId}` : ''}"
                            class="sidebar-item {$page.url.pathname === base + item.path ? 'active' : ''}"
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

{#if isSearchOpen}
    <div class="search-modal-backdrop" onclick={() => isSearchOpen = false} role="presentation">
        <div class="search-modal-dialog" onclick={(e) => e.stopPropagation()} role="presentation">
            <div class="search-modal-header">
                <input
                    type="text"
                    class="search-modal-input"
                    placeholder="Search reports, statements, ledgers... (Esc to close)"
                    bind:value={searchInputText}
                    autofocus
                />
            </div>
            <div class="search-modal-body">
                {#each searchResults as item}
                    <button
                        type="button"
                        class="search-result-item"
                        onclick={() => selectSearchResult(item.path)}
                    >
                        <span class="result-title">{item.title}</span>
                        <span class="result-category">{item.category}</span>
                    </button>
                {/each}
            </div>
        </div>
    </div>
{/if}

<style>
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
        font-size: 0.6875rem;
        font-family: var(--font-mono);
        color: var(--text-muted);
        background-color: var(--bg-surface-hover);
        border: 1px solid var(--border-color);
        border-radius: var(--radius-sm);
        padding: 0.125rem 0.375rem;
        cursor: pointer;
        transition: background-color 150ms;
    }

    .search-hint-btn:hover {
        background-color: var(--primary-focus);
        color: var(--primary);
    }

    .search-modal-backdrop {
        position: fixed;
        inset: 0;
        background: rgba(15, 23, 42, 0.4);
        backdrop-filter: blur(2px);
        display: flex;
        align-items: flex-start;
        justify-content: center;
        padding-top: 5rem;
        z-index: 200;
    }

    .search-modal-dialog {
        width: 100%;
        max-width: 560px;
        background: var(--bg-surface);
        border: 1px solid var(--border-color);
        border-radius: var(--radius-lg);
        box-shadow: var(--shadow-md);
        overflow: hidden;
    }

    .search-modal-header {
        border-bottom: 1px solid var(--border-color);
        padding: 0.75rem 1rem;
    }

    .search-modal-input {
        width: 100%;
        border: none;
        outline: none;
        font-size: 0.9375rem;
        color: var(--text-main);
        background: transparent;
    }

    .search-modal-body {
        max-height: 320px;
        overflow-y: auto;
        padding: 0.5rem;
        display: flex;
        flex-direction: column;
        gap: 0.25rem;
    }

    .search-result-item {
        display: flex;
        align-items: center;
        justify-content: space-between;
        padding: 0.625rem 0.75rem;
        border: none;
        background: transparent;
        border-radius: var(--radius-md);
        cursor: pointer;
        text-align: left;
        width: 100%;
        transition: background-color 150ms;
    }

    .search-result-item:hover {
        background-color: var(--bg-surface-hover);
    }

    .result-title {
        font-weight: 500;
        color: var(--text-main);
        font-size: 0.875rem;
    }

    .result-category {
        font-size: 0.75rem;
        color: var(--text-muted);
        background: var(--bg-surface-subtle);
        padding: 0.125rem 0.375rem;
        border-radius: var(--radius-sm);
        border: 1px solid var(--border-color);
    }
</style>
