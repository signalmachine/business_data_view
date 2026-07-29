<script lang="ts">
    import { appState } from '$lib/stores.svelte';
    import { api } from '$lib/api';
    import type { AIDigestResponse } from '$lib/types';
    import Button from '$lib/components/Button.svelte';
    import Badge from '$lib/components/Badge.svelte';

    let loading = $state(false);
    let errorMessage = $state('');
    let digest = $state<AIDigestResponse | null>(null);

    async function generateDigest() {
        loading = true;
        errorMessage = '';

        try {
            const res = await api.generateAIDigest(appState.activeCompanyId);
            if (res && (res.digest || res.executive_summary)) {
                digest = res;
            } else {
                errorMessage = 'Received empty response from AI Digest Service.';
            }
        } catch (err: any) {
            errorMessage = err?.message || 'Failed to generate AI Audit Digest. Please verify backend API key configuration.';
        } finally {
            loading = false;
        }
    }
</script>

<div class="page-container">
    <div class="page-header flex-between">
        <div>
            <h1 class="page-title">AI Executive Audit Digest</h1>
            <p class="page-subtitle">Powered by Google ADK v2 (Vertex AI Gemini) for {appState.activeCompany?.company_name || 'Active Company'}</p>
        </div>
        <Button variant="primary" disabled={loading} onclick={generateDigest}>
            {loading ? 'Generating AI Analysis...' : '⚡ Generate Fresh AI Digest'}
        </Button>
    </div>

    {#if errorMessage}
        <div class="panel" style="padding: 1.5rem; text-align: center; border-color: var(--error-bg); margin-bottom: 1.25rem;">
            <Badge variant="error">Digest Generation Failed</Badge>
            <p style="margin-top: 0.5rem; color: var(--text-sub);">{errorMessage}</p>
        </div>
    {/if}

    {#if digest}
        <div class="panel">
            <div class="panel-header">
                <span class="panel-title">Executive Audit Digest</span>
                <Badge variant="info">Gemini ADK v2</Badge>
            </div>
            <div class="digest-summary" style="white-space: pre-wrap;">
                {digest.digest || digest.executive_summary}
            </div>
        </div>

        {#if digest.audit_risks || digest.liquidity_insights || digest.remediation_steps}
            <div class="grid-cols-3">
                <div class="panel">
                    <div class="panel-header">
                        <span class="panel-title">⚠️ Identified Audit Risks</span>
                    </div>
                    <ul class="digest-list">
                        {#each digest.audit_risks || [] as item}
                            <li>{item}</li>
                        {/each}
                    </ul>
                </div>

                <div class="panel">
                    <div class="panel-header">
                        <span class="panel-title">📊 Liquidity & Capital</span>
                    </div>
                    <ul class="digest-list">
                        {#each digest.liquidity_insights || [] as item}
                            <li>{item}</li>
                        {/each}
                    </ul>
                </div>

                <div class="panel">
                    <div class="panel-header">
                        <span class="panel-title">💡 Actionable Remediation</span>
                    </div>
                    <ul class="digest-list">
                        {#each digest.remediation_steps || [] as item}
                            <li>{item}</li>
                        {/each}
                    </ul>
                </div>
            </div>
        {/if}
    {:else}
        <div class="panel" style="padding: 2.5rem; text-align: center;">
            <h2 style="font-size: 1.125rem; font-weight: 600; margin-bottom: 0.5rem;">No AI Digest Generated Yet</h2>
            <p style="color: var(--text-muted); font-size: 0.875rem; margin-bottom: 1rem;">Click "Generate Fresh AI Digest" above to analyze your synced Tally books using Google ADK v2 & Vertex AI Gemini.</p>
        </div>
    {/if}
</div>

<style>
    .flex-between { display: flex; align-items: center; justify-content: space-between; margin-bottom: 1.5rem; }
    .page-title { font-size: 1.5rem; font-weight: 700; }
    .page-subtitle { color: var(--text-muted); }
    .digest-summary { font-size: 0.9375rem; line-height: 1.6; color: var(--text-sub); }
    .digest-list { padding-left: 1.25rem; display: flex; flex-direction: column; gap: 0.5rem; color: var(--text-sub); }
</style>
