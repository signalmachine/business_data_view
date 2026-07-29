<script lang="ts">
    import { appState } from '$lib/stores.svelte';
    import { api } from '$lib/api';
    import type { PnLReport } from '$lib/types';
    import Table from '$lib/components/Table.svelte';
    import Badge from '$lib/components/Badge.svelte';

    let pnlData = $state<PnLReport | null>(null);
    let loading = $state(false);
    let errorMessage = $state('');

    $effect(() => {
        const companyId = appState.activeCompanyId;
        if (!companyId) return;

        loading = true;
        errorMessage = '';

        api.reports.pnl(companyId)
            .then(res => {
                if (res) pnlData = res;
            })
            .catch(err => {
                errorMessage = `Failed to load P&L Statement: ${err.message}`;
            })
            .finally(() => {
                loading = false;
            });
    });
</script>

<div class="page-container">
    <div class="page-header">
        <h1 class="page-title">Profit & Loss Statement</h1>
        <p class="page-subtitle">Revenue, COGS, Operating Expenses & Net Income for {appState.activeCompany?.company_name || 'Active Company'}</p>
    </div>

    {#if errorMessage}
        <div class="panel" style="padding: 1.5rem; text-align: center;">
            <Badge variant="error">API Error</Badge>
            <p style="margin-top: 0.5rem; color: var(--text-sub);">{errorMessage}</p>
        </div>
    {:else if loading}
        <div class="panel" style="padding: 2rem; text-align: center;">
            <p style="color: var(--text-muted);">Loading Profit & Loss statement...</p>
        </div>
    {:else}
        <div class="panel">
            <div class="panel-header">
                <span class="panel-title">Statement Breakdown ({appState.selectedPeriod})</span>
            </div>

            <Table>
                {#snippet head()}
                    <tr>
                        <th>Particulars</th>
                        <th class="num-col">Sub-Total (₹)</th>
                        <th class="num-col">Total Amount (₹)</th>
                    </tr>
                {/snippet}
                {#snippet body()}
                    <!-- Revenue -->
                    <tr class="header-row">
                        <td class="font-semibold">INCOME / REVENUE FROM OPERATIONS</td>
                        <td></td>
                        <td></td>
                    </tr>
                    {#if pnlData?.sales_revenue?.items}
                        {#each pnlData.sales_revenue.items as item}
                            <tr>
                                <td style="padding-left: 2rem;">{item.name}</td>
                                <td class="num-col">₹ {item.amount?.toLocaleString('en-IN', { minimumFractionDigits: 2 })}</td>
                                <td></td>
                            </tr>
                        {/each}
                    {/if}
                    <tr class="subtotal-row">
                        <td class="font-semibold">Gross Operating Revenue</td>
                        <td></td>
                        <td class="num-col font-semibold">₹ {(pnlData?.sales_revenue?.total || 0).toLocaleString('en-IN', { minimumFractionDigits: 2 })}</td>
                    </tr>

                    <!-- COGS -->
                    <tr class="header-row">
                        <td class="font-semibold">COST OF GOODS SOLD & DIRECT EXPENSES</td>
                        <td></td>
                        <td></td>
                    </tr>
                    {#if pnlData?.cost_of_goods_sold?.items}
                        {#each pnlData.cost_of_goods_sold.items as item}
                            <tr>
                                <td style="padding-left: 2rem;">{item.name}</td>
                                <td class="num-col">₹ {item.amount?.toLocaleString('en-IN', { minimumFractionDigits: 2 })}</td>
                                <td></td>
                            </tr>
                        {/each}
                    {/if}
                    <tr class="subtotal-row">
                        <td class="font-semibold">Total Direct Costs</td>
                        <td></td>
                        <td class="num-col font-semibold">₹ {(pnlData?.cost_of_goods_sold?.total || 0).toLocaleString('en-IN', { minimumFractionDigits: 2 })}</td>
                    </tr>

                    <!-- Gross Profit -->
                    <tr class="highlight-row">
                        <td class="font-semibold">GROSS PROFIT MARGIN</td>
                        <td></td>
                        <td class="num-col font-semibold" style="color: var(--primary);">₹ {(pnlData?.gross_profit || 0).toLocaleString('en-IN', { minimumFractionDigits: 2 })}</td>
                    </tr>

                    <!-- Indirect Expenses -->
                    <tr class="header-row">
                        <td class="font-semibold">INDIRECT OPERATING EXPENSES</td>
                        <td></td>
                        <td></td>
                    </tr>
                    {#if pnlData?.indirect_expenses?.items}
                        {#each pnlData.indirect_expenses.items as item}
                            <tr>
                                <td style="padding-left: 2rem;">{item.name}</td>
                                <td class="num-col">₹ {item.amount?.toLocaleString('en-IN', { minimumFractionDigits: 2 })}</td>
                                <td></td>
                            </tr>
                        {/each}
                    {/if}
                    <tr class="subtotal-row">
                        <td class="font-semibold">Total Operating Overhead</td>
                        <td></td>
                        <td class="num-col font-semibold">₹ {(pnlData?.indirect_expenses?.total || 0).toLocaleString('en-IN', { minimumFractionDigits: 2 })}</td>
                    </tr>

                    <!-- Net Profit -->
                    <tr class="highlight-row">
                        <td class="font-semibold">NET OPERATING PROFIT BEFORE TAX</td>
                        <td></td>
                        <td class="num-col font-semibold" style="color: var(--success);">₹ {(pnlData?.net_profit || 0).toLocaleString('en-IN', { minimumFractionDigits: 2 })}</td>
                    </tr>
                {/snippet}
            </Table>
        </div>
    {/if}
</div>

<style>
    .page-header { margin-bottom: 1.5rem; }
    .page-title { font-size: 1.5rem; font-weight: 700; }
    .page-subtitle { color: var(--text-muted); }
    :global(.header-row td) { background-color: var(--bg-surface-subtle); letter-spacing: 0.04em; }
    :global(.subtotal-row td) { border-top: 1px dashed var(--border-color); }
    :global(.highlight-row td) { background-color: rgba(79, 70, 229, 0.04); font-size: 0.9375rem; border-top: 2px solid var(--border-strong); }
</style>
