<script lang="ts">
    import { appState } from '$lib/stores.svelte';
    import { api } from '$lib/api';
    import type { VoucherItem } from '$lib/types';
    import DataGrid, { type Column } from '$lib/components/DataGrid.svelte';
    import EmptyState from '$lib/components/EmptyState.svelte';

    let vouchers = $state<VoucherItem[]>([]);
    let loading = $state(false);
    let error = $state<string | null>(null);
    let selectedVoucherType = $state<string>('ALL');

    $effect(() => {
        const companyId = appState.activeCompanyId;
        if (!companyId) return;

        loading = true;
        error = null;
        api.reports.vouchers(companyId)
            .then(res => {
                if (res && Array.isArray(res.data)) {
                    vouchers = res.data;
                }
            })
            .catch(err => {
                error = err instanceof Error ? err.message : 'Failed to load vouchers register';
            })
            .finally(() => {
                loading = false;
            });
    });

    const columns: Column<VoucherItem>[] = [
        { key: 'date', label: 'Date', sortable: true },
        { key: 'voucher_type', label: 'Voucher Type', sortable: true },
        { key: 'voucher_number', label: 'Voucher No', sortable: true },
        { key: 'party_ledger_name', label: 'Party Ledger', sortable: true },
        {
            key: 'amount',
            label: 'Amount (₹)',
            sortable: true,
            align: 'right',
            format: (val) => Number(val || 0).toLocaleString('en-IN', { minimumFractionDigits: 2, maximumFractionDigits: 2 })
        },
        {
            key: 'narration',
            label: 'Narration',
            sortable: false,
            format: (val) => (val ? String(val) : '-')
        }
    ];

    let voucherTypes = $derived.by(() => {
        const types = Array.from(new Set(vouchers.map(v => v.voucher_type).filter(Boolean)));
        return ['ALL', ...types];
    });

    let filteredVouchers = $derived.by(() => {
        if (selectedVoucherType === 'ALL') return vouchers;
        return vouchers.filter(v => v.voucher_type === selectedVoucherType);
    });
</script>

<div class="page-container">
    <div class="page-header flex-between">
        <div>
            <h1 class="page-title">Voucher Transaction Register</h1>
            <p class="page-subtitle">Detailed double-entry voucher journal records for {appState.activeCompany?.company_name || 'Active Company'}</p>
        </div>

        {#if vouchers.length > 0}
            <div class="filter-group">
                <label for="vchTypeSelect" class="filter-label">Filter Type:</label>
                <select
                    id="vchTypeSelect"
                    bind:value={selectedVoucherType}
                    class="filter-select"
                >
                    {#each voucherTypes as vType}
                        <option value={vType}>{vType === 'ALL' ? 'All Voucher Types' : vType}</option>
                    {/each}
                </select>
            </div>
        {/if}
    </div>

    {#if !appState.activeCompany}
        <EmptyState
            variant="company"
            title="No Active Company Selected"
            subtitle="Select a company from the top header to explore detailed double-entry voucher transaction registers."
        />
    {:else}
        {#if error}
            <div class="panel error-panel">
                <strong>Error Loading Vouchers:</strong> {error}
            </div>
        {/if}

        <DataGrid
            columns={columns}
            items={filteredVouchers}
            loading={loading}
            searchPlaceholder="Search by party name, voucher number, or narration..."
            exportFilename={`vouchers_${appState.activeCompany?.company_name || 'export'}`}
            emptyTitle="No Voucher Transactions Found"
            emptySubtitle="No journal entry transactions recorded for the active company."
        />
    {/if}
</div>

<style>
    .flex-between {
        display: flex;
        align-items: center;
        justify-content: space-between;
        margin-bottom: 1.5rem;
        flex-wrap: wrap;
        gap: 1rem;
    }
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
    .filter-group {
        display: flex;
        align-items: center;
        gap: 0.5rem;
    }
    .filter-label {
        font-size: 0.8125rem;
        font-weight: 500;
        color: var(--text-sub);
    }
    .filter-select {
        padding: 0.35rem 0.75rem;
        background: var(--bg-surface);
        border: 1px solid var(--border-color);
        border-radius: var(--radius-md);
        font-size: 0.8125rem;
        color: var(--text-main);
        outline: none;
    }
</style>
