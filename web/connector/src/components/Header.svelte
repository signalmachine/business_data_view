<script lang="ts">
    interface Props {
        tallyConnected?: boolean;
        cloudOnline?: boolean;
        onOpenConfig?: () => void;
    }

    let { tallyConnected = true, cloudOnline = true, onOpenConfig }: Props = $props();
</script>

<header class="app-header">
    <div class="brand">
        <span class="pulse {tallyConnected ? 'online' : 'offline'}"></span>
        <span>Tally Connector Panel</span>
    </div>

    <div class="status-badges">
        <span class="badge {tallyConnected ? 'badge-success' : 'badge-error'}">
            Tally Prime: {tallyConnected ? 'Connected (Port 9000)' : 'Disconnected'}
        </span>
        <span class="badge {cloudOnline ? 'badge-success' : 'badge-warning'}">
            Cloud API: {cloudOnline ? 'Online' : 'Degraded'}
        </span>
        <button type="button" class="btn-icon" onclick={onOpenConfig} title="Configuration Settings">
            ⚙ Settings
        </button>
    </div>
</header>

<style>
    .pulse {
        width: 8px;
        height: 8px;
        border-radius: 50%;
    }
    .pulse.online { background-color: var(--success); }
    .pulse.offline { background-color: var(--error); }
    .status-badges { display: flex; align-items: center; gap: 0.75rem; }
    .badge { font-size: 0.75rem; padding: 0.25rem 0.5rem; border-radius: 9999px; font-weight: 500; }
    .badge-success { background: rgba(16, 185, 129, 0.1); color: #065f46; border: 1px solid rgba(16, 185, 129, 0.2); }
    .badge-error { background: rgba(239, 68, 68, 0.1); color: #991b1b; border: 1px solid rgba(239, 68, 68, 0.2); }
    .badge-warning { background: rgba(245, 158, 11, 0.1); color: #92400e; border: 1px solid rgba(245, 158, 11, 0.2); }
    .btn-icon { background: none; border: 1px solid var(--border-color); padding: 0.25rem 0.625rem; border-radius: var(--radius-md); cursor: pointer; }
</style>
