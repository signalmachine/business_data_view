<script lang="ts">
    import { appState } from '$lib/stores.svelte';

    interface Props {
        onChange?: () => void;
    }

    let { onChange }: Props = $props();

    const presets = [
        { label: 'FY 2024-25', from: '2024-04-01', to: '2025-03-31' },
        { label: 'FY 2023-24', from: '2023-04-01', to: '2024-03-31' },
        { label: 'FY 2025-26', from: '2025-04-01', to: '2026-03-31' },
        { label: 'All Time', from: '', to: '' }
    ];

    function handlePresetChange(e: Event) {
        const target = e.target as HTMLSelectElement;
        const val = target.value;
        const found = presets.find(p => p.label === val);
        if (found) {
            appState.setPeriod(found.label, found.from, found.to);
        } else if (val === 'Custom') {
            appState.setPeriod('Custom');
        }
        if (onChange) onChange();
    }

    function handleDateChange() {
        appState.setPeriod('Custom', appState.fromDate, appState.toDate);
        if (onChange) onChange();
    }
</script>

<div class="period-picker no-print">
    <div class="field-group">
        <label for="periodPreset" class="picker-label">Period:</label>
        <select
            id="periodPreset"
            class="picker-select"
            value={appState.selectedPeriod}
            onchange={handlePresetChange}
        >
            {#each presets as preset}
                <option value={preset.label}>{preset.label}</option>
            {/each}
            <option value="Custom">Custom Range</option>
        </select>
    </div>

    {#if appState.selectedPeriod === 'Custom' || appState.fromDate}
        <div class="date-inputs">
            <input
                type="date"
                class="picker-date"
                bind:value={appState.fromDate}
                onchange={handleDateChange}
                title="From Date"
            />
            <span class="sep">to</span>
            <input
                type="date"
                class="picker-date"
                bind:value={appState.toDate}
                onchange={handleDateChange}
                title="To Date"
            />
        </div>
    {/if}
</div>

<style>
    .period-picker {
        display: flex;
        align-items: center;
        gap: 0.75rem;
        background: var(--bg-surface);
        border: 1px solid var(--border-color);
        padding: 0.35rem 0.75rem;
        border-radius: var(--radius-md);
        font-size: 0.8125rem;
    }
    .field-group {
        display: flex;
        align-items: center;
        gap: 0.375rem;
    }
    .picker-label {
        font-weight: 500;
        color: var(--text-sub);
    }
    .picker-select {
        background: transparent;
        border: none;
        font-size: 0.8125rem;
        font-weight: 600;
        color: var(--primary);
        outline: none;
        cursor: pointer;
    }
    .date-inputs {
        display: flex;
        align-items: center;
        gap: 0.375rem;
        border-left: 1px solid var(--border-color);
        padding-left: 0.75rem;
    }
    .picker-date {
        padding: 0.2rem 0.4rem;
        background: var(--bg-surface-hover);
        border: 1px solid var(--border-color);
        border-radius: var(--radius-sm, 4px);
        font-size: 0.75rem;
        color: var(--text-main);
    }
    .sep {
        font-size: 0.75rem;
        color: var(--text-muted);
    }
    @media print {
        .no-print { display: none !important; }
    }
</style>
