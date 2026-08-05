<script lang="ts">
    import { appState } from '$lib/stores.svelte';
    import { api } from '$lib/api';
    import type { AnomalyItem } from '$lib/types';
    import Badge from '$lib/components/Badge.svelte';
    import Table from '$lib/components/Table.svelte';

    let anomalies = $state<AnomalyItem[]>([]);
    let loading = $state(false);
    let error = $state<string | null>(null);

    $effect(() => {
        const companyId = appState.activeCompanyId;
        if (!companyId) return;

        loading = true;
        error = null;
        api.analytics.anomalies(companyId)
            .then(res => {
                if (res && res.data) anomalies = res.data;
            })
            .catch(err => {
                error = err instanceof Error ? err.message : 'Failed to load anomalies feed';
            })
            .finally(() => {
                loading = false;
            });
    });
</script>

<div class="page-container">
    <div class="page-header">
        <div>
            <h1 class="page-title">Compliance Anomaly Feed</h1>
            <p class="page-subtitle">Real-time risk infractions and audit warnings for {appState.activeCompany?.company_name || 'Active Company'}</p>
        </div>
        <Badge variant={anomalies.length > 0 ? 'error' : 'success'}>
            {anomalies.length} Flagged Risks
        </Badge>
    </div>

    {#if error}
        <div class="panel error-panel">
            <strong>Error Loading Anomaly Feed:</strong> {error}
        </div>
    {/if}

    {#if loading}
        <div class="panel loading-panel">
            <p>Scanning vouchers and ledgers for compliance anomalies...</p>
        </div>
    {:else if anomalies.length > 0}
        <div class="panel">
            <Table>
                {#snippet head()}
                    <tr>
                        <th>Severity</th>
                        <th>Category</th>
                        <th>Description & Risk Flag</th>
                    </tr>
                {/snippet}
                {#snippet body()}
                    {#each anomalies as item}
                        <tr>
                            <td>
                                <Badge variant={item.severity === 'HIGH' || item.severity === 'High' ? 'error' : 'warning'}>
                                    {item.severity}
                                </Badge>
                            </td>
                            <td class="font-semibold">{item.category}</td>
                            <td>{item.description}</td>
                        </tr>
                    {/each}
                {/snippet}
            </Table>
        </div>
    {:else}
        <div class="panel empty-panel">
            <Badge variant="success">Zero Anomalies</Badge>
            <p style="margin-top: 0.5rem;">No compliance risks or tax infractions detected in this company dataset.</p>
        </div>
    {/if}
</div>

<style>
    .page-header { display: flex; justify-content: space-between; align-items: flex-start; margin-bottom: 1.5rem; }
    .page-title { font-size: 1.5rem; font-weight: 700; }
    .page-subtitle { color: var(--text-muted); }
    .error-panel { background-color: rgba(239, 68, 68, 0.1); border: 1px solid var(--error); color: var(--error); padding: 1rem; margin-bottom: 1rem; border-radius: 0.5rem; }
    .loading-panel, .empty-panel { padding: 2rem; text-align: center; color: var(--text-muted); }
</style>
