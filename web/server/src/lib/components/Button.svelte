<script lang="ts">
    import type { Snippet } from 'svelte';

    interface Props {
        variant?: 'primary' | 'outline' | 'ghost' | 'danger';
        size?: 'sm' | 'md' | 'lg';
        type?: 'button' | 'submit' | 'reset';
        disabled?: boolean;
        onclick?: (e: MouseEvent) => void;
        children?: Snippet;
    }

    let { variant = 'primary', size = 'md', type = 'button', disabled = false, onclick, children }: Props = $props();
</script>

<button
    {type}
    class="btn btn-{variant} btn-{size}"
    {disabled}
    {onclick}
>
    {#if children}
        {@render children()}
    {/if}
</button>

<style>
    .btn {
        display: inline-flex;
        align-items: center;
        justify-content: center;
        gap: 0.5rem;
        border-radius: var(--radius-md);
        font-weight: 500;
        cursor: pointer;
        transition: all var(--transition-fast);
        border: 1px solid transparent;
        white-space: nowrap;
    }

    .btn:disabled {
        opacity: 0.5;
        cursor: not-allowed;
    }

    .btn-sm {
        padding: 0.25rem 0.625rem;
        font-size: 0.75rem;
    }

    .btn-md {
        padding: 0.4375rem 0.875rem;
        font-size: 0.875rem;
    }

    .btn-lg {
        padding: 0.625rem 1.25rem;
        font-size: 1rem;
    }

    .btn-primary {
        background-color: var(--primary);
        color: #ffffff;
    }

    .btn-primary:hover:not(:disabled) {
        background-color: var(--primary-hover);
        transform: translateY(-1px);
    }

    .btn-outline {
        background-color: transparent;
        border-color: var(--border-strong);
        color: var(--text-main);
    }

    .btn-outline:hover:not(:disabled) {
        background-color: var(--bg-surface-hover);
    }

    .btn-ghost {
        background-color: transparent;
        color: var(--text-sub);
    }

    .btn-ghost:hover:not(:disabled) {
        background-color: var(--bg-surface-hover);
        color: var(--text-main);
    }

    .btn-danger {
        background-color: var(--error);
        color: #ffffff;
    }

    .btn-danger:hover:not(:disabled) {
        background-color: #dc2626;
    }
</style>
