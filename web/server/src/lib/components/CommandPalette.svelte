<script lang="ts">
    import { onMount } from 'svelte';

    interface SearchItem {
        id: string;
        title: string;
        path: string;
        category: 'Statements' | 'Registers' | 'Audit & AI' | 'Admin' | 'Actions';
        description?: string;
    }

    interface Props {
        isOpen: boolean;
        onClose: () => void;
        onSelect: (item: SearchItem) => void;
    }

    let { isOpen, onClose, onSelect }: Props = $props();

    let searchText = $state('');
    let selectedIndex = $state(0);

    const searchableItems: SearchItem[] = [
        { id: 'home_dash', title: 'Executive Overview Dashboard', path: '/dashboard/overview', category: 'Statements', description: 'Executive sales, margins, and financial KPIs' },
        { id: 'reports_dash', title: 'Reports Dashboard', path: '/reports/dashboard', category: 'Statements', description: 'Central hub for financial statements and registers' },
        { id: 'analytics_dash', title: 'Analytics Dashboard', path: '/analytics/dashboard', category: 'Audit & AI', description: 'Compliance anomalies, GST/TDS, and pattern audits' },
        { id: 'ai_dash', title: 'AI Agent Dashboard', path: '/ai_agent/dashboard', category: 'Audit & AI', description: 'AI audit digests and financial risk insights' },
        { id: 'admin_dash', title: 'Admin Dashboard', path: '/admin/dashboard', category: 'Admin', description: 'Platform administration, companies, and sync health' },
        { id: 'tb', title: 'Trial Balance Statement', path: '/reports/trial_balance', category: 'Statements', description: 'Double-entry debit and credit verification statement' },
        { id: 'pnl', title: 'Profit & Loss Account', path: '/reports/pnl', category: 'Statements', description: 'Operating income, expenses, and net profit overview' },
        { id: 'bs', title: 'Balance Sheet', path: '/reports/balance_sheet', category: 'Statements', description: 'Assets, liabilities, and capital equity overview' },
        { id: 'day_book', title: 'Day Book Register', path: '/reports/day_book', category: 'Registers', description: 'Chronological accounting journal entries' },
        { id: 'cash_bank_books', title: 'Cash & Bank Books', path: '/reports/cash_bank_books', category: 'Registers', description: 'Bank accounts and cash-in-hand transaction ledger' },
        { id: 'sales_register', title: 'Sales Register', path: '/reports/sales_register', category: 'Registers', description: 'Revenue and sales invoice billing register' },
        { id: 'purchase_register', title: 'Purchase Register', path: '/reports/purchase_register', category: 'Registers', description: 'Procurement and supplier purchase bill register' },
        { id: 'ledgers', title: 'Ledger Explorer', path: '/reports/ledgers', category: 'Registers', description: 'Explore party ledgers, bank accounts, and balances' },
        { id: 'ledger_vouchers', title: 'Ledger Voucher Cards', path: '/reports/ledger_vouchers', category: 'Registers', description: 'Detailed debit and credit ledger card transactions' },
        { id: 'vouchers', title: 'Vouchers List', path: '/reports/vouchers', category: 'Registers', description: 'Detailed journal, sales, purchase, and payment entries' },
        { id: 'anomalies', title: 'Statutory Anomaly Feed', path: '/analytics/anomalies', category: 'Audit & AI', description: 'Automated tax and compliance risk audit feed' },
        { id: 'statutory', title: 'GST & TDS Statutory Audit', path: '/analytics/statutory', category: 'Audit & AI', description: 'Reconciliation for GST return filings and TDS deductions' },
        { id: 'patterns', title: 'Statistical Pattern Audits', path: '/analytics/patterns', category: 'Audit & AI', description: 'Benford law digit distribution & same-day reversal audit' },
        { id: 'ai-digest', title: 'AI Executive Audit Digest', path: '/ai_agent/digest', category: 'Audit & AI', description: 'AI-generated executive summary of financial health' },
        { id: 'ai-insights', title: 'AI Financial Risk Insights', path: '/ai_agent/insights', category: 'Audit & AI', description: 'Narrative commentary on company financial status' },
        { id: 'readiness', title: 'System Readiness Dashboard', path: '/dashboard/readiness', category: 'Admin', description: 'Tally connector status and sync queue readiness' },
        { id: 'sync-runs', title: 'Sync Health & Telemetry', path: '/admin/sync_runs', category: 'Admin', description: 'Inspect background Tally sync execution runs' },
        { id: 'companies', title: 'Company Access Control', path: '/admin/companies', category: 'Admin', description: 'Manage multi-tenant company bindings' }
    ];

    let filteredItems = $derived.by(() => {
        const q = searchText.trim().toLowerCase();
        if (!q) return searchableItems;
        return searchableItems.filter(item =>
            item.title.toLowerCase().includes(q) ||
            item.category.toLowerCase().includes(q) ||
            (item.description && item.description.toLowerCase().includes(q))
        );
    });

    function handleInput(e: Event) {
        const target = e.target as HTMLInputElement;
        searchText = target.value;
        selectedIndex = 0;
    }

    function handleKeydown(e: KeyboardEvent) {
        if (!isOpen) return;

        if (e.key === 'ArrowDown') {
            e.preventDefault();
            if (filteredItems.length > 0) {
                selectedIndex = (selectedIndex + 1) % filteredItems.length;
            }
        } else if (e.key === 'ArrowUp') {
            e.preventDefault();
            if (filteredItems.length > 0) {
                selectedIndex = (selectedIndex - 1 + filteredItems.length) % filteredItems.length;
            }
        } else if (e.key === 'Enter') {
            e.preventDefault();
            const target = filteredItems[selectedIndex];
            if (target) {
                onSelect(target);
            }
        } else if (e.key === 'Escape') {
            e.preventDefault();
            onClose();
        }
    }

    onMount(() => {
        window.addEventListener('keydown', handleKeydown);
        return () => window.removeEventListener('keydown', handleKeydown);
    });
</script>

{#if isOpen}
    <div class="cmd-backdrop" onclick={onClose} role="presentation">
        <div class="cmd-dialog" onclick={(e) => e.stopPropagation()} role="presentation">
            <div class="cmd-header">
                <svg class="cmd-search-icon" width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">
                    <circle cx="11" cy="11" r="8"/>
                    <path d="m21 21-4.35-4.35"/>
                </svg>
                <input
                    type="text"
                    class="cmd-input"
                    placeholder="Type a command or search statement... (↑↓ to navigate, Enter to launch)"
                    value={searchText}
                    oninput={handleInput}
                    autofocus
                />
                <span class="cmd-esc-badge">ESC</span>
            </div>

            <div class="cmd-body">
                {#if filteredItems.length === 0}
                    <div class="cmd-empty">No matching commands or statements found.</div>
                {:else}
                    {#each filteredItems as item, idx}
                        <button
                            type="button"
                            class="cmd-item {idx === selectedIndex ? 'selected' : ''}"
                            onclick={() => onSelect(item)}
                            onmouseenter={() => selectedIndex = idx}
                        >
                            <div class="cmd-item-left">
                                <span class="cmd-item-title">{item.title}</span>
                                {#if item.description}
                                    <span class="cmd-item-desc">{item.description}</span>
                                {/if}
                            </div>
                            <span class="cmd-item-cat">{item.category}</span>
                        </button>
                    {/each}
                {/if}
            </div>

            <div class="cmd-footer">
                <span><kbd>↑</kbd> <kbd>↓</kbd> Navigate</span>
                <span><kbd>↵</kbd> Select</span>
                <span><kbd>ESC</kbd> Close</span>
            </div>
        </div>
    </div>
{/if}

<style>
    .cmd-backdrop {
        position: fixed;
        inset: 0;
        background: rgba(15, 23, 42, 0.55);
        backdrop-filter: blur(4px);
        display: flex;
        align-items: flex-start;
        justify-content: center;
        padding-top: 6rem;
        z-index: 999;
    }

    .cmd-dialog {
        width: 100%;
        max-width: 600px;
        background: var(--bg-surface);
        border: 1px solid var(--border-color);
        border-radius: var(--radius-lg);
        box-shadow: 0 20px 40px -5px rgba(0, 0, 0, 0.2);
        overflow: hidden;
        display: flex;
        flex-direction: column;
    }

    .cmd-header {
        display: flex;
        align-items: center;
        gap: 0.75rem;
        padding: 0.875rem 1.25rem;
        border-bottom: 1px solid var(--border-color);
        background: var(--bg-surface-subtle);
    }

    .cmd-search-icon {
        color: var(--text-muted);
        flex-shrink: 0;
    }

    .cmd-input {
        flex: 1;
        border: none;
        outline: none;
        font-size: 0.9375rem;
        color: var(--text-main);
        background: transparent;
        font-family: inherit;
    }

    .cmd-esc-badge {
        font-size: 0.6875rem;
        font-family: var(--font-mono);
        color: var(--text-muted);
        background: var(--bg-surface);
        border: 1px solid var(--border-color);
        padding: 0.125rem 0.375rem;
        border-radius: var(--radius-sm);
    }

    .cmd-body {
        max-height: 360px;
        overflow-y: auto;
        padding: 0.5rem;
    }

    .cmd-empty {
        padding: 2rem;
        text-align: center;
        color: var(--text-muted);
        font-size: 0.875rem;
    }

    .cmd-item {
        display: flex;
        align-items: center;
        justify-content: space-between;
        width: 100%;
        padding: 0.75rem 1rem;
        border: none;
        background: transparent;
        border-radius: var(--radius-md);
        cursor: pointer;
        text-align: left;
        transition: background-color 100ms;
    }

    .cmd-item.selected, .cmd-item:hover {
        background-color: var(--primary-focus);
    }

    .cmd-item-left {
        display: flex;
        flex-direction: column;
        gap: 0.125rem;
    }

    .cmd-item-title {
        font-size: 0.875rem;
        font-weight: 600;
        color: var(--text-main);
    }

    .cmd-item.selected .cmd-item-title {
        color: var(--primary);
    }

    .cmd-item-desc {
        font-size: 0.75rem;
        color: var(--text-muted);
    }

    .cmd-item-cat {
        font-size: 0.6875rem;
        font-weight: 600;
        color: var(--text-sub);
        background: var(--bg-surface-subtle);
        border: 1px solid var(--border-color);
        padding: 0.125rem 0.5rem;
        border-radius: var(--radius-full);
        flex-shrink: 0;
        text-transform: uppercase;
        letter-spacing: 0.04em;
    }

    .cmd-footer {
        display: flex;
        align-items: center;
        gap: 1.5rem;
        padding: 0.5rem 1.25rem;
        background: var(--bg-surface-subtle);
        border-top: 1px solid var(--border-color);
        font-size: 0.75rem;
        color: var(--text-muted);
    }

    kbd {
        font-family: var(--font-mono);
        background: var(--bg-surface);
        border: 1px solid var(--border-color);
        border-radius: 3px;
        padding: 0.05rem 0.3rem;
        font-size: 0.6875rem;
        color: var(--text-sub);
    }
</style>
