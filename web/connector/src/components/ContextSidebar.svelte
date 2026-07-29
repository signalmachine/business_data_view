<script lang="ts">
    interface Props {
        activeCategory?: string;
        activeSubItem?: string;
        onSelectSubItem?: (id: string) => void;
    }

    let { activeCategory = 'overview', activeSubItem = 'health', onSelectSubItem }: Props = $props();

    const subItemsMap: Record<string, { id: string; label: string }[]> = {
        overview: [
            { id: 'health', label: 'System Health' },
            { id: 'company', label: 'Active Company' }
        ],
        watermarks: [
            { id: 'cursors', label: 'AlterID Cursors' },
            { id: 'stats', label: 'Master Statistics' }
        ],
        operations: [
            { id: 'backfill', label: 'Manual Backfill' },
            { id: 'tombstones', label: 'Tombstone Sweep' }
        ],
        logs: [
            { id: 'stream', label: 'Live Log Stream' },
            { id: 'settings', label: 'Local Settings' }
        ]
    };

    let currentItems = $derived(subItemsMap[activeCategory] || subItemsMap['overview']);
</script>

<aside class="sidebar">
    {#each currentItems as item}
        <button
            type="button"
            class="sidebar-item {activeSubItem === item.id ? 'active' : ''}"
            onclick={() => onSelectSubItem?.(item.id)}
        >
            {item.label}
        </button>
    {/each}
</aside>

<style>
    .sidebar {
        width: var(--sidebar-width);
        background-color: var(--bg-surface);
        border-right: 1px solid var(--border-color);
        display: flex;
        flex-direction: column;
        padding: 0.75rem 0;
    }

    .sidebar-item {
        display: flex;
        align-items: center;
        padding: 0.5rem 1rem;
        color: var(--text-sub);
        background: none;
        border: none;
        border-left: 3px solid transparent;
        text-align: left;
        cursor: pointer;
        font-size: 0.875rem;
        transition: all 150ms;
    }

    .sidebar-item:hover {
        background-color: var(--bg-surface-hover);
        color: var(--text-main);
    }

    .sidebar-item.active {
        background-color: var(--primary-focus);
        color: var(--primary);
        font-weight: 600;
        border-left: 3px solid var(--primary);
    }
</style>
