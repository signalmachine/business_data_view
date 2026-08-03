<script lang="ts">
    import { appState } from '$lib/stores.svelte';
    import { api } from '$lib/api';
    import type { BalanceSheetReport } from '$lib/types';
    import Table from '$lib/components/Table.svelte';
    import Badge from '$lib/components/Badge.svelte';
    import ExportToolbar from '$lib/components/ExportToolbar.svelte';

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

    function exportCSV() {
        if (!bsData) return;
        const companyName = appState.activeCompany?.company_name || 'export';
        const dateStr = new Date().toISOString().slice(0, 10);
        const filename = `balance_sheet_${companyName.toLowerCase().replace(/[^a-z0-9]/g, '_')}_${dateStr}.csv`;

        const liabilities = bsData.liabilities || [];
        const assets = bsData.assets || [];
        const maxRows = Math.max(liabilities.length, assets.length);

        const rows: string[] = [
            '"Capital & Liabilities","Amount (₹)","Assets & Investments","Amount (₹)"'
        ];

        for (let i = 0; i < maxRows; i++) {
            const lItem = liabilities[i];
            const aItem = assets[i];
            const lName = lItem ? `"${(lItem.name || '').replace(/"/g, '""')}"` : '""';
            const lAmt = lItem ? `"${(lItem.amount || 0).toFixed(2)}"` : '""';
            const aName = aItem ? `"${(aItem.name || '').replace(/"/g, '""')}"` : '""';
            const aAmt = aItem ? `"${(aItem.amount || 0).toFixed(2)}"` : '""';
            rows.push(`${lName},${lAmt},${aName},${aAmt}`);
        }

        rows.push(`"TOTAL LIABILITIES","${(bsData.total_liabilities || 0).toFixed(2)}","TOTAL ASSETS","${(bsData.total_assets || 0).toFixed(2)}"`);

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
        if (!bsData) return;
        const companyName = appState.activeCompany?.company_name || 'export';
        const dateStr = new Date().toISOString().slice(0, 10);
        const filename = `balance_sheet_${companyName.toLowerCase().replace(/[^a-z0-9]/g, '_')}_${dateStr}.xls`;

        const liabilities = bsData.liabilities || [];
        const assets = bsData.assets || [];
        const maxRows = Math.max(liabilities.length, assets.length);

        let bodyRows = '';
        for (let i = 0; i < maxRows; i++) {
            const lItem = liabilities[i];
            const aItem = assets[i];
            bodyRows += `
                <tr>
                    <td>${lItem ? lItem.name : ''}</td>
                    <td style="text-align: right;">${lItem ? (lItem.amount || 0).toFixed(2) : ''}</td>
                    <td>${aItem ? aItem.name : ''}</td>
                    <td style="text-align: right;">${aItem ? (aItem.amount || 0).toFixed(2) : ''}</td>
                </tr>
            `;
        }

        let html = `<html xmlns:o="urn:schemas-microsoft-com:office:office" xmlns:x="urn:schemas-microsoft-com:office:excel" xmlns="http://www.w3.org/TR/REC-html40">
        <head><meta charset="utf-8"/></head>
        <body>
        <h2>Balance Sheet Statement - ${companyName}</h2>
        <table border="1">
            <thead>
                <tr style="background-color: #f8fafc;">
                    <th>Capital & Liabilities</th>
                    <th>Amount (₹)</th>
                    <th>Assets & Investments</th>
                    <th>Amount (₹)</th>
                </tr>
            </thead>
            <tbody>
                ${bodyRows}
                <tr style="font-weight: bold; background-color: #e2e8f0;">
                    <td>TOTAL LIABILITIES</td>
                    <td style="text-align: right;">${(bsData.total_liabilities || 0).toFixed(2)}</td>
                    <td>TOTAL ASSETS</td>
                    <td style="text-align: right;">${(bsData.total_assets || 0).toFixed(2)}</td>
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
            <h1 class="page-title">Balance Sheet Statement</h1>
            <p class="page-subtitle">Assets vs Liabilities Double-Entry Comparison for {appState.activeCompany?.company_name || 'Active Company'}</p>
        </div>

        <div class="header-actions">
            <ExportToolbar
                onExportCSV={exportCSV}
                onExportExcel={exportExcel}
                disabled={loading || !bsData}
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
    .flex-between { display: flex; align-items: center; justify-content: space-between; margin-bottom: 1.5rem; flex-wrap: wrap; gap: 1rem; }
    .header-actions { display: flex; align-items: center; gap: 1rem; }
    .page-title { font-size: 1.5rem; font-weight: 700; }
    .page-subtitle { color: var(--text-muted); }
    :global(.summary-row td) { background-color: var(--bg-surface-subtle); border-top: 2px solid var(--border-strong); }
</style>
