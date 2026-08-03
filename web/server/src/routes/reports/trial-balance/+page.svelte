<script lang="ts">
    import { appState } from '$lib/stores.svelte';
    import { api } from '$lib/api';
    import type { TrialBalanceNode } from '$lib/types';
    import Badge from '$lib/components/Badge.svelte';
    import Table from '$lib/components/Table.svelte';
    import ExportToolbar from '$lib/components/ExportToolbar.svelte';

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

    function exportCSV() {
        if (nodes.length === 0) return;
        const companyName = appState.activeCompany?.company_name || 'export';
        const dateStr = new Date().toISOString().slice(0, 10);
        const filename = `trial_balance_${companyName.toLowerCase().replace(/[^a-z0-9]/g, '_')}_${dateStr}.csv`;

        const headers = ['Group / Ledger Name', 'Classification', 'Total Debit (Dr) (₹)', 'Total Credit (Cr) (₹)', 'Closing Balance (₹)'];
        const rows = nodes.map(node => [
            `"${(node.name || '').replace(/"/g, '""')}"`,
            `"${node.is_ledger ? 'Ledger' : 'Group'}"`,
            `"${node.debit_total ? node.debit_total.toFixed(2) : '0.00'}"`,
            `"${node.credit_total ? node.credit_total.toFixed(2) : '0.00'}"`,
            `"${node.closing_balance ? node.closing_balance.toFixed(2) : '0.00'} ${node.closing_type || ''}"`
        ].join(','));

        const summaryRow = [
            '"TOTAL STATEMENT BALANCE"',
            '""',
            `"${totalDebit.toFixed(2)}"`,
            `"${totalCredit.toFixed(2)}"`,
            `"${Math.abs(netDifference).toFixed(2)}"`
        ].join(',');

        const csvContent = [headers.map(h => `"${h}"`).join(','), ...rows, summaryRow].join('\n');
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
        if (nodes.length === 0) return;
        const companyName = appState.activeCompany?.company_name || 'export';
        const dateStr = new Date().toISOString().slice(0, 10);
        const filename = `trial_balance_${companyName.toLowerCase().replace(/[^a-z0-9]/g, '_')}_${dateStr}.xls`;

        let html = `<html xmlns:o="urn:schemas-microsoft-com:office:office" xmlns:x="urn:schemas-microsoft-com:office:excel" xmlns="http://www.w3.org/TR/REC-html40">
        <head><meta charset="utf-8"/></head>
        <body>
        <h2>Trial Balance Statement - ${companyName}</h2>
        <table border="1">
            <thead>
                <tr style="background-color: #f8fafc;">
                    <th>Group / Ledger Name</th>
                    <th>Classification</th>
                    <th>Total Debit (Dr) (₹)</th>
                    <th>Total Credit (Cr) (₹)</th>
                    <th>Closing Balance</th>
                </tr>
            </thead>
            <tbody>
                ${nodes.map(node => `
                    <tr ${!node.is_ledger ? 'style="font-weight: bold; background-color: #f1f5f9;"' : ''}>
                        <td>${node.name}</td>
                        <td>${node.is_ledger ? 'Ledger' : 'Group'}</td>
                        <td style="text-align: right;">${node.debit_total ? node.debit_total.toFixed(2) : '-'}</td>
                        <td style="text-align: right;">${node.credit_total ? node.credit_total.toFixed(2) : '-'}</td>
                        <td style="text-align: right;">${node.closing_balance ? node.closing_balance.toFixed(2) : '0.00'} ${node.closing_type || ''}</td>
                    </tr>
                `).join('')}
                <tr style="font-weight: bold; background-color: #e2e8f0;">
                    <td colspan="2">TOTAL STATEMENT BALANCE</td>
                    <td style="text-align: right;">${totalDebit.toFixed(2)}</td>
                    <td style="text-align: right;">${totalCredit.toFixed(2)}</td>
                    <td style="text-align: right;">${Math.abs(netDifference).toFixed(2)}</td>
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
            <h1 class="page-title">Trial Balance Statement</h1>
            <p class="page-subtitle">Hierarchical ledger tree-table for {appState.activeCompany?.company_name || 'Active Company'}</p>
        </div>
        <div class="header-actions">
            <ExportToolbar
                onExportCSV={exportCSV}
                onExportExcel={exportExcel}
                disabled={loading || nodes.length === 0}
            />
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
                {#each nodes as node (node.id || node.name)}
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
    .flex-between { display: flex; align-items: center; justify-content: space-between; margin-bottom: 1.5rem; flex-wrap: wrap; gap: 1rem; }
    .header-actions { display: flex; align-items: center; gap: 1rem; flex-wrap: wrap; }
    .page-title { font-size: 1.5rem; font-weight: 700; }
    .page-subtitle { color: var(--text-muted); }
    .type-pill { font-size: 0.6875rem; color: var(--text-muted); background: var(--bg-surface-hover); padding: 0.125rem 0.375rem; border-radius: 0.25rem; }
    :global(.row-group) { background-color: rgba(79, 70, 229, 0.03); }
    :global(.summary-row td) { background-color: var(--bg-surface-subtle); border-top: 2px solid var(--border-strong); font-size: 0.875rem; }
</style>
