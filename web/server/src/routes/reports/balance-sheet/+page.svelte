<script lang="ts">
    import { appState } from '$lib/stores.svelte';
    import { api } from '$lib/api';
    import type { BalanceSheetReport } from '$lib/types';
    import Table from '$lib/components/Table.svelte';
    import Badge from '$lib/components/Badge.svelte';

    let bsData = $state<BalanceSheetReport | null>(null);
    let loading = $state(false);
    let errorMessage = $state('');

    $effect(() => {
        const companyId = appState.activeCompanyId;
        if (!companyId) return;

        loading = true;
        errorMessage = '';

        api.reports.balanceSheet(companyId)
            .then(res => {
                if (res) bsData = res;
            })
            .catch(err => {
                errorMessage = `Failed to load Balance Sheet: ${err.message}`;
            })
            .finally(() => {
                loading = false;
            });
    });
</script>

<div class="page-container">
    <div class="page-header">
        <h1 class="page-title">Balance Sheet Statement</h1>
        <p class="page-subtitle">Assets vs Liabilities Double-Entry Comparison for {appState.activeCompany?.company_name || 'Active Company'}</p>
    </div>

    {#if errorMessage}
        <div class="panel" style="padding: 1.5rem; text-align: center;">
            <Badge variant="error">API Error</Badge>
            <p style="margin-top: 0.5rem; color: var(--text-sub);">{errorMessage}</p>
        </div>
    {:else if loading}
        <div class="panel" style="padding: 2rem; text-align: center;">
            <p style="color: var(--text-muted);">Loading Balance Sheet statement...</p>
        </div>
    {:else}
        <div class="grid-cols-2">
            <!-- Liabilities Column -->
            <div class="panel">
                <div class="panel-header">
                    <span class="panel-title">Capital & Liabilities</span>
                </div>

                <Table>
                    {#snippet head()}
                        <tr>
                            <th>Capital & Liabilities</th>
                            <th class="num-col">Amount (₹)</th>
                        </tr>
                    {/snippet}
                    {#snippet body()}
                        {#if bsData?.liabilities}
                            {#each bsData.liabilities as item}
                                <tr>
                                    <td>{item.name}</td>
                                    <td class="num-col">₹ {item.amount?.toLocaleString('en-IN', { minimumFractionDigits: 2 })}</td>
                                </tr>
                            {/each}
                        {/if}
                        <tr class="summary-row">
                            <td class="font-semibold">TOTAL LIABILITIES</td>
                            <td class="num-col font-semibold">₹ {(bsData?.total_liabilities || 0).toLocaleString('en-IN', { minimumFractionDigits: 2 })}</td>
                        </tr>
                    {/snippet}
                </Table>
            </div>

            <!-- Assets Column -->
            <div class="panel">
                <div class="panel-header">
                    <span class="panel-title">Property & Assets</span>
                </div>

                <Table>
                    {#snippet head()}
                        <tr>
                            <th>Assets & Investments</th>
                            <th class="num-col">Amount (₹)</th>
                        </tr>
                    {/snippet}
                    {#snippet body()}
                        {#if bsData?.assets}
                            {#each bsData.assets as item}
                                <tr>
                                    <td>{item.name}</td>
                                    <td class="num-col">₹ {item.amount?.toLocaleString('en-IN', { minimumFractionDigits: 2 })}</td>
                                </tr>
                            {/each}
                        {/if}
                        <tr class="summary-row">
                            <td class="font-semibold">TOTAL ASSETS</td>
                            <td class="num-col font-semibold">₹ {(bsData?.total_assets || 0).toLocaleString('en-IN', { minimumFractionDigits: 2 })}</td>
                        </tr>
                    {/snippet}
                </Table>
            </div>
        </div>
    {/if}
</div>

<style>
    .page-header { margin-bottom: 1.5rem; }
    .page-title { font-size: 1.5rem; font-weight: 700; }
    .page-subtitle { color: var(--text-muted); }
    :global(.summary-row td) { background-color: var(--bg-surface-subtle); border-top: 2px solid var(--border-strong); }
</style>
