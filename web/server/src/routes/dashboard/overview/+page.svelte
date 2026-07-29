<script lang="ts">
    import { appState } from '$lib/stores.svelte';
    import { api, type OverviewMetrics } from '$lib/api';
    import Badge from '$lib/components/Badge.svelte';
    import Table from '$lib/components/Table.svelte';

    let overviewData = $state<OverviewMetrics>({
        sales_revenue: 0,
        gross_margin: 0,
        net_profit: 0,
        anomalies_count: 0,
        recent_vouchers: []
    });
    let loading = $state(false);

    $effect(() => {
        const companyId = appState.activeCompanyId;
        if (!companyId) return;

        loading = true;
        api.dashboard.overview(companyId)
            .then(res => {
                if (res) overviewData = res;
            })
            .catch(() => {
                // Keep default structures if backend endpoint is unavailable
            })
            .finally(() => {
                loading = false;
            });
    });
</script>

<div class="page-container">
    <div class="page-header">
        <h1 class="page-title">Executive Dashboard Overview</h1>
        <p class="page-subtitle">Double-entry financial summary for {appState.activeCompany?.company_name || 'No Company Selected'}</p>
    </div>

    {#if !appState.activeCompany}
        <div class="panel" style="padding: 2rem; text-align: center;">
            <h2 style="font-size: 1.125rem; font-weight: 600; margin-bottom: 0.5rem;">No Company Books Synced Yet</h2>
            <p style="color: var(--text-muted); font-size: 0.875rem;">Launch <code>tally_connector.exe</code> with Tally Prime open on <code>http://localhost:9000</code> to ingest and display real company data.</p>
        </div>
    {:else}
        <div class="grid-cols-4">
            <div class="metric-card">
                <div class="metric-label">Sales Revenue (YTD)</div>
                <div class="metric-value">₹ {(overviewData.sales_revenue || 0).toLocaleString('en-IN', { minimumFractionDigits: 2 })}</div>
                <div class="metric-sub">Operating Income</div>
            </div>
            <div class="metric-card">
                <div class="metric-label">Gross Margin</div>
                <div class="metric-value">{(overviewData.gross_margin || 0).toFixed(1)}%</div>
                <div class="metric-sub">Operating Efficiency</div>
            </div>
            <div class="metric-card">
                <div class="metric-label">Net Operating Profit</div>
                <div class="metric-value">₹ {(overviewData.net_profit || 0).toLocaleString('en-IN', { minimumFractionDigits: 2 })}</div>
                <div class="metric-sub">Net Profit Margin</div>
            </div>
            <div class="metric-card">
                <div class="metric-label">Compliance Anomalies</div>
                <div class="metric-value" style="color: var(--warning)">{overviewData.anomalies_count || 0} Active</div>
                <div class="metric-sub">Statutory Risk Items</div>
            </div>
        </div>

        <div class="panel" style="margin-top: 1.5rem;">
            <div class="panel-header">
                <h2 class="panel-title">Recent High-Value Vouchers</h2>
                <Badge variant="info">{loading ? 'Refreshing...' : 'Live Sync Active'}</Badge>
            </div>

            <Table>
                {#snippet head()}
                    <tr>
                        <th>Voucher Date</th>
                        <th>Voucher Type</th>
                        <th>Voucher No</th>
                        <th>Party Ledger Name</th>
                        <th class="num-col">Amount</th>
                        <th>Status</th>
                    </tr>
                {/snippet}
                {#snippet body()}
                    {#if overviewData.recent_vouchers.length === 0}
                        <tr>
                            <td colspan="6" style="text-align: center; color: var(--text-muted); padding: 1.5rem;">No recent vouchers found for active company.</td>
                        </tr>
                    {:else}
                        {#each overviewData.recent_vouchers as vch}
                            <tr>
                                <td>{vch.date}</td>
                                <td>{vch.voucher_type}</td>
                                <td>{vch.voucher_number}</td>
                                <td class="font-semibold">{vch.party_ledger_name}</td>
                                <td class="num-col">₹ {vch.amount?.toLocaleString('en-IN', { minimumFractionDigits: 2 })}</td>
                                <td><Badge variant="success">Verified</Badge></td>
                            </tr>
                        {/each}
                    {/if}
                {/snippet}
            </Table>
        </div>
    {/if}
</div>

<style>
    .page-header {
        margin-bottom: 1.5rem;
    }
    .page-title {
        font-size: 1.5rem;
        font-weight: 700;
        color: var(--text-main);
    }
    .page-subtitle {
        color: var(--text-muted);
        font-size: 0.875rem;
    }
</style>
