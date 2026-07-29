<script lang="ts">
    import type { Snippet } from 'svelte';

    interface Props {
        variant?: 'success' | 'warning' | 'error' | 'info' | 'neutral';
        children?: Snippet;
    }

    let { variant = 'neutral', children }: Props = $props();
</script>

<span class="badge badge-{variant}">
    {#if children}
        {@render children()}
    {/if}
</span>

<style>
    .badge {
        display: inline-flex;
        align-items: center;
        gap: 0.375rem;
        padding: 0.1875rem 0.5rem;
        border-radius: var(--radius-full);
        font-size: 0.75rem;
        font-weight: 500;
        line-height: 1;
    }

    .badge-success {
        background-color: var(--success-bg);
        color: #065f46;
        border: 1px solid rgba(16, 185, 129, 0.2);
    }

    .badge-warning {
        background-color: var(--warning-bg);
        color: #92400e;
        border: 1px solid rgba(245, 158, 11, 0.2);
    }

    .badge-error {
        background-color: var(--error-bg);
        color: #991b1b;
        border: 1px solid rgba(239, 68, 68, 0.2);
    }

    .badge-info {
        background-color: var(--info-bg);
        color: #1e40af;
        border: 1px solid rgba(59, 130, 246, 0.2);
    }

    .badge-neutral {
        background-color: var(--bg-surface-hover);
        color: var(--text-sub);
        border: 1px solid var(--border-color);
    }
</style>
