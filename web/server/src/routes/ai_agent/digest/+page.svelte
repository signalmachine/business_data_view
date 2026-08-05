<script lang="ts">
    import { appState } from '$lib/stores.svelte';
    import { api } from '$lib/api';
    import type { AIDigestResponse } from '$lib/types';
    import Badge from '$lib/components/Badge.svelte';

    let digestResult = $state<AIDigestResponse | null>(null);
    let loading = $state(false);
    let error = $state<string | null>(null);

    function generateDigest() {
        const companyId = appState.activeCompanyId;
        if (!companyId) return;

        loading = true;
        error = null;
        api.aiAgent.digest(companyId)
            .then(res => {
                if (res) digestResult = res;
            })
            .catch(err => {
                error = err instanceof Error ? err.message : 'AI Digest generation failed';
            })
            .finally(() => {
                loading = false;
            });
    }

    $effect(() => {
        const companyId = appState.activeCompanyId;
        if (!companyId) return;
        generateDigest();
    });
</script>

<div class="page-container">
    <div class="page-header">
        <div>
            <h1 class="page-title">AI Executive Digest</h1>
            <p class="page-subtitle">Automated Vertex AI / OpenAI compliance summary for {appState.activeCompany?.company_name || 'Active Company'}</p>
        </div>
        <button type="button" class="btn-primary" onclick={generateDigest} disabled={loading}>
            {loading ? 'Generating...' : 'Refresh AI Digest'}
        </button>
    </div>

    {#if error}
        <div class="panel error-panel">
            <Badge variant="warning">AI Service Status</Badge>
            <p style="margin-top: 0.5rem;">{error}</p>
        </div>
    {/if}

    {#if loading}
        <div class="panel loading-panel">
            <p>Analyzing compliance anomalies and building executive summary...</p>
        </div>
    {:else if digestResult?.digest}
        <div class="panel digest-panel">
            <div class="panel-header">
                <span class="panel-title">Executive Auditor Digest</span>
                <Badge variant="success">AI Verified</Badge>
            </div>
            <div class="markdown-body">
                <p style="white-space: pre-wrap; font-family: var(--font-sans);">{digestResult.digest}</p>
            </div>
        </div>
    {:else}
        <div class="panel empty-panel">
            <Badge variant="neutral">AI Standby</Badge>
            <p style="margin-top: 0.5rem;">Click "Refresh AI Digest" to generate an executive compliance narrative.</p>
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
    .loading-panel, .empty-panel, .digest-panel { padding: 1.5rem; }
</style>
