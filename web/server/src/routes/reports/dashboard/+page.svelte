<script lang="ts">
    import { base } from '$app/paths';
    import { appState } from '$lib/stores.svelte';
    import Badge from '$lib/components/Badge.svelte';

    const companyName = $derived(appState.activeCompany?.company_name || 'Active Company');

    const reportCards = [
        { title: 'Trial Balance', desc: 'Double-entry debit and credit verification statement across ledger hierarchy', path: '/reports/trial_balance', cat: 'Financial Statements' },
        { title: 'Profit & Loss', desc: 'Operating revenue, cost of goods sold, operating expenses, and net income', path: '/reports/pnl', cat: 'Financial Statements' },
        { title: 'Balance Sheet', desc: 'Asset assets, liabilities, working capital, and shareholder equity', path: '/reports/balance_sheet', cat: 'Financial Statements' },
        { title: 'Day Book', desc: 'Chronological accounting journal transactions and voucher entries', path: '/reports/day_book', cat: 'Registers & Books' },
        { title: 'Cash & Bank Books', desc: 'Bank account ledgers, cash-in-hand transactions, and cash flow statement', path: '/reports/cash_bank_books', cat: 'Registers & Books' },
        { title: 'Sales Register', desc: 'Revenue invoices, billing summaries, and customer sales register', path: '/reports/sales_register', cat: 'Registers & Books' },
        { title: 'Purchase Register', desc: 'Procurement bills, vendor invoices, and supplier purchase register', path: '/reports/purchase_register', cat: 'Registers & Books' },
        { title: 'Ledger Explorer', desc: 'Master directory of party ledgers, bank accounts, and current balances', path: '/reports/ledgers', cat: 'Ledgers & Vouchers' },
        { title: 'Ledger Vouchers', desc: 'Detailed debit and credit ledger card transactions', path: '/reports/ledger_vouchers', cat: 'Ledgers & Vouchers' },
        { title: 'Vouchers List', desc: 'Searchable database of journal, payment, receipt, and sales vouchers', path: '/reports/vouchers', cat: 'Ledgers & Vouchers' }
    ];
</script>

<div class="page-container">
    <div class="page-header">
        <h1 class="page-title">Reports Dashboard</h1>
        <p class="page-subtitle">Central hub for statutory financial statements, registers, books, and ledger cards for {companyName}</p>
    </div>

    <div class="grid-cols-2">
        {#each reportCards as card}
            <a href="{base}{card.path}" class="panel report-card-link">
                <div class="panel-header" style="margin-bottom: 0.5rem;">
                    <span class="panel-title">{card.title}</span>
                    <Badge variant="info">{card.cat}</Badge>
                </div>
                <p class="card-desc">{card.desc}</p>
            </a>
        {/each}
    </div>
</div>

<style>
    .page-header { margin-bottom: 1.5rem; }
    .page-title { font-size: 1.5rem; font-weight: 700; }
    .page-subtitle { color: var(--text-muted); }
    .report-card-link { display: block; text-decoration: none; color: inherit; transition: transform 150ms ease, border-color 150ms ease; padding: 1.25rem; }
    .report-card-link:hover { transform: translateY(-2px); border-color: var(--primary); }
    .card-desc { color: var(--text-muted); font-size: 0.875rem; line-height: 1.5; margin-top: 0.5rem; }
</style>
