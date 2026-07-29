<script lang="ts">
    import { appState } from '$lib/stores.svelte';
    import { api } from '$lib/api';
    import type { AnomalyItem } from '$lib/types';
    import Badge from '$lib/components/Badge.svelte';
    import Button from '$lib/components/Button.svelte';

    let anomalies = $state<AnomalyItem[]>([]);
    let loading = $state(false);
    let error = $state<string | null>(null);

    $effect(() => {
        const companyId = appState.activeCompanyId;
        if (!companyId) return;

        loading = true;
        error = null;
        api.anomalies(companyId)
            .then(res => {
                if (res && Array.isArray(res.data)) {
                    anomalies = res.data;
                }
            })
            .catch(err => {
                error = err instanceof Error ? err.message : 'Failed to fetch anomaly feed';
            })
            .finally(() => {
                loading = false;
            });
    });
</script>

<div class="page-container">
    <div class="page-header">
        <h1 class="page-title">Statutory Tax & Compliance Anomaly Feed</h1>
        <p class="page-subtitle">Automated risk checks and statutory compliance audits for {appState.activeCompany?.company_name || 'Active Company'}</p>
    </div>

    {#if error}
        <div class="panel" style="background-color: rgba(239, 68, 68, 0.1); border: 1px solid var(--error); color: var(--error); padding: 1rem; margin-bottom: 1rem; border-radius: 0.5rem;">
            <strong>Error Loading Anomalies:</strong> {error}
        </div>
    {/if}

    {#if loading}
        <div class="panel" style="padding: 2rem; text-align: center; color: var(--text-muted);">
            <p>Scanning audit records and running compliance anomaly detection...</p>
        </div>
    {:else if anomalies.length === 0}
        <div class="panel" style="padding: 2rem; text-align: center; color: var(--text-muted);">
            <p>No statutory compliance anomalies detected for active company.</p>
        </div>
    {:else}
        <div class="feed-container">
            {#each anomalies as anomaly}
                <div class="panel anomaly-card border-severity-{(anomaly.severity || 'low').toLowerCase()}">
                    <div class="panel-header">
                        <div class="flex-align">
                            <span class="anomaly-id font-mono">{anomaly.id}</span>
                            <h2 class="panel-title">{anomaly.title}</h2>
                        </div>
                        <div class="flex-align">
                            <Badge variant={anomaly.severity === 'High' ? 'error' : anomaly.severity === 'Medium' ? 'warning' : 'neutral'}>
                                {anomaly.severity} Risk
                            </Badge>
                            <Badge variant="info">{anomaly.category}</Badge>
                        </div>
                    </div>

                    <p class="anomaly-desc">{anomaly.description}</p>

                    <div class="card-footer">
                        <span class="affected-label">Affected: <strong class="font-mono">{anomaly.affected_record || 'General Ledger'}</strong></span>
                        {#if anomaly.amount}
                            <span class="amount-label font-mono">Exposure: ₹ {anomaly.amount.toLocaleString('en-IN', { minimumFractionDigits: 2 })}</span>
                        {/if}
                        <Button variant="outline" size="sm">Inspect Ledger</Button>
                    </div>
                </div>
            {/each}
        </div>
    {/if}
</div>

<style>
    .page-header { margin-bottom: 1.5rem; }
    .page-title { font-size: 1.5rem; font-weight: 700; }
    .page-subtitle { color: var(--text-muted); }
    .feed-container { display: flex; flex-direction: column; gap: 1rem; }
    .anomaly-card { margin-bottom: 0; transition: transform var(--transition-fast); }
    .anomaly-card:hover { transform: translateY(-1px); }
    .border-severity-high { border-left: 4px solid var(--error); }
    .border-severity-medium { border-left: 4px solid var(--warning); }
    .border-severity-low { border-left: 4px solid var(--info); }
    .flex-align { display: flex; align-items: center; gap: 0.75rem; }
    .anomaly-id { font-size: 0.75rem; color: var(--text-muted); background: var(--bg-surface-hover); padding: 0.125rem 0.375rem; border-radius: 0.25rem; }
    .anomaly-desc { color: var(--text-sub); margin-bottom: 1rem; }
    .card-footer { display: flex; align-items: center; justify-content: space-between; border-top: 1px solid var(--border-color); padding-top: 0.75rem; font-size: 0.8125rem; }
    .affected-label { color: var(--text-muted); }
    .amount-label { font-weight: 600; color: var(--text-main); }
</style>
