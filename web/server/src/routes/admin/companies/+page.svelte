<script lang="ts">
    import { appState } from '$lib/stores.svelte';
    import { api } from '$lib/api';
    import Table from '$lib/components/Table.svelte';
    import Badge from '$lib/components/Badge.svelte';
    import Button from '$lib/components/Button.svelte';
    import Input from '$lib/components/Input.svelte';

    let showInstructionsModal = $state(false);
    let showCredModal = $state(false);
    let generatedKey = $state('');
    let keyLoading = $state(false);
    let copySuccess = $state(false);

    function handleAddCompany() {
        showInstructionsModal = true;
    }

    async function handleGenerateKey(companyId?: string) {
        keyLoading = true;
        generatedKey = '';
        copySuccess = false;
        try {
            const res = await api.admin.generateCredential(companyId);
            if (res && res.api_key) {
                generatedKey = res.api_key;
                showCredModal = true;
            }
        } catch (err: any) {
            alert(`Failed to generate connector key: ${err.message}`);
        } finally {
            keyLoading = false;
        }
    }

    function copyToClipboard() {
        if (generatedKey) {
            navigator.clipboard.writeText(generatedKey);
            copySuccess = true;
            setTimeout(() => copySuccess = false, 2000);
        }
    }
</script>

<div class="page-container">
    <div class="page-header flex-between">
        <div>
            <h1 class="page-title">Company Access & Tenant Management</h1>
            <p class="page-subtitle">Configured multi-tenant enterprise company books</p>
        </div>
        <div style="display: flex; gap: 0.75rem;">
            <Button variant="outline" onclick={() => handleGenerateKey()} disabled={keyLoading}>
                {keyLoading ? 'Generating...' : '⚡ Generate Connector Key'}
            </Button>
            <Button variant="primary" onclick={handleAddCompany}>Add New Company</Button>
        </div>
    </div>

    <Table>
        {#snippet head()}
            <tr>
                <th>Company Name</th>
                <th>GUID / Identifier</th>
                <th>Books Start Date</th>
                <th class="num-col">Last AlterID</th>
                <th>Status</th>
                <th>Actions</th>
            </tr>
        {/snippet}
        {#snippet body()}
            {#if appState.companies.length === 0}
                <tr>
                    <td colspan="6" style="text-align: center; color: var(--text-muted); padding: 1.5rem;">No active companies configured. Run Desktop Connector daemon to automatically discover and sync Tally Prime books.</td>
                </tr>
            {:else}
                {#each appState.companies as company (company.guid || company.company_id)}
                    <tr>
                        <td class="font-semibold">{company.company_name}</td>
                        <td class="font-mono">{company.guid}</td>
                        <td>{company.books_starting_from || '2024-04-01'}</td>
                        <td class="num-col font-mono">{company.last_altered_id || '-'}</td>
                        <td><Badge variant="success">Active Tenant</Badge></td>
                        <td>
                            <Button variant="ghost" onclick={() => handleGenerateKey(company.company_id)}>
                                Generate Key
                            </Button>
                        </td>
                    </tr>
                {/each}
            {/if}
        {/snippet}
    </Table>
</div>

{#if showCredModal}
    <div class="modal-overlay" onclick={() => showCredModal = false} role="presentation">
        <div class="modal-dialog" onclick={(e) => e.stopPropagation()} role="presentation">
            <h2 style="font-size: 1.125rem; font-weight: 600; margin-bottom: 0.75rem;">New Connector API Key Generated</h2>
            <p style="color: var(--text-sub); font-size: 0.875rem; line-height: 1.5; margin-bottom: 1rem;">
                This key will <strong>only be shown once</strong>. Copy it now and set it as <code>CONNECTOR_API_KEY</code> in your Desktop Connector daemon configuration.
            </p>
            
            <div style="margin-bottom: 1.25rem;">
                <Input readonly value={generatedKey} class="font-mono" style="font-size: 0.8125rem;" />
            </div>

            <div style="display: flex; justify-content: space-between; align-items: center;">
                <Button variant="outline" onclick={copyToClipboard}>
                    {copySuccess ? '✓ Copied!' : 'Copy to Clipboard'}
                </Button>
                <Button variant="primary" onclick={() => showCredModal = false}>Done</Button>
            </div>
        </div>
    </div>
{/if}

{#if showInstructionsModal}
    <div class="modal-overlay" onclick={() => showInstructionsModal = false} role="presentation">
        <div class="modal-dialog" onclick={(e) => e.stopPropagation()} role="presentation">
            <h2 style="font-size: 1.125rem; font-weight: 600; margin-bottom: 0.75rem;">Add Company Instructions</h2>
            <p style="color: var(--text-sub); font-size: 0.875rem; line-height: 1.5; margin-bottom: 1rem;">
                Company books are ingested automatically when the <strong>Tally Desktop Connector</strong> runs on your local machine with Tally Prime open.
            </p>
            <p style="font-size: 0.8125rem; color: var(--text-muted); margin-bottom: 1.5rem;">
                Ensure local port <code>9000</code> is open in Tally Prime (F12 → Advanced Configuration → Enable HTTP Server).
            </p>
            <div style="display: flex; justify-content: flex-end;">
                <Button variant="primary" onclick={() => showInstructionsModal = false}>Got it</Button>
            </div>
        </div>
    </div>
{/if}

<style>
    .flex-between { display: flex; align-items: center; justify-content: space-between; margin-bottom: 1.5rem; }
    .page-title { font-size: 1.5rem; font-weight: 700; }
    .page-subtitle { color: var(--text-muted); }
    .modal-overlay { position: fixed; inset: 0; background: rgba(0,0,0,0.4); display: flex; align-items: center; justify-content: center; z-index: 100; }
    .modal-dialog { background: var(--bg-surface); padding: 1.5rem; border-radius: var(--radius-lg); width: 100%; max-width: 440px; box-shadow: var(--shadow-md); }
</style>
