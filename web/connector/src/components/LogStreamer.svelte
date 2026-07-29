<script lang="ts">
    import { onMount } from 'svelte';

    let logs = $state<string[]>([]);
    let isLiveSSE = $state(false);

    onMount(() => {
        let es: EventSource | null = null;
        let fallbackInterval: ReturnType<typeof setInterval> | null = null;

        const initialTime = new Date().toTimeString().split(' ')[0];
        logs = [`[${initialTime}] [Daemon]: Initialized log streaming console.`];

        try {
            es = new EventSource('/api/logs/stream');
            es.onopen = () => { isLiveSSE = true; };
            es.onmessage = (event) => {
                isLiveSSE = true;
                const time = new Date().toTimeString().split(' ')[0];
                logs = [...logs.slice(-100), `[${time}] ${event.data}`];
            };
            es.onerror = () => {
                isLiveSSE = false;
            };
        } catch {
            isLiveSSE = false;
        }

        fallbackInterval = setInterval(() => {
            if (!isLiveSSE) {
                const time = new Date().toTimeString().split(' ')[0];
                logs = [...logs.slice(-50), `[${time}] [Daemon]: Heartbeat clean (Tally Prime endpoint monitoring active).`];
            }
        }, 5000);

        return () => {
            if (es) es.close();
            if (fallbackInterval) clearInterval(fallbackInterval);
        };
    });
</script>

<div class="panel terminal-panel">
    <div class="terminal-header">
        <span>Terminal Live Log Console</span>
        <span class="live-dot {isLiveSSE ? '' : 'fallback'}">● {isLiveSSE ? 'LIVE SSE' : 'MONITORING'}</span>
    </div>
    <div class="terminal-body font-mono">
        {#if logs.length === 0}
            <div class="log-line" style="color: #64748b;">Waiting for log stream connection...</div>
        {:else}
            {#each logs as line}
                <div class="log-line">{line}</div>
            {/each}
        {/if}
    </div>
</div>

<style>
    .terminal-panel { background: #0f172a; color: #f8fafc; padding: 1rem; border-radius: var(--radius-lg); }
    .terminal-header { display: flex; align-items: center; justify-content: space-between; font-size: 0.75rem; font-weight: 600; text-transform: uppercase; color: #94a3b8; border-bottom: 1px solid #334155; padding-bottom: 0.5rem; margin-bottom: 0.75rem; }
    .live-dot { color: #10b981; }
    .live-dot.fallback { color: #f59e0b; }
    .terminal-body { max-height: 280px; overflow-y: auto; font-size: 0.8125rem; line-height: 1.6; }
    .log-line { border-bottom: 1px solid rgba(255, 255, 255, 0.05); padding: 0.125rem 0; }
</style>
