<script lang="ts">
    import { api } from '$lib/api';
    import { appState } from '$lib/stores.svelte';
    import Badge from '$lib/components/Badge.svelte';

    let health = $state<{ status: string; pool_connections?: number; alter_id?: number } | null>(null);
    let loading = $state(false);

    $effect(() => {
        loading = true;
        api.health()
            .then(res => {
                if (res) health = res;
            })
            .catch(() => {
                health = null;
            })
            .finally(() => {
                loading = false;
            });
    });
</script>

<div class="page-container">
    <div class="page-header">
        <h1 class="page-title">System Operational Readiness</h1>
        <p class="page-subtitle">Real-time status of backend services, PostgreSQL pool, and connector sync status</p>
    </div>

    <div class="grid-cols-3">
        <div class="panel">
            <div class="panel-header">
                <span class="panel-title">PostgreSQL Database</span>
                <Badge variant={health ? 'success' : 'error'}>
                    {health ? 'Connected' : 'Offline'}
                </Badge>
            </div>
            <p>Pool Status: {health?.pool_connections !== undefined ? `Active (${health.pool_connections} connections)` : 'Checking pool...'}</p>
            <p style="font-family: var(--font-mono); margin-top: 0.5rem;">Driver: pgx/v5</p>
        </div>

        <div class="panel">
            <div class="panel-header">
                <span class="panel-title">Desktop Connector</span>
                <Badge variant={appState.activeCompany ? 'success' : 'warning'}>
                    {appState.activeCompany ? 'Online' : 'Searching...'}
                </Badge>
            </div>
            <p>Active Company: {appState.activeCompany?.company_name || 'None'}</p>
            <p style="font-family: var(--font-mono); margin-top: 0.5rem;">
                AlterID Watermark: {appState.activeCompany?.last_altered_id !== undefined ? appState.activeCompany.last_altered_id : (health?.alter_id || '-')}
            </p>
        </div>

        <div class="panel">
            <div class="panel-header">
                <span class="panel-title">Google ADK v2 (Vertex AI)</span>
                <Badge variant="info">Ready</Badge>
            </div>
            <p>Model: gemini-3.6-flash (Vertex AI)</p>
            <p style="font-family: var(--font-mono); margin-top: 0.5rem;">ADK v2 Runner Active</p>
        </div>
    </div>
</div>

<style>
    .page-header { margin-bottom: 1.5rem; }
    .page-title { font-size: 1.5rem; font-weight: 700; }
    .page-subtitle { color: var(--text-muted); }
</style>
