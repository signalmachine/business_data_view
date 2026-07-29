<script lang="ts">
    interface Props {
        title?: string;
        subtitle?: string;
        variant?: 'company' | 'data' | 'search' | 'warning';
        actionLabel?: string;
        onAction?: () => void;
    }

    let {
        title = 'No Active Company Selected',
        subtitle = 'Connect your Tally Prime instance or select a company context to view real-time financial reporting.',
        variant = 'company',
        actionLabel,
        onAction
    }: Props = $props();
</script>

<div class="empty-state-card">
    <div class="icon-wrapper variant-{variant}">
        {#if variant === 'company'}
            <svg width="48" height="48" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round">
                <path d="M3 21h18"/>
                <path d="M6 18V6a2 2 0 0 1 2-2h8a2 2 0 0 1 2 2v12"/>
                <path d="M9 9h2"/>
                <path d="M13 9h2"/>
                <path d="M9 13h2"/>
                <path d="M13 13h2"/>
                <path d="M9 17h6"/>
            </svg>
        {:else if variant === 'data'}
            <svg width="48" height="48" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round">
                <ellipse cx="12" cy="5" rx="9" ry="3"/>
                <path d="M21 12c0 1.66-4 3-9 3s-9-1.34-9-3"/>
                <path d="M3 5v14c0 1.66 4 3 9 3s9-1.34 9-3V5"/>
            </svg>
        {:else if variant === 'search'}
            <svg width="48" height="48" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round">
                <circle cx="11" cy="11" r="8"/>
                <path d="m21 21-4.35-4.35"/>
            </svg>
        {:else}
            <svg width="48" height="48" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round">
                <path d="m21.73 18-8-14a2 2 0 0 0-3.48 0l-8 14A2 2 0 0 0 4 21h16a2 2 0 0 0 1.73-3Z"/>
                <line x1="12" y1="9" x2="12" y2="13"/>
                <line x1="12" y1="17" x2="12.01" y2="17"/>
            </svg>
        {/if}
    </div>

    <h3 class="empty-title">{title}</h3>
    <p class="empty-subtitle">{subtitle}</p>

    {#if actionLabel && onAction}
        <button type="button" class="btn-cta" onclick={onAction}>
            {actionLabel}
        </button>
    {/if}
</div>

<style>
    .empty-state-card {
        display: flex;
        flex-direction: column;
        align-items: center;
        justify-content: center;
        padding: 3.5rem 2rem;
        background: var(--bg-surface);
        border: 1px solid var(--border-color);
        border-radius: var(--radius-lg);
        text-align: center;
        box-shadow: var(--shadow-sm);
        margin: 1.5rem 0;
    }

    .icon-wrapper {
        width: 80px;
        height: 80px;
        border-radius: 50%;
        display: flex;
        align-items: center;
        justify-content: center;
        margin-bottom: 1.25rem;
        transition: transform 200ms ease;
    }

    .empty-state-card:hover .icon-wrapper {
        transform: scale(1.05);
    }

    .variant-company {
        background-color: var(--primary-focus);
        color: var(--primary);
    }

    .variant-data {
        background-color: rgba(59, 130, 246, 0.1);
        color: #3b82f6;
    }

    .variant-search {
        background-color: rgba(148, 163, 184, 0.12);
        color: var(--text-muted);
    }

    .variant-warning {
        background-color: var(--warning-bg);
        color: var(--warning);
    }

    .empty-title {
        font-size: 1.125rem;
        font-weight: 600;
        color: var(--text-main);
        margin-bottom: 0.5rem;
    }

    .empty-subtitle {
        font-size: 0.875rem;
        color: var(--text-muted);
        max-width: 480px;
        line-height: 1.5;
        margin-bottom: 1.5rem;
    }

    .btn-cta {
        padding: 0.625rem 1.25rem;
        background-color: var(--primary);
        color: #ffffff;
        font-weight: 600;
        font-size: 0.875rem;
        border: none;
        border-radius: var(--radius-md);
        cursor: pointer;
        transition: background-color var(--transition-fast), transform var(--transition-fast);
        box-shadow: var(--shadow-sm);
    }

    .btn-cta:hover {
        background-color: var(--primary-hover);
        transform: translateY(-1px);
    }
</style>
