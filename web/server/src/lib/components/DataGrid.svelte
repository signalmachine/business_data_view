<script lang="ts" generics="T extends Record<string, unknown>">
    import type { Snippet } from 'svelte';
    import EmptyState from './EmptyState.svelte';

    export interface Column<T> {
        key: keyof T & string;
        label: string;
        sortable?: boolean;
        align?: 'left' | 'right' | 'center';
        format?: (value: unknown, row: T) => string;
    }

    interface Props<T> {
        columns: Column<T>[];
        items: T[];
        loading?: boolean;
        searchable?: boolean;
        searchPlaceholder?: string;
        exportFilename?: string;
        emptyTitle?: string;
        emptySubtitle?: string;
        customRowSnippet?: Snippet<[T, number]>;
    }

    let {
        columns,
        items = [],
        loading = false,
        searchable = true,
        searchPlaceholder = 'Filter records by keyword...',
        exportFilename = 'financial_export',
        emptyTitle = 'No Records Found',
        emptySubtitle = 'No matching dataset records available for active context.',
        customRowSnippet
    }: Props<T> = $props();

    let searchText = $state('');
    let sortKey = $state<string | null>(null);
    let sortDir = $state<'asc' | 'desc'>('asc');
    let pageSize = $state<number>(25);
    let currentPage = $state<number>(1);

    // Filter items based on global search text
    let filteredItems = $derived.by(() => {
        const q = searchText.trim().toLowerCase();
        if (!q) return items;
        return items.filter(row =>
            columns.some(col => {
                const val = row[col.key];
                if (val === null || val === undefined) return false;
                return String(val).toLowerCase().includes(q);
            })
        );
    });

    // Sort items
    let sortedItems = $derived.by(() => {
        if (!sortKey) return filteredItems;
        const key = sortKey;
        const dirMult = sortDir === 'asc' ? 1 : -1;

        return [...filteredItems].sort((a, b) => {
            const valA = a[key];
            const valB = b[key];

            if (valA === valB) return 0;
            if (valA === null || valA === undefined) return 1 * dirMult;
            if (valB === null || valB === undefined) return -1 * dirMult;

            if (typeof valA === 'number' && typeof valB === 'number') {
                return (valA - valB) * dirMult;
            }
            return String(valA).localeCompare(String(valB)) * dirMult;
        });
    });

    // Paginate items
    let totalPages = $derived(Math.max(1, Math.ceil(sortedItems.length / pageSize)));

    let paginatedItems = $derived.by(() => {
        const start = (currentPage - 1) * pageSize;
        return sortedItems.slice(start, start + pageSize);
    });

    function toggleSort(col: Column<T>) {
        if (!col.sortable) return;
        if (sortKey === col.key) {
            if (sortDir === 'asc') {
                sortDir = 'desc';
            } else {
                sortKey = null;
                sortDir = 'asc';
            }
        } else {
            sortKey = col.key;
            sortDir = 'asc';
        }
        currentPage = 1;
    }

    function exportCSV() {
        if (sortedItems.length === 0) return;
        const headers = columns.map(c => `"${c.label.replace(/"/g, '""')}"`).join(',');
        const rows = sortedItems.map(row =>
            columns.map(c => {
                const val = c.format ? c.format(row[c.key], row) : row[c.key];
                const str = val === null || val === undefined ? '' : String(val);
                return `"${str.replace(/"/g, '""')}"`;
            }).join(',')
        );

        const csvContent = [headers, ...rows].join('\n');
        const blob = new Blob([csvContent], { type: 'text/csv;charset=utf-8;' });
        const url = URL.createObjectURL(blob);
        const link = document.createElement('a');
        link.setAttribute('href', url);
        link.setAttribute('download', `${exportFilename}_${new Date().toISOString().slice(0, 10)}.csv`);
        document.body.appendChild(link);
        link.click();
        document.body.removeChild(link);
    }

    function exportExcel() {
        if (sortedItems.length === 0) return;
        let html = `<html xmlns:o="urn:schemas-microsoft-com:office:office" xmlns:x="urn:schemas-microsoft-com:office:excel" xmlns="http://www.w3.org/TR/REC-html40">
        <head><meta charset="utf-8"/></head>
        <body>
        <table border="1">
            <thead>
                <tr>${columns.map(c => `<th>${c.label}</th>`).join('')}</tr>
            </thead>
            <tbody>
                ${sortedItems.map(row => `<tr>${columns.map(c => {
                    const val = c.format ? c.format(row[c.key], row) : row[c.key];
                    return `<td>${val === null || val === undefined ? '' : val}</td>`;
                }).join('')}</tr>`).join('')}
            </tbody>
        </table>
        </body>
        </html>`;

        const blob = new Blob([html], { type: 'application/vnd.ms-excel' });
        const url = URL.createObjectURL(blob);
        const link = document.createElement('a');
        link.setAttribute('href', url);
        link.setAttribute('download', `${exportFilename}_${new Date().toISOString().slice(0, 10)}.xls`);
        document.body.appendChild(link);
        link.click();
        document.body.removeChild(link);
    }

    function triggerPrint() {
        window.print();
    }
</script>

<div class="datagrid-container">
    <!-- DataGrid Toolbar -->
    <div class="datagrid-toolbar no-print">
        {#if searchable}
            <div class="search-input-wrapper">
                <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" class="search-icon">
                    <circle cx="11" cy="11" r="8"/>
                    <line x1="21" y1="21" x2="16.65" y2="16.65"/>
                </svg>
                <input
                    type="text"
                    class="grid-search-input"
                    placeholder={searchPlaceholder}
                    bind:value={searchText}
                    oninput={() => currentPage = 1}
                />
            </div>
        {/if}

        <div class="toolbar-actions">
            <button type="button" class="export-btn" onclick={exportCSV} title="Export Dataset to CSV">
                <svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
                    <path d="M21 15v4a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-4"/>
                    <polyline points="7 10 12 15 17 10"/>
                    <line x1="12" y1="15" x2="12" y2="3"/>
                </svg>
                <span>CSV</span>
            </button>
            <button type="button" class="export-btn" onclick={exportExcel} title="Export Dataset to Excel">
                <svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
                    <path d="M14 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V8z"/>
                    <polyline points="14 2 14 8 20 8"/>
                    <line x1="16" y1="13" x2="8" y2="13"/>
                    <line x1="16" y1="17" x2="8" y2="17"/>
                </svg>
                <span>Excel</span>
            </button>
            <button type="button" class="export-btn" onclick={triggerPrint} title="Print Statement / Export PDF">
                <svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
                    <polyline points="6 9 6 2 18 2 18 9"/>
                    <path d="M6 18H4a2 2 0 0 1-2-2v-5a2 2 0 0 1 2-2h16a2 2 0 0 1 2 2v5a2 2 0 0 1-2 2h-2"/>
                    <rect x="6" y="14" width="12" height="8"/>
                </svg>
                <span>Print PDF</span>
            </button>
        </div>
    </div>

    <!-- Main Table Surface -->
    <div class="table-scroll-wrapper">
        <table class="datagrid-table">
            <thead>
                <tr>
                    {#each columns as col}
                        <th
                            class="th-col align-{col.align || 'left'} {col.sortable ? 'sortable' : ''}"
                            onclick={() => toggleSort(col)}
                        >
                            <div class="th-content align-{col.align || 'left'}">
                                <span>{col.label}</span>
                                {#if col.sortable}
                                    <span class="sort-indicator">
                                        {#if sortKey === col.key}
                                            {sortDir === 'asc' ? '▲' : '▼'}
                                        {:else}
                                            <span class="sort-idle">↕</span>
                                        {/if}
                                    </span>
                                {/if}
                            </div>
                        </th>
                    {/each}
                </tr>
            </thead>
            <tbody>
                {#if loading}
                    <tr>
                        <td colspan={columns.length} class="loading-cell">
                            <div class="spinner-row">
                                <span class="spinner"></span>
                                <span>Loading financial dataset records...</span>
                            </div>
                        </td>
                    </tr>
                {:else if paginatedItems.length === 0}
                    <tr>
                        <td colspan={columns.length} class="empty-grid-cell">
                            <EmptyState variant="data" title={emptyTitle} subtitle={emptySubtitle} />
                        </td>
                    </tr>
                {:else}
                    {#each paginatedItems as row, idx}
                        {#if customRowSnippet}
                            {@render customRowSnippet(row, idx)}
                        {:else}
                            <tr class="grid-row">
                                {#each columns as col}
                                    <td class="td-cell align-{col.align || 'left'}">
                                        {#if col.format}
                                            {col.format(row[col.key], row)}
                                        {:else}
                                            {row[col.key] !== null && row[col.key] !== undefined ? row[col.key] : '-'}
                                        {/if}
                                    </td>
                                {/each}
                            </tr>
                        {/if}
                    {/each}
                {/if}
            </tbody>
        </table>
    </div>

    <!-- DataGrid Footer Pagination -->
    {#if !loading && sortedItems.length > 0}
        <div class="datagrid-footer no-print">
            <div class="footer-info">
                Showing <strong>{Math.min((currentPage - 1) * pageSize + 1, sortedItems.length)}</strong> to <strong>{Math.min(currentPage * pageSize, sortedItems.length)}</strong> of <strong>{sortedItems.length}</strong> entries
            </div>

            <div class="pagination-controls">
                <div class="page-size-selector">
                    <label for="pageSizeSelect">Rows per page:</label>
                    <select
                        id="pageSizeSelect"
                        bind:value={pageSize}
                        onchange={() => currentPage = 1}
                        class="page-size-select"
                    >
                        <option value={10}>10</option>
                        <option value={25}>25</option>
                        <option value={50}>50</option>
                        <option value={100}>100</option>
                    </select>
                </div>

                <div class="page-nav-btns">
                    <button
                        type="button"
                        class="nav-btn"
                        disabled={currentPage === 1}
                        onclick={() => currentPage = Math.max(1, currentPage - 1)}
                    >
                        Previous
                    </button>
                    <span class="page-indicator">Page {currentPage} of {totalPages}</span>
                    <button
                        type="button"
                        class="nav-btn"
                        disabled={currentPage >= totalPages}
                        onclick={() => currentPage = Math.min(totalPages, currentPage + 1)}
                    >
                        Next
                    </button>
                </div>
            </div>
        </div>
    {/if}
</div>

<style>
    .datagrid-container {
        background: var(--bg-surface);
        border: 1px solid var(--border-color);
        border-radius: var(--radius-lg);
        box-shadow: var(--shadow-sm);
        display: flex;
        flex-direction: column;
        overflow: hidden;
    }

    .datagrid-toolbar {
        display: flex;
        align-items: center;
        justify-content: space-between;
        padding: 0.875rem 1.25rem;
        background: var(--bg-surface-subtle);
        border-bottom: 1px solid var(--border-color);
        gap: 1rem;
        flex-wrap: wrap;
    }

    .search-input-wrapper {
        position: relative;
        flex: 1;
        max-width: 380px;

        min-width: 240px;
    }

    .search-icon {
        position: absolute;
        left: 0.75rem;
        top: 50%;
        transform: translateY(-50%);
        color: var(--text-muted);
        pointer-events: none;
    }

    .grid-search-input {
        width: 100%;
        padding: 0.45rem 0.75rem 0.45rem 2.25rem;
        background-color: var(--bg-surface);
        border: 1px solid var(--border-color);
        border-radius: var(--radius-md);
        font-size: 0.8125rem;
        color: var(--text-main);
        outline: none;
        transition: border-color 150ms, box-shadow 150ms;
    }

    .grid-search-input:focus {
        border-color: var(--primary);
        box-shadow: var(--focus-ring);
    }

    .toolbar-actions {
        display: flex;
        align-items: center;
        gap: 0.5rem;
    }

    .export-btn {
        display: flex;
        align-items: center;
        gap: 0.375rem;
        padding: 0.45rem 0.75rem;
        background: var(--bg-surface);
        border: 1px solid var(--border-color);
        border-radius: var(--radius-md);
        font-size: 0.8125rem;
        font-weight: 500;
        color: var(--text-sub);
        cursor: pointer;
        transition: all 150ms;
    }

    .export-btn:hover {
        background-color: var(--primary-focus);
        color: var(--primary);
        border-color: var(--primary-light);
    }

    .table-scroll-wrapper {
        width: 100%;
        overflow-x: auto;
    }

    .datagrid-table {
        width: 100%;
        border-collapse: collapse;
        text-align: left;
        font-size: 0.875rem;
    }

    .th-col {
        background: var(--bg-surface-subtle);
        padding: 0.75rem 1rem;
        font-weight: 600;
        font-size: 0.75rem;
        text-transform: uppercase;
        letter-spacing: 0.05em;
        color: var(--text-muted);
        border-bottom: 1px solid var(--border-color);
        user-select: none;
    }

    .th-col.sortable {
        cursor: pointer;
    }

    .th-col.sortable:hover {
        color: var(--text-main);
        background: var(--bg-surface-hover);
    }

    .th-content {
        display: flex;
        align-items: center;
        gap: 0.375rem;
    }

    .align-left { text-align: left; justify-content: flex-start; }
    .align-right { text-align: right; justify-content: flex-end; }
    .align-center { text-align: center; justify-content: center; }

    .sort-indicator {
        font-size: 0.6875rem;
        color: var(--primary);
    }

    .sort-idle {
        color: var(--text-faint);
    }

    .td-cell {
        padding: 0.75rem 1rem;
        border-bottom: 1px solid var(--border-color);
        color: var(--text-main);
    }

    .grid-row {
        transition: background-color 100ms;
    }

    .grid-row:hover {
        background-color: var(--bg-surface-hover);
    }

    .loading-cell, .empty-grid-cell {
        padding: 2rem;
        text-align: center;
    }

    .spinner-row {
        display: flex;
        align-items: center;
        justify-content: center;
        gap: 0.75rem;
        color: var(--text-muted);
        font-size: 0.875rem;
    }

    .spinner {
        width: 20px;
        height: 20px;
        border: 2.5px solid var(--border-color);
        border-top-color: var(--primary);
        border-radius: 50%;
        animation: spin 800ms linear infinite;
    }

    @keyframes spin {
        100% { transform: rotate(360deg); }
    }

    .datagrid-footer {
        display: flex;
        align-items: center;
        justify-content: space-between;
        padding: 0.75rem 1.25rem;
        background: var(--bg-surface-subtle);
        border-top: 1px solid var(--border-color);
        font-size: 0.8125rem;
        color: var(--text-muted);
        flex-wrap: wrap;
        gap: 1rem;
    }

    .pagination-controls {
        display: flex;
        align-items: center;
        gap: 1.5rem;
    }

    .page-size-selector {
        display: flex;
        align-items: center;
        gap: 0.5rem;
    }

    .page-size-select {
        padding: 0.25rem 0.5rem;
        background: var(--bg-surface);
        border: 1px solid var(--border-color);
        border-radius: var(--radius-sm);
        font-size: 0.8125rem;
        color: var(--text-main);
        outline: none;
    }

    .page-nav-btns {
        display: flex;
        align-items: center;
        gap: 0.75rem;
    }

    .nav-btn {
        padding: 0.25rem 0.75rem;
        background: var(--bg-surface);
        border: 1px solid var(--border-color);
        border-radius: var(--radius-sm);
        font-size: 0.8125rem;
        font-weight: 500;
        color: var(--text-main);
        cursor: pointer;
        transition: all 150ms;
    }

    .nav-btn:hover:not(:disabled) {
        background: var(--primary-focus);
        color: var(--primary);
    }

    .nav-btn:disabled {
        opacity: 0.4;
        cursor: not-allowed;
    }

    .page-indicator {
        font-size: 0.8125rem;
        font-weight: 500;
        color: var(--text-sub);
    }

    @media print {
        .no-print { display: none !important; }
        .datagrid-container { border: none; box-shadow: none; }
    }
</style>
