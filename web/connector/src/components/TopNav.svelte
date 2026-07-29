<script lang="ts">
    interface Props {
        activeTab?: string;
        onSelectTab?: (id: string) => void;
    }

    let { activeTab = 'overview', onSelectTab }: Props = $props();

    const tabs = [
        { id: 'overview', label: 'Overview' },
        { id: 'watermarks', label: 'Watermarks' },
        { id: 'operations', label: 'Sync Operations' },
        { id: 'logs', label: 'Logs & Settings' }
    ];
</script>

<nav class="top-nav">
    {#each tabs as tab}
        <button
            type="button"
            class="tab-item {activeTab === tab.id ? 'active' : ''}"
            onclick={() => onSelectTab?.(tab.id)}
        >
            {tab.label}
        </button>
    {/each}
</nav>

<style>
    .top-nav {
        display: flex;
        background-color: var(--bg-surface);
        border-bottom: 1px solid var(--border-color);
        padding: 0 1rem;
    }

    .tab-item {
        padding: 0.625rem 1.25rem;
        background: none;
        border: none;
        border-bottom: 2px solid transparent;
        color: var(--text-sub);
        font-weight: 500;
        cursor: pointer;
        transition: all 150ms;
    }

    .tab-item:hover {
        color: var(--primary);
        background-color: var(--primary-focus);
    }

    .tab-item.active {
        color: var(--primary);
        font-weight: 600;
        background-color: var(--primary-focus);
        border-bottom: 2px solid var(--primary);
    }
</style>
