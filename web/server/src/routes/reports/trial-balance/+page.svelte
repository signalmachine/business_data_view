<script lang="ts">
    import { appState } from '$lib/stores.svelte';
    import { api } from '$lib/api';
    import type { TrialBalanceNode } from '$lib/types';
    import Badge from '$lib/components/Badge.svelte';
    import Table from '$lib/components/Table.svelte';
    import ExportToolbar from '$lib/components/ExportToolbar.svelte';
    import PeriodPicker from '$lib/components/PeriodPicker.svelte';

    let rawNodes = $state<TrialBalanceNode[]>([]);
    let loading = $state(false);
    let errorMessage = $state('');

    let viewMode = $state<'group' | 'ledger'>('group');
    let hideZeroBalances = $state<boolean>(true);

    function getClosingBalances(node: TrialBalanceNode) {
        const closingNum = Math.abs(Number(node.closing_balance || 0));
        if (closingNum === 0) {
            return { dr: 0, cr: 0, isDr: false, isCr: false };
        }

        let isCr = node.closing_type === 'Cr';
        if (!node.closing_type) {
            const crVal = Number(node.closing_credit || 0);
            const drVal = Number(node.closing_debit || 0);
            if (crVal > 0 && drVal === 0) isCr = true;
        }

        if (isCr) {
            return { dr: 0, cr: closingNum, isDr: false, isCr: true };
        } else {
            return { dr: closingNum, cr: 0, isDr: true, isCr: false };
        }
    }

    function loadData() {
        const companyId = appState.activeCompanyId;
        if (!companyId) return;

        loading = true;
        errorMessage = '';

        api.reports.trialBalance(companyId)
            .then(res => {
                if (res && Array.isArray(res.nodes)) {
                    rawNodes = res.nodes;
                }
            })
            .catch(err => {
                errorMessage = `Failed to load trial balance statement: ${err.message}`;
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

    let flatLedgers = $derived.by(() => {
        const list: TrialBalanceNode[] = [];
        function extract(nodes: TrialBalanceNode[]) {
            for (const n of nodes) {
                if (n.is_ledger) {
                    list.push(n);
                }
                if (n.children && n.children.length > 0) {
                    extract(n.children);
                }
            }
        }
        extract(rawNodes);
        return list;
    });

    let displayNodes = $derived.by(() => {
        let base = viewMode === 'ledger' ? flatLedgers : rawNodes;

        if (hideZeroBalances) {
            base = base.filter(node => {
                const { dr, cr } = getClosingBalances(node);
                return dr > 0.001 || cr > 0.001;
            });
        }
        return base;
    });

    let totalClosingDebit = $derived.by(() => {
        return flatLedgers.reduce((sum, node) => {
            const { dr } = getClosingBalances(node);
            return sum + dr;
        }, 0);
    });

    let totalClosingCredit = $derived.by(() => {
        return flatLedgers.reduce((sum, node) => {
            const { cr } = getClosingBalances(node);
            return sum + cr;
        }, 0);
    });

    let netDifference = $derived(totalClosingDebit - totalClosingCredit);

    function formatNum(val: number | string | undefined): string {
        const num = Number(val || 0);
        if (isNaN(num) || num === 0) return '0.00';
        return num.toLocaleString('en-IN', { minimumFractionDigits: 2, maximumFractionDigits: 2 });
    }

    function exportCSV() {
        if (displayNodes.length === 0) return;
        const companyName = appState.activeCompany?.company_name || 'export';
        const dateStr = new Date().toISOString().slice(0, 10);
        const filename = `trial_balance_${companyName.toLowerCase().replace(/[^a-z0-9]/g, '_')}_${dateStr}.csv`;

        const headers = [
            'Group / Ledger Name',
            'Classification',
            'Closing Balance - Debit (Dr) (₹)',
            'Closing Balance - Credit (Cr) (₹)'
        ];

        const rows = displayNodes.map(node => {
            const { dr, cr } = getClosingBalances(node);
            const closeDr = dr > 0 ? formatNum(dr) : '0.00';
            const closeCr = cr > 0 ? formatNum(cr) : '0.00';

            return [
                `"${(node.name || '').replace(/"/g, '""')}"`,
                `"${node.is_ledger ? 'Ledger' : 'Group'}"`,
                `"${closeDr}"`,
                `"${closeCr}"`
            ].join(',');
        });

        const summaryRow = [
            '"TOTAL STATEMENT BALANCE"',
            '""',
            `"${formatNum(totalClosingDebit)}"`,
            `"${formatNum(totalClosingCredit)}"`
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
        if (displayNodes.length === 0) return;
        const companyName = appState.activeCompany?.company_name || 'export';
        const dateStr = new Date().toISOString().slice(0, 10);
        const filename = `trial_balance_${companyName.toLowerCase().replace(/[^a-z0-9]/g, '_')}_${dateStr}.xls`;

        let html = `<html xmlns:o="urn:schemas-microsoft-com:office:office" xmlns:x="urn:schemas-microsoft-com:office:excel" xmlns="http://www.w3.org/TR/REC-html40">
        <head><meta charset="utf-8"/></head>
        <body>
        <h2>Trial Balance Statement - ${companyName} (${appState.selectedPeriod})</h2>
        <table border="1">
            <thead>
                <tr style="background-color: #f8fafc;">
                    <th>Group / Ledger Name</th>
                    <th>Classification</th>
                    <th>Closing Balance - Debit (Dr) (₹)</th>
                    <th>Closing Balance - Credit (Cr) (₹)</th>
                </tr>
            </thead>
            <tbody>
                ${displayNodes.map(node => {
                    const { dr, cr } = getClosingBalances(node);
                    const closeDr = dr > 0 ? formatNum(dr) : '0.00';
                    const closeCr = cr > 0 ? formatNum(cr) : '0.00';
                    return `
                        <tr ${!node.is_ledger ? 'style="font-weight: bold; background-color: #f1f5f9;"' : ''}>
                            <td>${node.name}</td>
                            <td>${node.is_ledger ? 'Ledger' : 'Group'}</td>
                            <td style="text-align: right;">${closeDr}</td>
                            <td style="text-align: right;">${closeCr}</td>
                        </tr>
                    `;
                }).join('')}
                <tr style="font-weight: bold; background-color: #e2e8f0;">
                    <td colspan="2">TOTAL STATEMENT BALANCE</td>
                    <td style="text-align: right;">${formatNum(totalClosingDebit)}</td>
                    <td style="text-align: right;">${formatNum(totalClosingCredit)}</td>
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
            <p class="page-subtitle">Ledger statement balances for {appState.activeCompany?.company_name || 'Active Company'}</p>
        </div>
        <div class="header-actions">
            <PeriodPicker onChange={loadData} />
            <ExportToolbar
                onExportCSV={exportCSV}
                onExportExcel={exportExcel}
                disabled={loading || displayNodes.length === 0}
            />
            {#if netDifference === 0}
                <Badge variant="success">✓ Net Balanced: 0.00</Badge>
            {:else}
                <Badge variant="error">⚠ Imbalance: {formatNum(Math.abs(netDifference))}</Badge>
            {/if}
        </div>
    </div>

    <!-- Controls Bar -->
    <div class="controls-bar">
        <div class="view-mode-toggle">
            <button
                type="button"
                class="toggle-btn {viewMode === 'group' ? 'active' : ''}"
                onclick={() => viewMode = 'group'}
            >
                Group View
            </button>
            <button
                type="button"
                class="toggle-btn {viewMode === 'ledger' ? 'active' : ''}"
                onclick={() => viewMode = 'ledger'}
            >
                Individual Ledger View
            </button>
        </div>

        <label class="zero-toggle">
            <input type="checkbox" bind:checked={hideZeroBalances} />
            <span>Hide Zero Balances</span>
        </label>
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
                    <th class="num-col">Closing Balance - Debit (Dr) (₹)</th>
                    <th class="num-col">Closing Balance - Credit (Cr) (₹)</th>
                </tr>
            {/snippet}
            {#snippet body()}
                {#each displayNodes as node (node.id || node.name)}
                    {@const { dr, cr } = getClosingBalances(node)}
                    {@const closeDr = dr > 0 ? formatNum(dr) : '-'}
                    {@const closeCr = cr > 0 ? formatNum(cr) : '-'}
                    <tr class={!node.is_ledger ? 'row-group' : ''}>
                        <td class={!node.is_ledger ? 'font-semibold' : ''}>{node.name}</td>
                        <td><span class="type-pill">{node.is_ledger ? 'Ledger' : 'Group'}</span></td>
                        <td class="num-col font-semibold">{closeDr}</td>
                        <td class="num-col font-semibold">{closeCr}</td>
                    </tr>
                {/each}
                <tr class="summary-row">
                    <td colspan="2" class="font-semibold">TOTAL STATEMENT BALANCE</td>
                    <td class="num-col font-semibold">{formatNum(totalClosingDebit)}</td>
                    <td class="num-col font-semibold">{formatNum(totalClosingCredit)}</td>
                </tr>
            {/snippet}
        </Table>
    {/if}
</div>

<style>
    .flex-between { display: flex; align-items: center; justify-content: space-between; margin-bottom: 1rem; flex-wrap: wrap; gap: 1rem; }
    .header-actions { display: flex; align-items: center; gap: 1rem; flex-wrap: wrap; }
    .page-title { font-size: 1.5rem; font-weight: 700; }
    .page-subtitle { color: var(--text-muted); }
    .type-pill { font-size: 0.6875rem; color: var(--text-muted); background: var(--bg-surface-hover); padding: 0.125rem 0.375rem; border-radius: 0.25rem; }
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
    .view-mode-toggle {
        display: flex;
        background: var(--bg-surface-hover);
        border-radius: var(--radius-md);
        padding: 0.125rem;
    }
    .toggle-btn {
        padding: 0.35rem 0.75rem;
        font-size: 0.8125rem;
        font-weight: 500;
        border: none;
        background: transparent;
        color: var(--text-sub);
        cursor: pointer;
        border-radius: var(--radius-sm);
        transition: all 150ms;
    }
    .toggle-btn.active {
        background: var(--bg-surface);
        color: var(--primary);
        font-weight: 600;
        box-shadow: var(--shadow-sm);
    }
    .zero-toggle {
        display: flex;
        align-items: center;
        gap: 0.5rem;
        font-size: 0.8125rem;
        color: var(--text-sub);
        cursor: pointer;
        user-select: none;
    }
    :global(.row-group) { background-color: rgba(79, 70, 229, 0.03); }
    :global(.summary-row td) { background-color: var(--bg-surface-subtle); border-top: 2px solid var(--border-strong); font-size: 0.875rem; }
</style>
