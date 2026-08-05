<script lang="ts">
    import { base } from '$app/paths';
    import { appState } from '$lib/stores.svelte';
    import Badge from '$lib/components/Badge.svelte';

    const companyName = $derived(appState.activeCompany?.company_name || 'Active Company');

    const aiCards = [
        { title: 'AI Executive Digest', desc: 'Automated executive compliance narrative summarizing high-risk anomalies and auditor recommendations', path: '/ai_agent/digest', badge: 'Executive Summary' },
        { title: 'AI Financial Risk Insights', desc: 'Narrative financial risk analysis covering sales trends, profitability margins, and liquidity health', path: '/ai_agent/insights', badge: 'Financial Commentary' }
    ];
</script>

<div class="page-container">
    <div class="page-header">
        <h1 class="page-title">AI Agent Dashboard</h1>
        <p class="page-subtitle">Autonomous LLM audit summaries, financial risk narratives, and compliance intelligence for {companyName}</p>
    </div>

    <div class="grid-cols-2">
        {#each aiCards as card}
            <a href="{base}{card.path}" class="panel card-link">
                <div class="panel-header" style="margin-bottom: 0.5rem;">
                    <span class="panel-title">{card.title}</span>
                    <Badge variant="success">{card.badge}</Badge>
                </div>
                <p class="card-desc">{card.desc}</p>
            </a>
        {/each}
    </div>
</div>

<style>
    .page-header { margin-bottom: 1.5rem; }
    .page-title { font-size: 1.5rem; font-weight: 700; }
    .page-subtitle { color: var(--text-muted); }
    .card-link { display: block; text-decoration: none; color: inherit; transition: transform 150ms ease, border-color 150ms ease; padding: 1.25rem; }
    .card-link:hover { transform: translateY(-2px); border-color: var(--primary); }
    .card-desc { color: var(--text-muted); font-size: 0.875rem; line-height: 1.5; margin-top: 0.5rem; }
</style>
