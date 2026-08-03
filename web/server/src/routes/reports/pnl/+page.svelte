<script lang="ts">
    import { appState } from '$lib/stores.svelte';
    import { api } from '$lib/api';
    import type { PnLReport } from '$lib/types';
    import Table from '$lib/components/Table.svelte';
    import Badge from '$lib/components/Badge.svelte';
    import ExportToolbar from '$lib/components/ExportToolbar.svelte';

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

    function exportCSV() {
        if (!pnlData) return;
        const companyName = appState.activeCompany?.company_name || 'export';
        const dateStr = new Date().toISOString().slice(0, 10);
        const filename = `profit_and_loss_${companyName.toLowerCase().replace(/[^a-z0-9]/g, '_')}_${dateStr}.csv`;

        const rows: string[] = [
            '"Particulars","Sub-Total (₹)","Total Amount (₹)"',
            '"INCOME / REVENUE FROM OPERATIONS","",""'
        ];

        if (pnlData.sales_revenue?.items) {
            pnlData.sales_revenue.items.forEach(item => {
                rows.push(`"${(item.name || '').replace(/"/g, '""')}","${(item.amount || 0).toFixed(2)}",""`);
            });
        }
        rows.push(`"Gross Operating Revenue","","${(pnlData.sales_revenue?.total || 0).toFixed(2)}"`);

        rows.push('"COST OF GOODS SOLD & DIRECT EXPENSES","",""');
        if (pnlData.cost_of_goods_sold?.items) {
            pnlData.cost_of_goods_sold.items.forEach(item => {
                rows.push(`"${(item.name || '').replace(/"/g, '""')}","${(item.amount || 0).toFixed(2)}",""`);
            });
        }
        rows.push(`"Total Direct Costs","","${(pnlData.cost_of_goods_sold?.total || 0).toFixed(2)}"`);

        rows.push(`"GROSS PROFIT MARGIN","","${(pnlData.gross_profit || 0).toFixed(2)}"`);

        rows.push('"INDIRECT OPERATING EXPENSES","",""');
        if (pnlData.indirect_expenses?.items) {
            pnlData.indirect_expenses.items.forEach(item => {
                rows.push(`"${(item.name || '').replace(/"/g, '""')}","${(item.amount || 0).toFixed(2)}",""`);
            });
        }
        rows.push(`"Total Operating Overhead","","${(pnlData.indirect_expenses?.total || 0).toFixed(2)}"`);

        rows.push(`"NET OPERATING PROFIT BEFORE TAX","","${(pnlData.net_profit || 0).toFixed(2)}"`);

        const csvContent = rows.join('\n');
        const blob = new Blob([csvContent], { type: 'text/csv;charset=utf-8;' });
        const url = URL.createObjectURL(blob);
        const link = document.createElement('a');
        link.setAttribute('href', url);
        link.setAttribute('download', filename);
        document.body.appendChild(link);
        link.click();
        document.body.removeChild(link);
        URL.revokeObjectURL(url);
    }

    function exportExcel() {
        if (!pnlData) return;
        const companyName = appState.activeCompany?.company_name || 'export';
        const dateStr = new Date().toISOString().slice(0, 10);
        const filename = `profit_and_loss_${companyName.toLowerCase().replace(/[^a-z0-9]/g, '_')}_${dateStr}.xls`;

        let html = `<html xmlns:o="urn:schemas-microsoft-com:office:office" xmlns:x="urn:schemas-microsoft-com:office:excel" xmlns="http://www.w3.org/TR/REC-html40">
        <head><meta charset="utf-8"/></head>
        <body>
        <h2>Profit & Loss Statement - ${companyName} (${appState.selectedPeriod})</h2>
        <table border="1">
            <thead>
                <tr style="background-color: #f8fafc;">
                    <th>Particulars</th>
                    <th>Sub-Total (₹)</th>
                    <th>Total Amount (₹)</th>
                </tr>
            </thead>
            <tbody>
                <tr style="font-weight: bold; background-color: #f1f5f9;">
                    <td>INCOME / REVENUE FROM OPERATIONS</td>
                    <td></td>
                    <td></td>
                </tr>
                ${pnlData.sales_revenue?.items ? pnlData.sales_revenue.items.map(item => `
                    <tr>
                        <td style="padding-left: 20px;">${item.name}</td>
                        <td style="text-align: right;">${(item.amount || 0).toFixed(2)}</td>
                        <td></td>
                    </tr>
                `).join('') : ''}
                <tr style="font-weight: bold;">
                    <td>Gross Operating Revenue</td>
                    <td></td>
                    <td style="text-align: right;">${(pnlData.sales_revenue?.total || 0).toFixed(2)}</td>
                </tr>

                <tr style="font-weight: bold; background-color: #f1f5f9;">
                    <td>COST OF GOODS SOLD & DIRECT EXPENSES</td>
                    <td></td>
                    <td></td>
                </tr>
                ${pnlData.cost_of_goods_sold?.items ? pnlData.cost_of_goods_sold.items.map(item => `
                    <tr>
                        <td style="padding-left: 20px;">${item.name}</td>
                        <td style="text-align: right;">${(item.amount || 0).toFixed(2)}</td>
                        <td></td>
                    </tr>
                `).join('') : ''}
                <tr style="font-weight: bold;">
                    <td>Total Direct Costs</td>
                    <td></td>
                    <td style="text-align: right;">${(pnlData.cost_of_goods_sold?.total || 0).toFixed(2)}</td>
                </tr>

                <tr style="font-weight: bold; background-color: #e0e7ff;">
                    <td>GROSS PROFIT MARGIN</td>
                    <td></td>
                    <td style="text-align: right;">${(pnlData.gross_profit || 0).toFixed(2)}</td>
                </tr>

                <tr style="font-weight: bold; background-color: #f1f5f9;">
                    <td>INDIRECT OPERATING EXPENSES</td>
                    <td></td>
                    <td></td>
                </tr>
                ${pnlData.indirect_expenses?.items ? pnlData.indirect_expenses.items.map(item => `
                    <tr>
                        <td style="padding-left: 20px;">${item.name}</td>
                        <td style="text-align: right;">${(item.amount || 0).toFixed(2)}</td>
                        <td></td>
                    </tr>
                `).join('') : ''}
                <tr style="font-weight: bold;">
                    <td>Total Operating Overhead</td>
                    <td></td>
                    <td style="text-align: right;">${(pnlData.indirect_expenses?.total || 0).toFixed(2)}</td>
                </tr>

                <tr style="font-weight: bold; background-color: #d1fae5;">
                    <td>NET OPERATING PROFIT BEFORE TAX</td>
                    <td></td>
                    <td style="text-align: right;">${(pnlData.net_profit || 0).toFixed(2)}</td>
                </tr>
            </tbody>
        </table>
        </body>
        </html>`;

        const blob = new Blob([html], { type: 'application/vnd.ms-excel' });
        const url = URL.createObjectURL(blob);
        const link = document.createElement('a');
        link.setAttribute('href', url);
        link.setAttribute('download', filename);
        document.body.appendChild(link);
        link.click();
        document.body.removeChild(link);
        URL.revokeObjectURL(url);
    }
</script>

<div class="page-container">
    <div class="page-header flex-between">
        <div>
            <h1 class="page-title">Profit & Loss Statement</h1>
            <p class="page-subtitle">Revenue, COGS, Operating Expenses & Net Income for {appState.activeCompany?.company_name || 'Active Company'}</p>
        </div>

        <div class="header-actions">
            <ExportToolbar
                onExportCSV={exportCSV}
                onExportExcel={exportExcel}
                disabled={loading || !pnlData}
            />
        </div>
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
    .flex-between { display: flex; align-items: center; justify-content: space-between; margin-bottom: 1.5rem; flex-wrap: wrap; gap: 1rem; }
    .header-actions { display: flex; align-items: center; gap: 1rem; }
    .page-title { font-size: 1.5rem; font-weight: 700; }
    .page-subtitle { color: var(--text-muted); }
    :global(.header-row td) { background-color: var(--bg-surface-subtle); letter-spacing: 0.04em; }
    :global(.subtotal-row td) { border-top: 1px dashed var(--border-color); }
    :global(.highlight-row td) { background-color: rgba(79, 70, 229, 0.04); font-size: 0.9375rem; border-top: 2px solid var(--border-strong); }
</style>
