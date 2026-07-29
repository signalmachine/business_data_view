<script lang="ts">
    import { triggerManualBackfill, triggerTombstoneSweep } from '../lib/connector_api';

    let backfilling = $state(false);
    let sweeping = $state(false);
    let statusMessage = $state('');
    let isError = $state(false);

    async function handleBackfill() {
        backfilling = true;
        statusMessage = '';
        isError = false;

        const res = await triggerManualBackfill();
        backfilling = false;

        if (res.ok) {
            statusMessage = 'Manual backfill triggered successfully.';
        } else {
            isError = true;
            statusMessage = res.error || 'Failed to trigger manual backfill.';
        }

        setTimeout(() => { statusMessage = ''; }, 4000);
    }

    async function handleSweep() {
        sweeping = true;
        statusMessage = '';
        isError = false;

        const res = await triggerTombstoneSweep();
        sweeping = false;

        if (res.ok) {
            statusMessage = 'Tombstone sweep triggered successfully.';
        } else {
            isError = true;
            statusMessage = res.error || 'Failed to trigger tombstone sweep.';
        }

        setTimeout(() => { statusMessage = ''; }, 4000);
    }
</script>

<div class="panel">
    <div class="panel-header-ctrl">
        <h2 class="panel-title">Manual Sync Controls</h2>
        {#if statusMessage}
            <span class="status-banner {isError ? 'error' : 'success'}">{statusMessage}</span>
        {/if}
    </div>

    <div class="controls-grid">
        <div class="action-card">
            <h3>Historical Backfill</h3>
            <p>Triggers a full sync cycle starting from books start date.</p>
            <button type="button" class="btn btn-primary" disabled={backfilling} onclick={handleBackfill}>
                {backfilling ? 'Triggering...' : '⚡ Trigger Manual Backfill'}
            </button>
        </div>

        <div class="action-card">
            <h3>Tombstone Sweep</h3>
            <p>Exports complete GUID universe to purge deleted vouchers in Cloud Core.</p>
            <button type="button" class="btn btn-outline" disabled={sweeping} onclick={handleSweep}>
                {sweeping ? 'Triggering...' : '🔍 Trigger Tombstone Sweep'}
            </button>
        </div>
    </div>
</div>

<style>
    .panel-header-ctrl { display: flex; align-items: center; justify-content: space-between; margin-bottom: 1rem; }
    .panel-title { font-size: 1rem; font-weight: 600; }
    .status-banner { font-size: 0.75rem; padding: 0.25rem 0.5rem; border-radius: var(--radius-sm); font-weight: 500; }
    .status-banner.success { background: var(--success-bg); color: var(--success); }
    .status-banner.error { background: var(--error-bg); color: var(--error); }
    .controls-grid { display: grid; grid-template-columns: repeat(2, 1fr); gap: 1rem; }
    .action-card { border: 1px solid var(--border-color); padding: 1rem; border-radius: var(--radius-md); background: var(--bg-app); }
    .action-card h3 { font-size: 0.9375rem; margin-bottom: 0.25rem; }
    .action-card p { font-size: 0.8125rem; color: var(--text-muted); margin-bottom: 0.875rem; }
    .btn { padding: 0.5rem 1rem; border-radius: var(--radius-md); font-weight: 500; cursor: pointer; border: 1px solid transparent; }
    .btn-primary { background: var(--primary); color: white; }
    .btn-outline { border-color: var(--border-color); background: white; color: var(--text-main); }
</style>
