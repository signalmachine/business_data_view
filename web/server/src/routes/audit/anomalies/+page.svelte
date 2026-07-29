<script lang="ts">
    import { appState } from '$lib/stores.svelte';
    import { api } from '$lib/api';
    import type { AnomalyItem } from '$lib/types';
    import Badge from '$lib/components/Badge.svelte';
    import Button from '$lib/components/Button.svelte';
    import EmptyState from '$lib/components/EmptyState.svelte';

    let anomalies = $state<AnomalyItem[]>([]);
    let loading = $state(false);
    let error = $state<string | null>(null);
    let selectedSeverity = $state<string>('ALL');
    let searchText = $state('');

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

    let filteredAnomalies = $derived.by(() => {
        let list = anomalies;
        if (selectedSeverity !== 'ALL') {
            list = list.filter(a => (a.severity || 'low').toUpperCase() === selectedSeverity.toUpperCase());
        }
        const q = searchText.trim().toLowerCase();
        if (q) {
            list = list.filter(a =>
                a.title.toLowerCase().includes(q) ||
                a.description.toLowerCase().includes(q) ||
                a.category.toLowerCase().includes(q) ||
                (a.affected_record && a.affected_record.toLowerCase().includes(q))
            );
        }
        return list;
    });

    let severityCounts = $derived.by(() => {
        const counts = { ALL: anomalies.length, HIGH: 0, MEDIUM: 0, LOW: 0 };
        for (const a of anomalies) {
            const sev = (a.severity || 'low').toUpperCase();
            if (sev === 'HIGH') counts.HIGH++;
            else if (sev === 'MEDIUM') counts.MEDIUM++;
            else counts.LOW++;
        }
        return counts;
    });
</script>

<div class="page-container">
    <div class="page-header flex-between">
        <div>
            <h1 class="page-title">Statutory Tax & Compliance Anomaly Feed</h1>
            <p class="page-subtitle">Automated risk checks and statutory compliance audits for {appState.activeCompany?.company_name || 'Active Company'}</p>
        </div>

        {#if anomalies.length > 0}
            <div class="severity-pills">
                <button
                    type="button"
                    class="pill {selectedSeverity === 'ALL' ? 'active' : ''}"
                    onclick={() => selectedSeverity = 'ALL'}
                >
                    All ({severityCounts.ALL})
                </button>
                <button
                    type="button"
                    class="pill high {selectedSeverity === 'HIGH' ? 'active' : ''}"
                    onclick={() => selectedSeverity = 'HIGH'}
                >
                    High ({severityCounts.HIGH})
                </button>
                <button
                    type="button"
                    class="pill medium {selectedSeverity === 'MEDIUM' ? 'active' : ''}"
                    onclick={() => selectedSeverity = 'MEDIUM'}
                >
                    Medium ({severityCounts.MEDIUM})
                </button>
                <button
                    type="button"
                    class="pill low {selectedSeverity === 'LOW' ? 'active' : ''}"
                    onclick={() => selectedSeverity = 'LOW'}
                >
                    Low ({severityCounts.LOW})
                </button>
            </div>
        {/if}
    </div>

    {#if !appState.activeCompany}
        <EmptyState
            variant="company"
            title="No Active Company Selected"
            subtitle="Select a company context from the top menu to view automated GST, TDS, and statutory risk anomaly audits."
        />
    {:else}
        {#if error}
            <div class="panel error-panel">
                <strong>Error Loading Anomalies:</strong> {error}
            </div>
        {/if}

        {#if anomalies.length > 0}
            <div class="search-bar-row">
                <input
                    type="text"
                    class="search-input"
                    placeholder="Filter statutory risk exceptions..."
                    bind:value={searchText}
                />
            </div>
        {/if}

        {#if loading}
            <div class="panel loading-panel">
                <div class="spinner"></div>
                <p>Scanning audit records and running compliance anomaly detection rules...</p>
            </div>
        {:else if filteredAnomalies.length === 0}
            <EmptyState
                variant="data"
                title="No Statutory Anomalies Flagged"
                subtitle={anomalies.length === 0 ? "No compliance risk items detected for active company." : "No anomalies match the selected filter criteria."}
            />
        {:else}
            <div class="feed-container">
                {#each filteredAnomalies as anomaly}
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
                            <span class="affected-label">Affected Record: <strong class="font-mono">{anomaly.affected_record || 'General Ledger'}</strong></span>
                            {#if anomaly.amount}
                                <span class="amount-label font-mono">Financial Exposure: ₹ {anomaly.amount.toLocaleString('en-IN', { minimumFractionDigits: 2 })}</span>
                            {/if}
                            <Button variant="outline" size="sm">Inspect Exception</Button>
                        </div>
                    </div>
                {/each}
            </div>
        {/if}
    {/if}
</div>

<style>
    .flex-between {
        display: flex;
        align-items: center;
        justify-content: space-between;
        margin-bottom: 1.5rem;
        flex-wrap: wrap;
        gap: 1rem;
    }
    .page-title { font-size: 1.5rem; font-weight: 700; color: var(--text-main); }
    .page-subtitle { color: var(--text-muted); font-size: 0.875rem; }

    .severity-pills {
        display: flex;
        align-items: center;
        gap: 0.375rem;
        background: var(--bg-surface);
        border: 1px solid var(--border-color);
        padding: 0.25rem;
        border-radius: var(--radius-md);
    }

    .pill {
        padding: 0.25rem 0.625rem;
        border: none;
        background: transparent;
        border-radius: var(--radius-sm);
        font-size: 0.75rem;
        font-weight: 600;
        color: var(--text-muted);
        cursor: pointer;
        transition: all 150ms;
    }

    .pill.active {
        background-color: var(--primary);
        color: #ffffff;
    }

    .pill.high.active { background-color: var(--error); }
    .pill.medium.active { background-color: var(--warning); }
    .pill.low.active { background-color: var(--info); }

    .search-bar-row {
        margin-bottom: 1.25rem;
    }

    .search-input {
        width: 100%;
        max-width: 400px;
        padding: 0.5rem 0.875rem;
        background: var(--bg-surface);
        border: 1px solid var(--border-color);
        border-radius: var(--radius-md);
        font-size: 0.875rem;
        color: var(--text-main);
        outline: none;
    }

    .search-input:focus {
        border-color: var(--primary);
        box-shadow: var(--focus-ring);
    }

    .error-panel {
        background-color: var(--error-bg);
        border: 1px solid var(--error);
        color: var(--error);
        padding: 1rem;
        border-radius: var(--radius-md);
        margin-bottom: 1.5rem;
    }

    .loading-panel {
        display: flex;
        align-items: center;
        justify-content: center;
        gap: 1rem;
        padding: 3rem 2rem;
        color: var(--text-muted);
        text-align: center;
    }

    .spinner {
        width: 24px;
        height: 24px;
        border: 3px solid var(--border-color);
        border-top-color: var(--primary);
        border-radius: 50%;
        animation: spin 800ms linear infinite;
    }

    @keyframes spin {
        100% { transform: rotate(360deg); }
    }

    .feed-container { display: flex; flex-direction: column; gap: 1rem; }
    .anomaly-card { margin-bottom: 0; transition: transform var(--transition-fast), box-shadow var(--transition-fast); }
    .anomaly-card:hover { transform: translateY(-2px); box-shadow: var(--shadow-card-hover); }
    .border-severity-high { border-left: 4px solid var(--error); }
    .border-severity-medium { border-left: 4px solid var(--warning); }
    .border-severity-low { border-left: 4px solid var(--info); }
    .flex-align { display: flex; align-items: center; gap: 0.75rem; }
    .anomaly-id { font-size: 0.75rem; color: var(--text-muted); background: var(--bg-surface-hover); padding: 0.125rem 0.375rem; border-radius: 0.25rem; }
    .anomaly-desc { color: var(--text-sub); margin-bottom: 1rem; line-height: 1.5; }
    .card-footer { display: flex; align-items: center; justify-content: space-between; border-top: 1px solid var(--border-color); padding-top: 0.75rem; font-size: 0.8125rem; flex-wrap: wrap; gap: 0.5rem; }
    .affected-label { color: var(--text-muted); }
    .amount-label { font-weight: 600; color: var(--text-main); }
</style>
