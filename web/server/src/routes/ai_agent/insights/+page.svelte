<script lang="ts">
    import { appState } from '$lib/stores.svelte';
    import { api } from '$lib/api';
    import Badge from '$lib/components/Badge.svelte';

    let insightsText = $state<string | null>(null);
    let loading = $state(false);
    let error = $state<string | null>(null);

    function fetchInsights() {
        const companyId = appState.activeCompanyId;
        if (!companyId) return;

        loading = true;
        error = null;
        api.aiAgent.insights(companyId)
            .then(res => {
                if (res && res.insights) insightsText = res.insights;
            })
            .catch(err => {
                error = err instanceof Error ? err.message : 'Failed to fetch AI Insights';
            })
            .finally(() => {
                loading = false;
            });
    }

    $effect(() => {
        const companyId = appState.activeCompanyId;
        if (!companyId) return;
        fetchInsights();
    });
</script>

<div class="page-container">
    <div class="page-header">
        <div>
            <h1 class="page-title">AI Financial Risk Insights</h1>
            <p class="page-subtitle">Narrative accounting analysis and liquidity commentary for {appState.activeCompany?.company_name || 'Active Company'}</p>
        </div>
        <button type="button" class="btn-primary" onclick={fetchInsights} disabled={loading}>
            {loading ? 'Analyzing...' : 'Generate New Insights'}
        </button>
    </div>

    {#if error}
        <div class="panel error-panel">
            <strong>Error Loading Insights:</strong> {error}
        </div>
    {/if}

    {#if loading}
        <div class="panel loading-panel">
            <p>Evaluating P&L, Balance Sheet, and statutory balances...</p>
        </div>
    {:else if insightsText}
        <div class="panel insights-panel">
            <div class="panel-header">
                <span class="panel-title">Executive Financial Narrative</span>
                <Badge variant="info">AI Generated</Badge>
            </div>
            <div class="insights-content">
                <p style="white-space: pre-wrap; font-size: 0.95rem; line-height: 1.6;">{insightsText}</p>
            </div>
        </div>
    {:else}
        <div class="panel empty-panel">
            <Badge variant="neutral">No Insights Available</Badge>
            <p style="margin-top: 0.5rem;">Select an active company to run AI financial risk commentary.</p>
        </div>
    {/if}
</div>

<style>
    .page-header { display: flex; justify-content: space-between; align-items: flex-start; margin-bottom: 1.5rem; }
    .page-title { font-size: 1.5rem; font-weight: 700; }
    .page-subtitle { color: var(--text-muted); }
    .btn-primary { background: var(--primary); color: white; border: none; padding: 0.5rem 1rem; border-radius: var(--radius-md); font-weight: 600; cursor: pointer; }
    .btn-primary:disabled { opacity: 0.6; cursor: not-allowed; }
    .error-panel { background-color: rgba(239, 68, 68, 0.1); border: 1px solid var(--error); color: var(--error); padding: 1rem; margin-bottom: 1rem; border-radius: 0.5rem; }
    .loading-panel, .empty-panel, .insights-panel { padding: 1.5rem; }
</style>
