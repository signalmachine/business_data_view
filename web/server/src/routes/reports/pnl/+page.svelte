<script lang="ts">
    import { appState } from '$lib/stores.svelte';
    import { api } from '$lib/api';
    import type { PnLReport, PnLSection } from '$lib/types';
    import Table from '$lib/components/Table.svelte';
    import Badge from '$lib/components/Badge.svelte';
    import ExportToolbar from '$lib/components/ExportToolbar.svelte';
    import PeriodPicker from '$lib/components/PeriodPicker.svelte';

    let pnlData = $state<PnLReport | null>(null);
    let loading = $state(false);
    let errorMessage = $state('');
    let viewMode = $state<'group' | 'ledger'>('group');
    let hideZeroBalances = $state<boolean>(false);

    interface DisplayItem {
        name: string;
        parentGroup?: string;
        amount: number | string;
        isGroup: boolean;
    }

    function processSectionItems(section: PnLSection | undefined, mode: 'group' | 'ledger'): DisplayItem[] {
        if (!section || !section.items || section.items.length === 0) return [];

        let result: DisplayItem[] = [];

        if (mode === 'ledger') {
            result = section.items.map(item => ({
                name: item.name,
                parentGroup: item.parent_group,
                amount: item.amount,
                isGroup: false
            }));
        } else {
            const groupMap = new Map<string, number>();
            const groupOrder: string[] = [];

            for (const item of section.items) {
                const groupName = item.parent_group?.trim() || 'General';
                const amt = Number(item.amount || 0);
                if (!groupMap.has(groupName)) {
                    groupMap.set(groupName, 0);
                    groupOrder.push(groupName);
                }
                groupMap.set(groupName, (groupMap.get(groupName) || 0) + amt);
            }

            result = groupOrder.map(groupName => ({
                name: groupName,
                amount: groupMap.get(groupName) || 0,
                isGroup: true
            }));
        }

        if (hideZeroBalances) {
            result = result.filter(item => Math.abs(Number(item.amount || 0)) > 0.001);
        }

        return result;
    }

    let salesRevenueItems = $derived(processSectionItems(pnlData?.sales_revenue, viewMode));
    let cogsItems = $derived(processSectionItems(pnlData?.cost_of_goods_sold, viewMode));
    let indirectExpenseItems = $derived(processSectionItems(pnlData?.indirect_expenses, viewMode));

    function loadData() {
        const companyId = appState.activeCompanyId;
        if (!companyId) return;

        loading = true;
        errorMessage = '';

        api.reports.pnl(companyId, appState.fromDate, appState.toDate)
            .then(res => {
                if (res) pnlData = res;
            })
            .catch(err => {
                errorMessage = `Failed to load P&L Statement: ${err.message}`;
            })
            .finally(() => {
                loading = false;
            });
    }

    $effect(() => {
        const companyId = appState.activeCompanyId;
        const _from = appState.fromDate;
        const _to = appState.toDate;
        if (!companyId) return;
        loadData();
    });

    function formatNum(val: number | string | undefined): string {
        const num = Number(val || 0);
        if (isNaN(num) || num === 0) return '0.00';
        return num.toLocaleString('en-IN', { minimumFractionDigits: 2, maximumFractionDigits: 2 });
    }

    function exportCSV() {
        if (!pnlData) return;
        const companyName = appState.activeCompany?.company_name || 'export';
        const dateStr = new Date().toISOString().slice(0, 10);
        const filename = `profit_and_loss_${companyName.toLowerCase().replace(/[^a-z0-9]/g, '_')}_${dateStr}.csv`;

        const rows: string[] = [
            '"Particulars","Sub-Total (₹)","Total Amount (₹)"',
            '"INCOME / REVENUE FROM OPERATIONS","",""'
        ];

        salesRevenueItems.forEach(item => {
            const label = item.isGroup ? item.name : `${item.name}${item.parentGroup ? ` (${item.parentGroup})` : ''}`;
            rows.push(`"${label.replace(/"/g, '""')}","${formatNum(item.amount)}",""`);
        });
        rows.push(`"Gross Operating Revenue","","${formatNum(pnlData.sales_revenue?.total)}"`);

        rows.push('"COST OF GOODS SOLD & DIRECT EXPENSES","",""');
        cogsItems.forEach(item => {
            const label = item.isGroup ? item.name : `${item.name}${item.parentGroup ? ` (${item.parentGroup})` : ''}`;
            rows.push(`"${label.replace(/"/g, '""')}","${formatNum(item.amount)}",""`);
        });
        rows.push(`"Total Direct Costs","","${formatNum(pnlData.cost_of_goods_sold?.total)}"`);

        rows.push(`"GROSS PROFIT MARGIN","","${formatNum(pnlData.gross_profit)}"`);

        rows.push('"INDIRECT OPERATING EXPENSES","",""');
        indirectExpenseItems.forEach(item => {
            const label = item.isGroup ? item.name : `${item.name}${item.parentGroup ? ` (${item.parentGroup})` : ''}`;
            rows.push(`"${label.replace(/"/g, '""')}","${formatNum(item.amount)}",""`);
        });
        rows.push(`"Total Operating Overhead","","${formatNum(pnlData.indirect_expenses?.total)}"`);

        rows.push(`"NET OPERATING PROFIT BEFORE TAX","","${formatNum(pnlData.net_profit)}"`);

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
                ${salesRevenueItems.map(item => `
                    <tr>
                        <td style="padding-left: 20px;">${item.name}${!item.isGroup && item.parentGroup ? ` (${item.parentGroup})` : ''}</td>
                        <td style="text-align: right;">${formatNum(item.amount)}</td>
                        <td></td>
                    </tr>
                `).join('')}
                <tr style="font-weight: bold;">
                    <td>Gross Operating Revenue</td>
                    <td></td>
                    <td style="text-align: right;">${formatNum(pnlData.sales_revenue?.total)}</td>
                </tr>

                <tr style="font-weight: bold; background-color: #f1f5f9;">
                    <td>COST OF GOODS SOLD & DIRECT EXPENSES</td>
                    <td></td>
                    <td></td>
                </tr>
                ${cogsItems.map(item => `
                    <tr>
                        <td style="padding-left: 20px;">${item.name}${!item.isGroup && item.parentGroup ? ` (${item.parentGroup})` : ''}</td>
                        <td style="text-align: right;">${formatNum(item.amount)}</td>
                        <td></td>
                    </tr>
                `).join('')}
                <tr style="font-weight: bold;">
                    <td>Total Direct Costs</td>
                    <td></td>
                    <td style="text-align: right;">${formatNum(pnlData.cost_of_goods_sold?.total)}</td>
                </tr>

                <tr style="font-weight: bold; background-color: #e0e7ff;">
                    <td>GROSS PROFIT MARGIN</td>
                    <td></td>
                    <td style="text-align: right;">${formatNum(pnlData.gross_profit)}</td>
                </tr>

                <tr style="font-weight: bold; background-color: #f1f5f9;">
                    <td>INDIRECT OPERATING EXPENSES</td>
                    <td></td>
                    <td></td>
                </tr>
                ${indirectExpenseItems.map(item => `
                    <tr>
                        <td style="padding-left: 20px;">${item.name}${!item.isGroup && item.parentGroup ? ` (${item.parentGroup})` : ''}</td>
                        <td style="text-align: right;">${formatNum(item.amount)}</td>
                        <td></td>
                    </tr>
                `).join('')}
                <tr style="font-weight: bold;">
                    <td>Total Operating Overhead</td>
                    <td></td>
                    <td style="text-align: right;">${formatNum(pnlData.indirect_expenses?.total)}</td>
                </tr>

                <tr style="font-weight: bold; background-color: #d1fae5;">
                    <td>NET OPERATING PROFIT BEFORE TAX</td>
                    <td></td>
                    <td style="text-align: right;">${formatNum(pnlData.net_profit)}</td>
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
            <PeriodPicker onChange={loadData} />
            <ExportToolbar
                onExportCSV={exportCSV}
                onExportExcel={exportExcel}
                disabled={loading || !pnlData}
            />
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
                        <td class="num-col text-muted">-</td>
                        <td class="num-col text-muted">-</td>
                    </tr>
                    {#each salesRevenueItems as item (item.name)}
                        <tr>
                            <td style="padding-left: 2rem;">
                                <span class={item.isGroup ? 'font-semibold' : ''}>{item.name}</span>
                                {#if !item.isGroup && item.parentGroup}
                                    <span class="type-pill" style="margin-left: 0.5rem;">{item.parentGroup}</span>
                                {/if}
                            </td>
                            <td class="num-col">{formatNum(item.amount)}</td>
                            <td class="num-col text-muted">-</td>
                        </tr>
                    {:else}
                        <tr>
                            <td style="padding-left: 2rem; color: var(--text-muted); font-style: italic;">No revenue records found</td>
                            <td class="num-col text-muted">0.00</td>
                            <td class="num-col text-muted">-</td>
                        </tr>
                    {/each}
                    <tr class="subtotal-row">
                        <td class="font-semibold">Gross Operating Revenue</td>
                        <td class="num-col text-muted">-</td>
                        <td class="num-col font-semibold">{formatNum(pnlData?.sales_revenue?.total)}</td>
                    </tr>

                    <!-- COGS -->
                    <tr class="header-row">
                        <td class="font-semibold">COST OF GOODS SOLD & DIRECT EXPENSES</td>
                        <td class="num-col text-muted">-</td>
                        <td class="num-col text-muted">-</td>
                    </tr>
                    {#each cogsItems as item (item.name)}
                        <tr>
                            <td style="padding-left: 2rem;">
                                <span class={item.isGroup ? 'font-semibold' : ''}>{item.name}</span>
                                {#if !item.isGroup && item.parentGroup}
                                    <span class="type-pill" style="margin-left: 0.5rem;">{item.parentGroup}</span>
                                {/if}
                            </td>
                            <td class="num-col">{formatNum(item.amount)}</td>
                            <td class="num-col text-muted">-</td>
                        </tr>
                    {:else}
                        <tr>
                            <td style="padding-left: 2rem; color: var(--text-muted); font-style: italic;">No direct cost records found</td>
                            <td class="num-col text-muted">0.00</td>
                            <td class="num-col text-muted">-</td>
                        </tr>
                    {/each}
                    <tr class="subtotal-row">
                        <td class="font-semibold">Total Direct Costs</td>
                        <td class="num-col text-muted">-</td>
                        <td class="num-col font-semibold">{formatNum(pnlData?.cost_of_goods_sold?.total)}</td>
                    </tr>

                    <!-- Gross Profit -->
                    <tr class="highlight-row">
                        <td class="font-semibold">GROSS PROFIT MARGIN</td>
                        <td class="num-col text-muted">-</td>
                        <td class="num-col font-semibold" style="color: var(--primary);">{formatNum(pnlData?.gross_profit)}</td>
                    </tr>

                    <!-- Indirect Expenses -->
                    <tr class="header-row">
                        <td class="font-semibold">INDIRECT OPERATING EXPENSES</td>
                        <td class="num-col text-muted">-</td>
                        <td class="num-col text-muted">-</td>
                    </tr>
                    {#each indirectExpenseItems as item (item.name)}
                        <tr>
                            <td style="padding-left: 2rem;">
                                <span class={item.isGroup ? 'font-semibold' : ''}>{item.name}</span>
                                {#if !item.isGroup && item.parentGroup}
                                    <span class="type-pill" style="margin-left: 0.5rem;">{item.parentGroup}</span>
                                {/if}
                            </td>
                            <td class="num-col">{formatNum(item.amount)}</td>
                            <td class="num-col text-muted">-</td>
                        </tr>
                    {:else}
                        <tr>
                            <td style="padding-left: 2rem; color: var(--text-muted); font-style: italic;">No indirect expense records found</td>
                            <td class="num-col text-muted">0.00</td>
                            <td class="num-col text-muted">-</td>
                        </tr>
                    {/each}
                    <tr class="subtotal-row">
                        <td class="font-semibold">Total Operating Overhead</td>
                        <td class="num-col text-muted">-</td>
                        <td class="num-col font-semibold">{formatNum(pnlData?.indirect_expenses?.total)}</td>
                    </tr>

                    <!-- Net Profit -->
                    <tr class="highlight-row">
                        <td class="font-semibold">NET OPERATING PROFIT BEFORE TAX</td>
                        <td class="num-col text-muted">-</td>
                        <td class="num-col font-semibold" style="color: var(--success);">{formatNum(pnlData?.net_profit)}</td>
                    </tr>
                {/snippet}
            </Table>
        </div>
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
    :global(.header-row td) { background-color: var(--bg-surface-subtle); letter-spacing: 0.04em; }
    :global(.subtotal-row td) { border-top: 1px dashed var(--border-color); }
    :global(.highlight-row td) { background-color: rgba(79, 70, 229, 0.04); font-size: 0.9375rem; border-top: 2px solid var(--border-strong); }
</style>
