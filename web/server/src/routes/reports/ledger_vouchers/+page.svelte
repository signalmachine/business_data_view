<script lang="ts">
    import { appState } from '$lib/stores.svelte';
    import { api } from '$lib/api';
    import type { LedgerVoucherEntry } from '$lib/types';
    import Badge from '$lib/components/Badge.svelte';
    import Table from '$lib/components/Table.svelte';

    let entries = $state<LedgerVoucherEntry[]>([]);
    let loading = $state(false);
    let error = $state<string | null>(null);
    let searchFilter = $state('');

    function loadVouchers() {
        const companyId = appState.activeCompanyId;
        if (!companyId) return;

        loading = true;
        error = null;
        api.reports.ledgerVouchers(companyId, searchFilter)
            .then(res => {
                if (res && res.data) entries = res.data;
            })
            .catch(err => {
                error = err instanceof Error ? err.message : 'Failed to load Ledger Vouchers';
            })
            .finally(() => {
                loading = false;
            });
    }

    $effect(() => {
        loadVouchers();
    });
</script>

<div class="page-container">
    <div class="page-header">
        <div>
            <h1 class="page-title">Ledger Voucher Cards</h1>
            <p class="page-subtitle">Chronological ledger line audit breakdown for {appState.activeCompany?.company_name || 'Active Company'}</p>
        </div>
        <div class="search-box">
            <input
                type="text"
                placeholder="Filter by ledger name..."
                bind:value={searchFilter}
                oninput={() => loadVouchers()}
                class="search-input"
            />
        </div>
    </div>

    {#if error}
        <div class="panel error-panel">
            <strong>Error Loading Ledger Vouchers:</strong> {error}
        </div>
    {/if}

    {#if loading}
        <div class="panel loading-panel">
            <p>Querying ledger transaction cards...</p>
        </div>
    {:else if entries.length > 0}
        <div class="panel">
            <Table>
                {#snippet head()}
                    <tr>
                        <th>Date</th>
                        <th>Ledger Name</th>
                        <th>Voucher #</th>
                        <th>Type</th>
                        <th>Party Ledger</th>
                        <th class="num-col">Debit (₹)</th>
                        <th class="num-col">Credit (₹)</th>
                    </tr>
                {/snippet}
                {#snippet body()}
                    {#each entries as item}
                        <tr>
                            <td>{item.date}</td>
                            <td class="font-semibold">{item.ledger_name}</td>
                            <td class="font-mono">{item.voucher_number}</td>
                            <td><Badge variant="neutral">{item.voucher_type}</Badge></td>
                            <td>{item.party_ledger_name || '-'}</td>
                            <td class="num-col font-mono text-error">{Number(item.debit_amount) > 0 ? `₹ ${item.debit_amount}` : '-'}</td>
                            <td class="num-col font-mono text-success">{Number(item.credit_amount) > 0 ? `₹ ${item.credit_amount}` : '-'}</td>
                        </tr>
                    {/each}
                {/snippet}
            </Table>
        </div>
    {:else}
        <div class="panel empty-panel">
            <Badge variant="neutral">No Entries</Badge>
            <p>No ledger vouchers found matching query.</p>
        </div>
    {/if}
</div>

<style>
    .page-header { display: flex; justify-content: space-between; align-items: center; margin-bottom: 1.5rem; }
    .page-title { font-size: 1.5rem; font-weight: 700; }
    .page-subtitle { color: var(--text-muted); }
    .search-input { padding: 0.5rem 0.75rem; border: 1px solid var(--border-color); border-radius: var(--radius-md); font-size: 0.875rem; background: var(--bg-surface); color: var(--text-main); }
    .error-panel { background-color: rgba(239, 68, 68, 0.1); border: 1px solid var(--error); color: var(--error); padding: 1rem; margin-bottom: 1rem; border-radius: 0.5rem; }
    .loading-panel, .empty-panel { padding: 2rem; text-align: center; color: var(--text-muted); }
    .text-success { color: var(--success, #10b981); }
    .text-error { color: var(--error, #ef4444); }
</style>
