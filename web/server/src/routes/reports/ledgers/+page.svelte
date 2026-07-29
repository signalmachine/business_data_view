<script lang="ts">
    import { appState } from '$lib/stores.svelte';
    import { api } from '$lib/api';
    import type { LedgerItem } from '$lib/types';
    import Table from '$lib/components/Table.svelte';
    import Input from '$lib/components/Input.svelte';
    import Badge from '$lib/components/Badge.svelte';

    let search = $state('');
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
                error = err instanceof Error ? err.message : 'Failed to load ledgers';
            })
            .finally(() => {
                loading = false;
            });
    });

    let filtered = $derived(
        ledgers.filter(l => l.name.toLowerCase().includes(search.toLowerCase()) || l.parent?.toLowerCase().includes(search.toLowerCase()))
    );
</script>

<div class="page-container">
    <div class="page-header flex-between">
        <div>
            <h1 class="page-title">Ledger Register Explorer</h1>
            <p class="page-subtitle">Master account books for {appState.activeCompany?.company_name || 'Active Company'}</p>
        </div>
        <div style="width: 280px;">
            <Input placeholder="Search ledgers..." bind:value={search} />
        </div>
    </div>

    {#if error}
        <div class="panel" style="background-color: rgba(239, 68, 68, 0.1); border: 1px solid var(--error); color: var(--error); padding: 1rem; margin-bottom: 1rem; border-radius: 0.5rem;">
            <strong>Error Loading Ledgers:</strong> {error}
        </div>
    {/if}

    <Table>
        {#snippet head()}
            <tr>
                <th>Ledger Name</th>
                <th>Parent Group</th>
                <th>PAN Number</th>
                <th class="num-col">Opening Balance</th>
                <th class="num-col">Closing Balance</th>
            </tr>
        {/snippet}
        {#snippet body()}
            {#if loading}
                <tr>
                    <td colspan="5" style="text-align: center; color: var(--text-muted); padding: 1.5rem;">Loading ledgers list...</td>
                </tr>
            {:else if filtered.length === 0}
                <tr>
                    <td colspan="5" style="text-align: center; color: var(--text-muted); padding: 1.5rem;">No master ledgers found for active company.</td>
                </tr>
            {:else}
                {#each filtered as ledger}
                    <tr>
                        <td class="font-semibold">{ledger.name}</td>
                        <td>{ledger.parent}</td>
                        <td class="font-mono">{ledger.pan || 'MISSING'}</td>
                        <td class="num-col">₹ {Number(ledger.opening_balance || 0).toLocaleString('en-IN', { minimumFractionDigits: 2 })}</td>
                        <td class="num-col font-semibold">₹ {Number(ledger.closing_balance || 0).toLocaleString('en-IN', { minimumFractionDigits: 2 })}</td>
                    </tr>
                {/each}
            {/if}
        {/snippet}
    </Table>
</div>

<style>
    .flex-between { display: flex; align-items: center; justify-content: space-between; margin-bottom: 1.5rem; }
    .page-title { font-size: 1.5rem; font-weight: 700; }
    .page-subtitle { color: var(--text-muted); }
</style>
