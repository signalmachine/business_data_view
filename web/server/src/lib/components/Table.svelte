<script lang="ts">
    import type { Snippet } from 'svelte';

    interface Props {
        head?: Snippet;
        body?: Snippet;
    }

    let { head, body }: Props = $props();
</script>

<div class="table-container">
    <table class="data-table">
        {#if head}
            <thead>
                {@render head()}
            </thead>
        {/if}
        {#if body}
            <tbody>
                {@render body()}
            </tbody>
        {/if}
    </table>
</div>

<style>
    .table-container {
        width: 100%;
        overflow-x: auto;
        border: 1px solid var(--border-color);
        border-radius: var(--radius-lg);
        background-color: var(--bg-surface);
        box-shadow: var(--shadow-sm);
    }

    .data-table {
        width: 100%;
        border-collapse: collapse;
        font-size: 0.8125rem;
        text-align: left;
    }

    :global(.data-table th) {
        background-color: var(--bg-surface-subtle);
        color: var(--text-muted);
        font-weight: 600;
        text-transform: uppercase;
        letter-spacing: 0.04em;
        font-size: 0.6875rem;
        padding: 0.625rem 1rem;
        border-bottom: 1px solid var(--border-color);
        white-space: nowrap;
    }

    :global(.data-table td) {
        padding: 0.625rem 1rem;
        border-bottom: 1px solid var(--border-color);
        color: var(--text-sub);
    }

    :global(.data-table tr:last-child td) {
        border-bottom: none;
    }

    :global(.data-table tr:hover td) {
        background-color: var(--bg-surface-hover);
    }

    :global(.data-table .num-col) {
        font-family: var(--font-mono);
        text-align: right;
    }

    :global(.data-table .font-semibold) {
        font-weight: 600;
        color: var(--text-main);
    }
</style>
