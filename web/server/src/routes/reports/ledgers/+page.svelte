<script lang="ts">
    import { appState } from '$lib/stores.svelte';
    import { api } from '$lib/api';
    import type { LedgerItem } from '$lib/types';
    import DataGrid, { type Column } from '$lib/components/DataGrid.svelte';
    import EmptyState from '$lib/components/EmptyState.svelte';

    let ledgers = $state<LedgerItem[]>([]);
    let loading = $state(false);
    let error = $state<string | null>(null);

    $effect(() => {
        const companyId = appState.activeCompanyId;
        if (!companyId) return;

        loading = true;
        error = null;
        api.reports.ledgers(companyId)
            .then(res => {
                if (res && Array.isArray(res.data)) {
                    ledgers = res.data;
                }
            })
            .catch(err => {
                error = err instanceof Error ? err.message : 'Failed to load ledgers register';
            })
            .finally(() => {
                loading = false;
            });
    });

    const columns: Column<LedgerItem>[] = [
        { key: 'name', label: 'Ledger Name', sortable: true },
        { key: 'parent', label: 'Parent Group', sortable: true },
        {
            key: 'pan',
            label: 'PAN Number',
            sortable: true,
            format: (val) => (val ? String(val) : 'MISSING')
        },
        {
            key: 'opening_balance',
            label: 'Opening Balance (₹)',
            sortable: true,
            align: 'right',
            format: (val) => Number(val || 0).toLocaleString('en-IN', { minimumFractionDigits: 2, maximumFractionDigits: 2 })
        },
        {
            key: 'closing_balance',
            label: 'Closing Balance (₹)',
            sortable: true,
            align: 'right',
            format: (val) => Number(val || 0).toLocaleString('en-IN', { minimumFractionDigits: 2, maximumFractionDigits: 2 })
        }
    ];
</script>

<div class="page-container">
    <div class="page-header">
        <h1 class="page-title">Ledger Register Explorer</h1>
        <p class="page-subtitle">Master account books and balances for {appState.activeCompany?.company_name || 'Active Company'}</p>
    </div>

    {#if !appState.activeCompany}
        <EmptyState
            variant="company"
            title="No Active Company Selected"
            subtitle="Select a company from the top header to explore party ledgers and account master registers."
        />
    {:else}
        {#if error}
            <div class="panel error-panel">
                <strong>Error Loading Ledgers:</strong> {error}
            </div>
        {/if}

        <DataGrid
            columns={columns}
            items={ledgers}
            loading={loading}
            searchPlaceholder="Search ledgers by name, parent group, or PAN..."
            exportFilename={`ledgers_${appState.activeCompany?.company_name || 'export'}`}
            emptyTitle="No Master Ledgers Found"
            emptySubtitle="No master ledger accounts found for active company."
        />
    {/if}
</div>

<style>
    .page-header { margin-bottom: 1.5rem; }
    .page-title { font-size: 1.5rem; font-weight: 700; color: var(--text-main); }
    .page-subtitle { color: var(--text-muted); font-size: 0.875rem; }
    .error-panel {
        background-color: var(--error-bg);
        border: 1px solid var(--error);
        color: var(--error);
        padding: 1rem;
        border-radius: var(--radius-md);
        margin-bottom: 1.5rem;
    }
</style>
