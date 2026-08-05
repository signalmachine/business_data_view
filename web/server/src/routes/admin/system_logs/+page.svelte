<script lang="ts">
    import { api } from '$lib/api';
    import type { SyncRunItem } from '$lib/types';
    import Table from '$lib/components/Table.svelte';
    import Badge from '$lib/components/Badge.svelte';

    let syncRuns = $state<SyncRunItem[]>([]);
    let loading = $state(false);
    let error = $state<string | null>(null);

    $effect(() => {
        loading = true;
        error = null;
        api.admin.syncRuns()
            .then(res => {
                if (res && Array.isArray(res.data)) {
                    syncRuns = res.data;
                }
            })
            .catch(err => {
                error = err instanceof Error ? err.message : 'Failed to load sync run audit logs';
            })
            .finally(() => {
                loading = false;
            });
    });
</script>

<div class="page-container">
    <div class="page-header">
        <h1 class="page-title">System Event & Audit Logs</h1>
        <p class="page-subtitle">Server side runtime sync runs and security audit telemetry</p>
    </div>

    {#if error}
        <div class="panel" style="background-color: rgba(239, 68, 68, 0.1); border: 1px solid var(--error); color: var(--error); padding: 1rem; margin-bottom: 1rem; border-radius: 0.5rem;">
            <strong>Error Loading System Logs:</strong> {error}
        </div>
    {/if}

    <Table>
        {#snippet head()}
            <tr>
                <th>Run Token</th>
                <th>Run Type</th>
                <th>Started At</th>
                <th>Finished At</th>
                <th>Status</th>
                <th class="num-col">Rows Upserted</th>
            </tr>
        {/snippet}
        {#snippet body()}
            {#if loading}
                <tr>
                    <td colspan="6" style="text-align: center; color: var(--text-muted); padding: 1.5rem;">Fetching telemetry log records...</td>
                </tr>
            {:else if syncRuns.length === 0}
                <tr>
                    <td colspan="6" style="text-align: center; color: var(--text-muted); padding: 1.5rem;">No server system logs or sync run telemetry recorded in active session window.</td>
                </tr>
            {:else}
                {#each syncRuns as run}
                    <tr>
                        <td class="font-mono">{run.run_token ? run.run_token.substring(0, 8) : run.id}...</td>
                        <td>{run.run_type}</td>
                        <td class="font-mono">{run.started_at}</td>
                        <td class="font-mono">{run.finished_at || 'RUNNING'}</td>
                        <td>
                            <Badge variant={run.status === 'committed' ? 'success' : run.status === 'failed' ? 'error' : 'warning'}>
                                {run.status}
                            </Badge>
                        </td>
                        <td class="num-col font-mono">{run.rows_upserted || 0}</td>
                    </tr>
                {/each}
            {/if}
        {/snippet}
    </Table>
</div>

<style>
    .page-header { margin-bottom: 1.5rem; }
    .page-title { font-size: 1.5rem; font-weight: 700; }
    .page-subtitle { color: var(--text-muted); }
</style>
