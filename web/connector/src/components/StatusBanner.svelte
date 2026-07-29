<script lang="ts">
    interface Props {
        tallyURL?: string;
        cloudURL?: string;
        latency?: number;
    }

    let { tallyURL = 'http://localhost:9000', cloudURL = 'http://localhost:8080', latency = 12 }: Props = $props();
</script>

<div class="panel banner-panel">
    <div class="banner-grid">
        <div class="banner-item">
            <span class="label">Local Tally Endpoint</span>
            <span class="value font-mono">{tallyURL}</span>
        </div>
        <div class="banner-item">
            <span class="label">Cloud Server Core URL</span>
            <span class="value font-mono">{cloudURL}</span>
        </div>
        <div class="banner-item">
            <span class="label">HTTP Latency</span>
            <span class="value font-mono">{latency} ms</span>
        </div>
    </div>
</div>

<style>
    .banner-grid { display: grid; grid-template-columns: repeat(3, 1fr); gap: 1rem; }
    .banner-item { display: flex; flex-direction: column; gap: 0.25rem; }
    .label { font-size: 0.75rem; color: var(--text-muted); text-transform: uppercase; letter-spacing: 0.04em; }
    .value { font-weight: 600; color: var(--text-main); }
</style>
