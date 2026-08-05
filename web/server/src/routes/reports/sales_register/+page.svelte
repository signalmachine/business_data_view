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
        api.reports.salesRegister(companyId)
            .then(res => {
                if (res && res.data) entries = res.data;
            })
            .catch(err => {
                error = err instanceof Error ? err.message : 'Failed to load Sales Register';
            })
            .finally(() => {
                loading = false;
            });
    });
</script>

<div class="page-container">
    <div class="page-header">
        <div>
            <h1 class="page-title">Sales Register</h1>
            <p class="page-subtitle">Revenue and billing sales vouchers for {appState.activeCompany?.company_name || 'Active Company'}</p>
        </div>
        <Badge variant="success">{entries.length} Sales Vouchers</Badge>
    </div>

    {#if error}
        <div class="panel error-panel">
            <strong>Error Loading Sales Register:</strong> {error}
        </div>
    {/if}

    {#if loading}
        <div class="panel loading-panel">
            <p>Fetching sales invoice register...</p>
        </div>
    {:else if entries.length > 0}
        <div class="panel">
            <Table>
                {#snippet head()}
                    <tr>
                        <th>Date</th>
                        <th>Invoice #</th>
                        <th>Buyer / Customer Ledger</th>
                        <th class="num-col">Invoice Amount (₹)</th>
                        <th>Narration</th>
                    </tr>
                {/snippet}
                {#snippet body()}
                    {#each entries as item}
                        <tr>
                            <td>{item.date}</td>
                            <td class="font-mono">{item.voucher_number}</td>
                            <td class="font-semibold">{item.party_ledger_name}</td>
                            <td class="num-col font-mono text-success">₹ {item.amount}</td>
                            <td class="text-muted">{item.narration || '-'}</td>
                        </tr>
                    {/each}
                {/snippet}
            </Table>
        </div>
    {:else}
        <div class="panel empty-panel">
            <Badge variant="neutral">No Sales Data</Badge>
            <p>No sales vouchers recorded in this period.</p>
        </div>
    {/if}
</div>

<style>
    .page-header { display: flex; justify-content: space-between; align-items: flex-start; margin-bottom: 1.5rem; }
    .page-title { font-size: 1.5rem; font-weight: 700; }
    .page-subtitle { color: var(--text-muted); }
    .error-panel { background-color: rgba(239, 68, 68, 0.1); border: 1px solid var(--error); color: var(--error); padding: 1rem; margin-bottom: 1rem; border-radius: 0.5rem; }
    .loading-panel, .empty-panel { padding: 2rem; text-align: center; color: var(--text-muted); }
    .text-success { color: var(--success, #10b981); }
</style>
