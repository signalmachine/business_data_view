<script lang="ts">
    import { appState } from '$lib/stores.svelte';
    import { api } from '$lib/api';
    import type { BalanceSheetReport } from '$lib/types';
    import Table from '$lib/components/Table.svelte';
    import Badge from '$lib/components/Badge.svelte';
    import ExportToolbar from '$lib/components/ExportToolbar.svelte';
    import PeriodPicker from '$lib/components/PeriodPicker.svelte';

    let bsData = $state<BalanceSheetReport | null>(null);
    let loading = $state(false);
    let errorMessage = $state('');
    let hideZeroBalances = $state<boolean>(true);

    function loadData() {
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
    }

    $effect(() => {
        const companyId = appState.activeCompanyId;
        const fromDate = appState.fromDate;
        const toDate = appState.toDate;
        if (!companyId) return;
        loadData();
    });

    function formatNum(val: number | string | undefined): string {
        const num = Number(val || 0);
        if (isNaN(num) || num === 0) return '0.00';
        return num.toLocaleString('en-IN', { minimumFractionDigits: 2, maximumFractionDigits: 2 });
    }

    function filterItems(items: { name: string; amount: number | string }[] | undefined) {
        if (!items) return [];
        if (!hideZeroBalances) return items;
        return items.filter(item => Math.abs(Number(item.amount || 0)) > 0.001);
    }

    function exportCSV() {
        if (!bsData) return;
        const companyName = appState.activeCompany?.company_name || 'export';
        const dateStr = new Date().toISOString().slice(0, 10);
        const filename = `balance_sheet_${companyName.toLowerCase().replace(/[^a-z0-9]/g, '_')}_${dateStr}.csv`;

        const liabilities = filterItems(bsData.liabilities);
        const assets = filterItems(bsData.assets);
        const maxRows = Math.max(liabilities.length, assets.length);

        const rows: string[] = [
            '"Capital & Liabilities","Amount (₹)","Assets & Investments","Amount (₹)"'
        ];

        for (let i = 0; i < maxRows; i++) {
            const lItem = liabilities[i];
            const aItem = assets[i];
            const lName = lItem ? `"${(lItem.name || '').replace(/"/g, '""')}"` : '""';
            const lAmt = lItem ? `"${formatNum(lItem.amount)}"` : '""';
            const aName = aItem ? `"${(aItem.name || '').replace(/"/g, '""')}"` : '""';
            const aAmt = aItem ? `"${formatNum(aItem.amount)}"` : '""';
            rows.push(`${lName},${lAmt},${aName},${aAmt}`);
        }

        rows.push(`"TOTAL LIABILITIES","${formatNum(bsData.total_liabilities)}","TOTAL ASSETS","${formatNum(bsData.total_assets)}"`);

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

        const liabilities = filterItems(bsData.liabilities);
        const assets = filterItems(bsData.assets);
        const maxRows = Math.max(liabilities.length, assets.length);

        let bodyRows = '';
        for (let i = 0; i < maxRows; i++) {
            const lItem = liabilities[i];
            const aItem = assets[i];
            bodyRows += `
                <tr>
                    <td>${lItem ? lItem.name : ''}</td>
                    <td style="text-align: right;">${lItem ? formatNum(lItem.amount) : ''}</td>
                    <td>${aItem ? aItem.name : ''}</td>
                    <td style="text-align: right;">${aItem ? formatNum(aItem.amount) : ''}</td>
                </tr>
            `;
        }

        let html = `<html xmlns:o="urn:schemas-microsoft-com:office:office" xmlns:x="urn:schemas-microsoft-com:office:excel" xmlns="http://www.w3.org/TR/REC-html40">
        <head><meta charset="utf-8"/></head>
        <body>
        <h2>Balance Sheet Statement - ${companyName} (${appState.selectedPeriod})</h2>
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
                    <td style="text-align: right;">${formatNum(bsData.total_liabilities)}</td>
                    <td>TOTAL ASSETS</td>
                    <td style="text-align: right;">${formatNum(bsData.total_assets)}</td>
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
            <PeriodPicker onChange={loadData} />
            <ExportToolbar
                onExportCSV={exportCSV}
                onExportExcel={exportExcel}
                disabled={loading || !bsData}
            />
        </div>
    </div>

    <!-- Controls Bar -->
    <div class="controls-bar">
        <span class="statement-tag">Statement Period: <strong>{appState.selectedPeriod}</strong></span>
        <label class="zero-toggle">
            <input type="checkbox" bind:checked={hideZeroBalances} />
            <span>Hide Zero Balances</span>
        </label>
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
                        {#each filterItems(bsData?.liabilities) as item}
                            <tr>
                                <td>{item.name}</td>
                                <td class="num-col">{formatNum(item.amount)}</td>
                            </tr>
                        {/each}
                        <tr class="summary-row">
                            <td class="font-semibold">TOTAL LIABILITIES</td>
                            <td class="num-col font-semibold">{formatNum(bsData?.total_liabilities)}</td>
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
                        {#each filterItems(bsData?.assets) as item}
                            <tr>
                                <td>{item.name}</td>
                                <td class="num-col">{formatNum(item.amount)}</td>
                            </tr>
                        {/each}
                        <tr class="summary-row">
                            <td class="font-semibold">TOTAL ASSETS</td>
                            <td class="num-col font-semibold">{formatNum(bsData?.total_assets)}</td>
                        </tr>
                    {/snippet}
                </Table>
            </div>
        </div>
    {/if}
</div>

<style>
    .flex-between { display: flex; align-items: center; justify-content: space-between; margin-bottom: 1rem; flex-wrap: wrap; gap: 1rem; }
    .header-actions { display: flex; align-items: center; gap: 1rem; flex-wrap: wrap; }
    .page-title { font-size: 1.5rem; font-weight: 700; }
    .page-subtitle { color: var(--text-muted); }
    .controls-bar {
        display: flex;
        align-items: center;
        justify-content: space-between;
        background: var(--bg-surface);
        border: 1px solid var(--border-color);
        padding: 0.5rem 1rem;
        border-radius: var(--radius-md);
        margin-bottom: 1.5rem;
        flex-wrap: wrap;
        gap: 1rem;
    }
    .statement-tag { font-size: 0.8125rem; color: var(--text-sub); }
    .zero-toggle {
        display: flex;
        align-items: center;
        gap: 0.5rem;
        font-size: 0.8125rem;
        color: var(--text-sub);
        cursor: pointer;
        user-select: none;
    }
    :global(.summary-row td) { background-color: var(--bg-surface-subtle); border-top: 2px solid var(--border-strong); }
</style>
