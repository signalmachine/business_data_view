<script lang="ts">
    import { saveConfig } from '../lib/connector_api';

    interface Props {
        isOpen?: boolean;
        onClose?: () => void;
    }

    let { isOpen = false, onClose }: Props = $props();

    let cloudUrl = $state('http://localhost:8080');
    let apiKey = $state('');
    let tallyPort = $state(9000);
    let saving = $state(false);
    let message = $state('');
    let isError = $state(false);

    async function handleSave() {
        saving = true;
        message = '';
        isError = false;

        const res = await saveConfig({
            cloud_url: cloudUrl,
            api_key: apiKey,
            tally_port: String(tallyPort)
        });

        saving = false;

        if (res.ok) {
            message = 'Configuration saved successfully.';
            setTimeout(() => {
                onClose?.();
                message = '';
            }, 800);
        } else {
            isError = true;
            message = res.error || 'Failed to save configuration to local daemon.';
        }
    }
</script>

{#if isOpen}
    <div class="overlay" onclick={onClose} role="presentation">
        <div class="drawer" onclick={(e) => e.stopPropagation()} role="presentation">
            <div class="drawer-header">
                <h2>Local Connector Settings</h2>
                <button type="button" class="btn-close" onclick={onClose}>✕</button>
            </div>

            {#if message}
                <div class="status-msg {isError ? 'error' : 'success'}">
                    {message}
                </div>
            {/if}

            <div class="drawer-body">
                <div class="field">
                    <label for="cfg-cloud-url">Cloud Server Core URL</label>
                    <input id="cfg-cloud-url" type="url" bind:value={cloudUrl} placeholder="http://localhost:8080" required />
                </div>
                <div class="field">
                    <label for="cfg-api-key">Connector API Key</label>
                    <input id="cfg-api-key" type="password" bind:value={apiKey} placeholder="Enter daemon API key..." />
                    <span class="field-hint">Credentials stored securely by local daemon environment.</span>
                </div>
                <div class="field">
                    <label for="cfg-tally-port">Tally Prime XML Port</label>
                    <input id="cfg-tally-port" type="number" min="1" max="65535" bind:value={tallyPort} placeholder="9000" />
                </div>
            </div>

            <div class="drawer-footer">
                <button type="button" class="btn btn-outline" onclick={onClose}>Cancel</button>
                <button type="button" class="btn btn-primary" disabled={saving} onclick={handleSave}>
                    {saving ? 'Saving...' : 'Save Configuration'}
                </button>
            </div>
        </div>
    </div>
{/if}

<style>
    .overlay { position: fixed; inset: 0; background: rgba(0, 0, 0, 0.4); display: flex; justify-content: flex-end; z-index: 50; }
    .drawer { width: 360px; background: white; height: 100%; display: flex; flex-direction: column; padding: 1.25rem; box-shadow: -4px 0 12px rgba(0,0,0,0.1); }
    .drawer-header { display: flex; align-items: center; justify-content: space-between; margin-bottom: 1rem; }
    .drawer-header h2 { font-size: 1.125rem; }
    .btn-close { background: none; border: none; font-size: 1.25rem; cursor: pointer; }
    .status-msg { padding: 0.5rem 0.75rem; border-radius: var(--radius-md); font-size: 0.8125rem; margin-bottom: 1rem; }
    .status-msg.success { background-color: var(--success-bg); color: var(--success); }
    .status-msg.error { background-color: var(--error-bg); color: var(--error); }
    .drawer-body { flex: 1; display: flex; flex-direction: column; gap: 1rem; }
    .field label { display: block; font-size: 0.75rem; font-weight: 600; text-transform: uppercase; color: var(--text-muted); margin-bottom: 0.375rem; }
    .field input { width: 100%; padding: 0.5rem; border: 1px solid var(--border-color); border-radius: var(--radius-md); outline: none; }
    .field-hint { font-size: 0.6875rem; color: var(--text-muted); margin-top: 0.25rem; display: block; }
    .drawer-footer { display: flex; gap: 0.75rem; justify-content: flex-end; border-top: 1px solid var(--border-color); padding-top: 1rem; }
    .btn { padding: 0.5rem 1rem; border-radius: var(--radius-md); font-weight: 500; cursor: pointer; border: 1px solid transparent; }
    .btn-primary { background: var(--primary); color: white; }
    .btn-outline { border-color: var(--border-color); background: white; color: var(--text-main); }
</style>
