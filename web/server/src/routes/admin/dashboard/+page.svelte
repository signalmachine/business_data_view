<script lang="ts">
    import { base } from '$app/paths';
    import Badge from '$lib/components/Badge.svelte';

    const adminCards = [
        { title: 'Company Access Control', desc: 'Manage multi-tenant company bindings, connector API keys, and user permissions', path: '/admin/companies', badge: 'Tenant Setup' },
        { title: 'Connector Sync Health', desc: 'Inspect desktop courier sync execution runs, processed row counts, and run tokens', path: '/admin/sync_runs', badge: 'Sync Monitor' },
        { title: 'System Event Logs', desc: 'Server side runtime execution telemetry, diagnostic events, and audit logs', path: '/admin/system_logs', badge: 'System Audit' }
    ];
</script>

<div class="page-container">
    <div class="page-header">
        <h1 class="page-title">Admin Dashboard</h1>
        <p class="page-subtitle">Platform administration, multi-tenant company access control, and Tally sync health telemetry</p>
    </div>

    <div class="grid-cols-2">
        {#each adminCards as card}
            <a href="{base}{card.path}" class="panel card-link">
                <div class="panel-header" style="margin-bottom: 0.5rem;">
                    <span class="panel-title">{card.title}</span>
                    <Badge variant="neutral">{card.badge}</Badge>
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
