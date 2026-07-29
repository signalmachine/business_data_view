<script lang="ts">
    import { appState } from '$lib/stores.svelte';
    import { api } from '$lib/api';
    import type { VoucherItem } from '$lib/types';
    import Table from '$lib/components/Table.svelte';
    import Badge from '$lib/components/Badge.svelte';

    let vouchers = $state<VoucherItem[]>([]);
    let loading = $state(false);
    let error = $state<string | null>(null);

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
                error = err instanceof Error ? err.message : 'Failed to load vouchers';
            })
            .finally(() => {
                loading = false;
            });
    });
</script>

<div class="page-container">
    <div class="page-header">
        <h1 class="page-title">Voucher Transaction Register</h1>
        <p class="page-subtitle">Journal entry transactions for {appState.activeCompany?.company_name || 'No Active Company'}</p>
    </div>

    {#if error}
        <div class="panel" style="background-color: rgba(239, 68, 68, 0.1); border: 1px solid var(--error); color: var(--error); padding: 1rem; margin-bottom: 1rem; border-radius: 0.5rem;">
            <strong>Error Loading Vouchers:</strong> {error}
        </div>
    {/if}

    <Table>
        {#snippet head()}
            <tr>
                <th>Date</th>
                <th>Voucher Type</th>
                <th>Voucher Number</th>
                <th>Party Ledger</th>
                <th class="num-col">Amount</th>
                <th>Narration</th>
            </tr>
        {/snippet}
        {#snippet body()}
            {#if loading}
                <tr>
                    <td colspan="6" style="text-align: center; color: var(--text-muted); padding: 1.5rem;">Loading transactions...</td>
                </tr>
            {:else if vouchers.length === 0}
                <tr>
                    <td colspan="6" style="text-align: center; color: var(--text-muted); padding: 1.5rem;">No transactions found for active company.</td>
                </tr>
            {:else}
                {#each vouchers as vch}
                    <tr>
                        <td>{vch.date}</td>
                        <td>{vch.voucher_type}</td>
                        <td class="font-mono">{vch.voucher_number}</td>
                        <td class="font-semibold">{vch.party_ledger_name}</td>
                        <td class="num-col">₹ {Number(vch.amount || 0).toLocaleString('en-IN', { minimumFractionDigits: 2 })}</td>
                        <td>{vch.narration || '-'}</td>
                    </tr>
                {/each}
            {/if}
        {/snippet}
    </Table>
</div>

<style>
    .page-header { margin-bottom: 1.5rem; }
    .page-title { font-size: 1.5rem; font-weight: 700; }
    .page-subtitle { color: var(--text-muted); }
</style>
