<script lang="ts">
    interface Props {
        onExportCSV: () => void;
        onExportExcel: () => void;
        onPrintPDF?: () => void;
        disabled?: boolean;
    }

    let {
        onExportCSV,
        onExportExcel,
        onPrintPDF = () => window.print(),
        disabled = false
    }: Props = $props();
</script>

<div class="export-toolbar no-print">
    <button
        type="button"
        class="export-btn"
        onclick={onExportCSV}
        {disabled}
        title="Export Statement to CSV"
    >
        <svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
            <path d="M21 15v4a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-4"/>
            <polyline points="7 10 12 15 17 10"/>
            <line x1="12" y1="15" x2="12" y2="3"/>
        </svg>
        <span>CSV</span>
    </button>
    <button
        type="button"
        class="export-btn"
        onclick={onExportExcel}
        {disabled}
        title="Export Statement to Excel"
    >
        <svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
            <path d="M14 2H6a2 2 0 0 0-2 2v16a2 2 0 0 2 2h12a2 2 0 0 0 2-2V8z"/>
            <polyline points="14 2 14 8 20 8"/>
            <line x1="16" y1="13" x2="8" y2="13"/>
            <line x1="16" y1="17" x2="8" y2="17"/>
        </svg>
        <span>Excel</span>
    </button>
    <button
        type="button"
        class="export-btn"
        onclick={onPrintPDF}
        {disabled}
        title="Print Statement / Export PDF"
    >
        <svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
            <polyline points="6 9 6 2 18 2 18 9"/>
            <path d="M6 18H4a2 2 0 0 1-2-2v-5a2 2 0 0 1 2-2h16a2 2 0 0 1 2 2v5a2 2 0 0 1-2 2h-2"/>
            <rect x="6" y="14" width="12" height="8"/>
        </svg>
        <span>Print PDF</span>
    </button>
</div>

<style>
    .export-toolbar {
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

    .export-btn:hover:not(:disabled) {
        background-color: var(--primary-focus);
        color: var(--primary);
        border-color: var(--primary-light);
    }

    .export-btn:disabled {
        opacity: 0.5;
        cursor: not-allowed;
    }

    @media print {
        .no-print {
            display: none !important;
        }
    }
</style>
