<script lang="ts">
    import { appState } from '$lib/stores.svelte';
    import { api } from '$lib/api';
    import type { PatternAuditReport } from '$lib/types';
    import Badge from '$lib/components/Badge.svelte';
    import Table from '$lib/components/Table.svelte';

    let patterns = $state<PatternAuditReport | null>(null);
    let loading = $state(false);
    let error = $state<string | null>(null);

    $effect(() => {
        const companyId = appState.activeCompanyId;
        if (!companyId) return;

        loading = true;
        error = null;
        api.analytics.patterns(companyId)
            .then(res => {
                if (res) patterns = res;
            })
            .catch(err => {
                error = err instanceof Error ? err.message : 'Failed to load pattern audit report';
            })
            .finally(() => {
                loading = false;
            });
    });
</script>

<div class="page-container">
    <div class="page-header">
        <h1 class="page-title">Statistical Pattern Audits</h1>
        <p class="page-subtitle">Benford's law digit frequency, same-day reversals, and transaction structuring warnings for {appState.activeCompany?.company_name || 'Active Company'}</p>
    </div>

    {#if error}
        <div class="panel error-panel">
            <strong>Error Loading Pattern Audits:</strong> {error}
        </div>
    {/if}

    {#if loading}
        <div class="panel loading-panel">
            <p>Evaluating Benford's law distributions and reversal patterns...</p>
        </div>
    {:else if patterns}
        {@const p = patterns}
        <div class="grid-cols-2">
            <!-- Benford's Law -->
            <div class="panel">
                <div class="panel-header">
                    <span class="panel-title">Benford's Law Leading Digit Distribution</span>
                    <Badge variant="info">{p.benford_digits?.length || 0} Ledgers Tested</Badge>
                </div>
                <Table>
                    {#snippet head()}
                        <tr>
                            <th>Ledger Name</th>
                            <th>Digit</th>
                            <th class="num-col">Count</th>
                            <th class="num-col">Frequency (%)</th>
                        </tr>
                    {/snippet}
                    {#snippet body()}
                        {#each p.benford_digits || [] as bd}
                            <tr>
                                <td>{bd.ledger_name}</td>
                                <td class="font-bold">{bd.first_digit}</td>
                                <td class="num-col">{bd.digit_occurrence}</td>
                                <td class="num-col font-mono">{bd.occurrence_percentage.toFixed(1)}%</td>
                            </tr>
                        {/each}
                    {/snippet}
                </Table>
            </div>

            <!-- Same-Day Reversals -->
            <div class="panel">
                <div class="panel-header">
                    <span class="panel-title">Same-Day Offsetting Reversals</span>
                    <Badge variant="warning">{p.same_day_reversals?.length || 0} Reversals</Badge>
                </div>
                <Table>
                    {#snippet head()}
                        <tr>
                            <th>Date</th>
                            <th>Ledger Name</th>
                            <th class="num-col">Reversal Amount (₹)</th>
                        </tr>
                    {/snippet}
                    {#snippet body()}
                        {#each p.same_day_reversals || [] as sdr}
                            <tr>
                                <td>{sdr.date}</td>
                                <td class="font-semibold">{sdr.ledger_name}</td>
                                <td class="num-col font-mono text-warning">₹ {sdr.amount}</td>
                            </tr>
                        {/each}
                    {/snippet}
                </Table>
            </div>
        </div>

        <!-- Structured Payments -->
        <div class="panel" style="margin-top: 1.5rem;">
            <div class="panel-header">
                <span class="panel-title">Split Cash Payment Structuring Warnings (3-Day Window)</span>
                <Badge variant="error">{p.structured_payments?.length || 0} Split Pairs</Badge>
            </div>
            <Table>
                {#snippet head()}
                    <tr>
                        <th>Party Ledger</th>
                        <th>Date A</th>
                        <th>Amount A (₹)</th>
                        <th>Date B</th>
                        <th>Amount B (₹)</th>
                        <th class="num-col">Aggregate Cash Paid (₹)</th>
                    </tr>
                {/snippet}
                {#snippet body()}
                    {#each p.structured_payments || [] as sp}
                        <tr>
                            <td class="font-semibold">{sp.party_ledger_name}</td>
                            <td>{sp.date_a}</td>
                            <td class="font-mono">₹ {sp.amount_a}</td>
                            <td>{sp.date_b}</td>
                            <td class="font-mono">₹ {sp.amount_b}</td>
                            <td class="num-col font-mono text-error">₹ {sp.aggregate_amount}</td>
                        </tr>
                    {/each}
                {/snippet}
            </Table>
        </div>
    {:else}
        <div class="panel empty-panel">
            <Badge variant="neutral">No Pattern Data</Badge>
            <p style="margin-top: 0.5rem;">Statistical audits require ingested voucher history to run digit frequency checks.</p>
        </div>
    {/if}
</div>

<style>
    .page-header { margin-bottom: 1.5rem; }
    .page-title { font-size: 1.5rem; font-weight: 700; }
    .page-subtitle { color: var(--text-muted); }
    .error-panel { background-color: rgba(239, 68, 68, 0.1); border: 1px solid var(--error); color: var(--error); padding: 1rem; margin-bottom: 1rem; border-radius: 0.5rem; }
    .loading-panel, .empty-panel { padding: 2rem; text-align: center; color: var(--text-muted); }
    .text-warning { color: var(--warning, #f59e0b); }
    .text-error { color: var(--error, #ef4444); }
</style>
