<script lang="ts">
    import { appState } from '$lib/stores.svelte';
    import { api } from '$lib/api';
    import type { DayBookEntry } from '$lib/types';
    import Badge from '$lib/components/Badge.svelte';
    import Table from '$lib/components/Table.svelte';

    let entries = $state<DayBookEntry[]>([]);
    let loading = $state(false);
    let error = $state<string | null>(null);

    $effect(() => {
        const companyId = appState.activeCompanyId;
        if (!companyId) return;

        loading = true;
        error = null;
        api.reports.purchaseRegister(companyId)
            .then(res => {
                if (res && res.data) entries = res.data;
            })
            .catch(err => {
                error = err instanceof Error ? err.message : 'Failed to load Purchase Register';
            })
            .finally(() => {
                loading = false;
            });
    });
</script>

<div class="page-container">
    <div class="page-header">
        <div>
            <h1 class="page-title">Purchase Register</h1>
            <p class="page-subtitle">Supplier purchase bills and procurement vouchers for {appState.activeCompany?.company_name || 'Active Company'}</p>
        </div>
        <Badge variant="warning">{entries.length} Purchase Vouchers</Badge>
    </div>

    {#if error}
        <div class="panel error-panel">
            <strong>Error Loading Purchase Register:</strong> {error}
        </div>
    {/if}

    {#if loading}
        <div class="panel loading-panel">
            <p>Fetching purchase register...</p>
        </div>
    {:else if entries.length > 0}
        <div class="panel">
            <Table>
                {#snippet head()}
                    <tr>
                        <th>Date</th>
                        <th>Bill #</th>
                        <th>Supplier / Vendor Ledger</th>
                        <th class="num-col">Bill Amount (₹)</th>
                        <th>Narration</th>
                    </tr>
                {/snippet}
                {#snippet body()}
                    {#each entries as item}
                        <tr>
                            <td>{item.date}</td>
                            <td class="font-mono">{item.voucher_number}</td>
                            <td class="font-semibold">{item.party_ledger_name}</td>
                            <td class="num-col font-mono text-warning">₹ {item.amount}</td>
                            <td class="text-muted">{item.narration || '-'}</td>
                        </tr>
                    {/each}
                {/snippet}
            </Table>
        </div>
    {:else}
        <div class="panel empty-panel">
            <Badge variant="neutral">No Purchase Data</Badge>
            <p>No purchase vouchers recorded in this period.</p>
        </div>
    {/if}
</div>

<style>
    .page-header { display: flex; justify-content: space-between; align-items: flex-start; margin-bottom: 1.5rem; }
    .page-title { font-size: 1.5rem; font-weight: 700; }
    .page-subtitle { color: var(--text-muted); }
    .error-panel { background-color: rgba(239, 68, 68, 0.1); border: 1px solid var(--error); color: var(--error); padding: 1rem; margin-bottom: 1rem; border-radius: 0.5rem; }
    .loading-panel, .empty-panel { padding: 2rem; text-align: center; color: var(--text-muted); }
    .text-warning { color: var(--warning, #f59e0b); }
</style>
