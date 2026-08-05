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
        api.reports.dayBook(companyId)
            .then(res => {
                if (res && res.data) entries = res.data;
            })
            .catch(err => {
                error = err instanceof Error ? err.message : 'Failed to load Day Book entries';
            })
            .finally(() => {
                loading = false;
            });
    });
</script>

<div class="page-container">
    <div class="page-header">
        <div>
            <h1 class="page-title">Day Book Register</h1>
            <p class="page-subtitle">Chronological accounting journal for {appState.activeCompany?.company_name || 'Active Company'}</p>
        </div>
        <Badge variant="info">{entries.length} Entries</Badge>
    </div>

    {#if error}
        <div class="panel error-panel">
            <strong>Error Loading Day Book:</strong> {error}
        </div>
    {/if}

    {#if loading}
        <div class="panel loading-panel">
            <p>Loading chronological voucher entries...</p>
        </div>
    {:else if entries.length > 0}
        <div class="panel">
            <Table>
                {#snippet head()}
                    <tr>
                        <th>Date</th>
                        <th>Voucher Type</th>
                        <th>Voucher #</th>
                        <th>Party Ledger</th>
                        <th class="num-col">Amount (₹)</th>
                        <th>Narration</th>
                    </tr>
                {/snippet}
                {#snippet body()}
                    {#each entries as item}
                        <tr>
                            <td>{item.date}</td>
                            <td><Badge variant="neutral">{item.voucher_type}</Badge></td>
                            <td class="font-mono">{item.voucher_number}</td>
                            <td class="font-semibold">{item.party_ledger_name}</td>
                            <td class="num-col font-mono">₹ {item.amount}</td>
                            <td class="text-muted">{item.narration || '-'}</td>
                        </tr>
                    {/each}
                {/snippet}
            </Table>
        </div>
    {:else}
        <div class="panel empty-panel">
            <Badge variant="neutral">No Data</Badge>
            <p>No active vouchers found in Day Book for this company.</p>
        </div>
    {/if}
</div>

<style>
    .page-header { display: flex; justify-content: space-between; align-items: flex-start; margin-bottom: 1.5rem; }
    .page-title { font-size: 1.5rem; font-weight: 700; }
    .page-subtitle { color: var(--text-muted); }
    .error-panel { background-color: rgba(239, 68, 68, 0.1); border: 1px solid var(--error); color: var(--error); padding: 1rem; margin-bottom: 1rem; border-radius: 0.5rem; }
    .loading-panel, .empty-panel { padding: 2rem; text-align: center; color: var(--text-muted); }
</style>
