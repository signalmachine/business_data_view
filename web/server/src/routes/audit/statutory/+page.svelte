<script lang="ts">
    import { appState } from '$lib/stores.svelte';
    import { api, type StatutorySummary } from '$lib/api';
    import Badge from '$lib/components/Badge.svelte';
    import Table from '$lib/components/Table.svelte';

    let statutory = $state<StatutorySummary | null>(null);
    let loading = $state(false);
    let error = $state<string | null>(null);

    $effect(() => {
        const companyId = appState.activeCompanyId;
        if (!companyId) return;

        loading = true;
        error = null;
        api.audit.statutory(companyId)
            .then(res => {
                if (res) statutory = res;
            })
            .catch(err => {
                error = err instanceof Error ? err.message : 'Failed to load statutory compliance data';
            })
            .finally(() => {
                loading = false;
            });
    });
</script>

<div class="page-container">
    <div class="page-header">
        <h1 class="page-title">GST & TDS Compliance Audit</h1>
        <p class="page-subtitle">Statutory tax return reconciliation status for {appState.activeCompany?.company_name || 'Active Company'}</p>
    </div>

    {#if error}
        <div class="panel" style="background-color: rgba(239, 68, 68, 0.1); border: 1px solid var(--error); color: var(--error); padding: 1rem; margin-bottom: 1rem; border-radius: 0.5rem;">
            <strong>Error Loading Statutory Summary:</strong> {error}
        </div>
    {/if}

    {#if loading}
        <div class="panel" style="padding: 2rem; text-align: center;">
            <p style="color: var(--text-muted);">Reconciling statutory GST & TDS ledger balances...</p>
        </div>
    {:else if statutory}
        <div class="grid-cols-2">
            <div class="panel">
                <div class="panel-header">
                    <span class="panel-title">GSTR-1 & GSTR-3B Tax Summary</span>
                    <Badge variant="success">Filing Ready</Badge>
                </div>
                <Table>
                    {#snippet head()}
                        <tr>
                            <th>Tax Component</th>
                            <th class="num-col">Output Tax (₹)</th>
                            <th class="num-col">Input Tax Credit (₹)</th>
                        </tr>
                    {/snippet}
                    {#snippet body()}
                        <tr>
                            <td class="font-semibold">Central Tax (CGST)</td>
                            <td class="num-col">₹ {(statutory?.cgst_output || 0).toLocaleString('en-IN', { minimumFractionDigits: 2 })}</td>
                            <td class="num-col">₹ {(statutory?.cgst_itc || 0).toLocaleString('en-IN', { minimumFractionDigits: 2 })}</td>
                        </tr>
                        <tr>
                            <td class="font-semibold">State Tax (SGST)</td>
                            <td class="num-col">₹ {(statutory?.sgst_output || 0).toLocaleString('en-IN', { minimumFractionDigits: 2 })}</td>
                            <td class="num-col">₹ {(statutory?.sgst_itc || 0).toLocaleString('en-IN', { minimumFractionDigits: 2 })}</td>
                        </tr>
                        <tr>
                            <td class="font-semibold">Integrated Tax (IGST)</td>
                            <td class="num-col">₹ {(statutory?.igst_output || 0).toLocaleString('en-IN', { minimumFractionDigits: 2 })}</td>
                            <td class="num-col">₹ {(statutory?.igst_itc || 0).toLocaleString('en-IN', { minimumFractionDigits: 2 })}</td>
                        </tr>
                    {/snippet}
                </Table>
            </div>

            <div class="panel">
                <div class="panel-header">
                    <span class="panel-title">Form 26Q / 27Q TDS Compliance</span>
                    <Badge variant="warning">{statutory.tds_sections?.length || 0} Active Sections</Badge>
                </div>
                <Table>
                    {#snippet head()}
                        <tr>
                            <th>Section</th>
                            <th>Deduction Rate</th>
                            <th class="num-col">TDS Deposited (₹)</th>
                        </tr>
                    {/snippet}
                    {#snippet body()}
                        {#each statutory?.tds_sections || [] as sec}
                            <tr>
                                <td>{sec.section}</td>
                                <td>{sec.rate}</td>
                                <td class="num-col">₹ {sec.deposited.toLocaleString('en-IN', { minimumFractionDigits: 2 })}</td>
                            </tr>
                        {/each}
                    {/snippet}
                </Table>
            </div>
        </div>
    {:else}
        <div class="panel" style="padding: 2rem; text-align: center;">
            <Badge variant="neutral">No Statutory Data</Badge>
            <p style="color: var(--text-muted); font-size: 0.875rem; margin-top: 0.5rem;">Statutory GST & TDS audit metrics require company voucher data with duty ledgers enabled.</p>
        </div>
    {/if}
</div>

<style>
    .page-header { margin-bottom: 1.5rem; }
    .page-title { font-size: 1.5rem; font-weight: 700; }
    .page-subtitle { color: var(--text-muted); }
</style>
