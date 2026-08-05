<script lang="ts">
    import { appState } from '$lib/stores.svelte';
    import { api } from '$lib/api';
    import type { CashBankBookEntry } from '$lib/types';
    import Badge from '$lib/components/Badge.svelte';
    import Table from '$lib/components/Table.svelte';

    let entries = $state<CashBankBookEntry[]>([]);
    let loading = $state(false);
    let error = $state<string | null>(null);

    $effect(() => {
        const companyId = appState.activeCompanyId;
        if (!companyId) return;

        loading = true;
        error = null;
        api.reports.cashBankBooks(companyId)
            .then(res => {
                if (res && res.data) entries = res.data;
            })
            .catch(err => {
                error = err instanceof Error ? err.message : 'Failed to load Cash & Bank Book transactions';
            })
            .finally(() => {
                loading = false;
            });
    });
</script>

<div class="page-container">
    <div class="page-header">
        <div>
            <h1 class="page-title">Cash & Bank Books</h1>
            <p class="page-subtitle">Liquidity and bank ledger transactions for {appState.activeCompany?.company_name || 'Active Company'}</p>
        </div>
        <Badge variant="success">{entries.length} Transactions</Badge>
    </div>

    {#if error}
        <div class="panel error-panel">
            <strong>Error Loading Cash/Bank Books:</strong> {error}
        </div>
    {/if}

    {#if loading}
        <div class="panel loading-panel">
            <p>Filtering bank and cash-in-hand transactions...</p>
        </div>
    {:else if entries.length > 0}
        <div class="panel">
            <Table>
                {#snippet head()}
                    <tr>
                        <th>Date</th>
                        <th>Bank / Cash Ledger</th>
                        <th>Voucher #</th>
                        <th>Type</th>
                        <th class="num-col">Cash Flow Amount (₹)</th>
                        <th>Line Narration</th>
                    </tr>
                {/snippet}
                {#snippet body()}
                    {#each entries as item}
                        <tr>
                            <td>{item.date}</td>
                            <td class="font-semibold">{item.bank_cash_ledger}</td>
                            <td class="font-mono">{item.voucher_number}</td>
                            <td><Badge variant="neutral">{item.voucher_type}</Badge></td>
                            <td class="num-col font-mono {Number(item.cash_flow_amount) >= 0 ? 'text-success' : 'text-error'}">
                                ₹ {item.cash_flow_amount}
                            </td>
                            <td class="text-muted">{item.line_narration || '-'}</td>
                        </tr>
                    {/each}
                {/snippet}
            </Table>
        </div>
    {:else}
        <div class="panel empty-panel">
            <Badge variant="neutral">No Cash/Bank Data</Badge>
            <p>No transactions affecting Bank Accounts or Cash-in-Hand found.</p>
        </div>
    {/if}
</div>

<style>
    .page-header { display: flex; justify-content: space-between; align-items: flex-start; margin-bottom: 1.5rem; }
    .page-title { font-size: 1.5rem; font-weight: 700; }
    .page-subtitle { color: var(--text-muted); }
    .error-panel { background-color: rgba(239, 68, 68, 0.1); border: 1px solid var(--error); color: var(--error); padding: 1rem; margin-bottom: 1rem; border-radius: 0.5rem; }
    .loading-panel, .empty-panel { padding: 2rem; text-align: center; color: var(--text-muted); }
    .text-success { color: var(--success, #10b981); }
    .text-error { color: var(--error, #ef4444); }
</style>
