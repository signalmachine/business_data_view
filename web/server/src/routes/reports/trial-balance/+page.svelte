<script lang="ts">
    import { appState } from '$lib/stores.svelte';
    import { api } from '$lib/api';
    import type { TrialBalanceNode } from '$lib/types';
    import Badge from '$lib/components/Badge.svelte';
    import Table from '$lib/components/Table.svelte';

    let nodes = $state<TrialBalanceNode[]>([]);
    let loading = $state(false);
    let errorMessage = $state('');

    let totalDebit = $state(0);
    let totalCredit = $state(0);
    let netDifference = $derived(totalDebit - totalCredit);

    $effect(() => {
        const companyId = appState.activeCompanyId;
        if (!companyId) return;

        loading = true;
        errorMessage = '';

        api.reports.trialBalance(companyId)
            .then(res => {
                if (res && Array.isArray(res.nodes)) {
                    nodes = res.nodes;
                    if (res.total_debit !== undefined) totalDebit = res.total_debit;
                    if (res.total_credit !== undefined) totalCredit = res.total_credit;
                }
            })
            .catch(err => {
                errorMessage = `Failed to load trial balance statement: ${err.message}`;
            })
            .finally(() => {
                loading = false;
            });
    });
</script>

<div class="page-container">
    <div class="page-header flex-between">
        <div>
            <h1 class="page-title">Trial Balance Statement</h1>
            <p class="page-subtitle">Hierarchical ledger tree-table for {appState.activeCompany?.company_name || 'Active Company'}</p>
        </div>
        <div class="header-actions">
            {#if netDifference === 0}
                <Badge variant="success">✓ Net Balanced: ₹0.00</Badge>
            {:else}
                <Badge variant="error">⚠ Imbalance: ₹{netDifference.toFixed(2)}</Badge>
            {/if}
        </div>
    </div>

    {#if errorMessage}
        <div class="panel" style="padding: 1.5rem; text-align: center; border-color: var(--error-bg);">
            <Badge variant="error">API Error</Badge>
            <p style="margin-top: 0.5rem; color: var(--text-sub);">{errorMessage}</p>
        </div>
    {:else if loading}
        <div class="panel" style="padding: 2rem; text-align: center;">
            <p style="color: var(--text-muted);">Loading Trial Balance data...</p>
        </div>
    {:else}
        <Table>
            {#snippet head()}
                <tr>
                    <th>Group / Ledger Name</th>
                    <th>Classification</th>
                    <th class="num-col">Total Debit (Dr)</th>
                    <th class="num-col">Total Credit (Cr)</th>
                    <th class="num-col">Closing Balance</th>
                </tr>
            {/snippet}
            {#snippet body()}
                {#each nodes as node}
                    <tr class={!node.is_ledger ? 'row-group' : ''}>
                        <td class={!node.is_ledger ? 'font-semibold' : ''}>{node.name}</td>
                        <td><span class="type-pill">{node.is_ledger ? 'Ledger' : 'Group'}</span></td>
                        <td class="num-col">{node.debit_total ? `₹ ${node.debit_total.toLocaleString('en-IN', { minimumFractionDigits: 2 })}` : '-'}</td>
                        <td class="num-col">{node.credit_total ? `₹ ${node.credit_total.toLocaleString('en-IN', { minimumFractionDigits: 2 })}` : '-'}</td>
                        <td class="num-col font-semibold">₹ {node.closing_balance.toLocaleString('en-IN', { minimumFractionDigits: 2 })} {node.closing_type}</td>
                    </tr>
                {/each}
                <tr class="summary-row">
                    <td colspan="2" class="font-semibold">TOTAL STATEMENT BALANCE</td>
                    <td class="num-col font-semibold">₹ {totalDebit.toLocaleString('en-IN', { minimumFractionDigits: 2 })}</td>
                    <td class="num-col font-semibold">₹ {totalCredit.toLocaleString('en-IN', { minimumFractionDigits: 2 })}</td>
                    <td class="num-col font-semibold">₹ {Math.abs(netDifference).toLocaleString('en-IN', { minimumFractionDigits: 2 })}</td>
                </tr>
            {/snippet}
        </Table>
    {/if}
</div>

<style>
    .flex-between { display: flex; align-items: center; justify-content: space-between; margin-bottom: 1.5rem; }
    .page-title { font-size: 1.5rem; font-weight: 700; }
    .page-subtitle { color: var(--text-muted); }
    .type-pill { font-size: 0.6875rem; color: var(--text-muted); background: var(--bg-surface-hover); padding: 0.125rem 0.375rem; border-radius: 0.25rem; }
    :global(.row-group) { background-color: rgba(79, 70, 229, 0.03); }
    :global(.summary-row td) { background-color: var(--bg-surface-subtle); border-top: 2px solid var(--border-strong); font-size: 0.875rem; }
</style>
