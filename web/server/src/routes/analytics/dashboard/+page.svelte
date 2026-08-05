<script lang="ts">
    import { base } from '$app/paths';
    import { appState } from '$lib/stores.svelte';
    import Badge from '$lib/components/Badge.svelte';

    const companyName = $derived(appState.activeCompany?.company_name || 'Active Company');

    const analyticsCards = [
        { title: 'Statutory Anomaly Feed', desc: 'Real-time scanner across GST tax mismatches, TDS missing PAN, cash threshold violations, and related party proxies', path: '/analytics/anomalies', badge: 'Compliance Risk' },
        { title: 'GST & TDS Statutory Audit', desc: 'Reconciliation of CGST/SGST/IGST Output vs Input Tax Credit (ITC) and TDS section compliance', path: '/analytics/statutory', badge: 'Tax Audit' },
        { title: 'Statistical Pattern Audits', desc: 'Forensic audits for Benford law digit frequencies, same-day reversing entries, and 3-day cash payment structuring', path: '/analytics/patterns', badge: 'Forensics' }
    ];
</script>

<div class="page-container">
    <div class="page-header">
        <h1 class="page-title">Analytics Dashboard</h1>
        <p class="page-subtitle">Statutory compliance anomalies, tax reconciliations, and forensic accounting pattern audits for {companyName}</p>
    </div>

    <div class="grid-cols-2">
        {#each analyticsCards as card}
            <a href="{base}{card.path}" class="panel card-link">
                <div class="panel-header" style="margin-bottom: 0.5rem;">
                    <span class="panel-title">{card.title}</span>
                    <Badge variant="warning">{card.badge}</Badge>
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
