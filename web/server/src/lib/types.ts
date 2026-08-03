export interface Company {
    company_id?: string;
    guid: string;
    company_name: string;
    books_starting_from?: string;
    last_altered_id?: number;
    currently_open?: boolean;
    created_at?: string;
}

export interface TrialBalanceNode {
    id: string;
    name: string;
    parent?: string;
    is_ledger: boolean;
    opening_balance: number | string;
    opening_type: 'Dr' | 'Cr';
    debit_total: number | string;
    credit_total: number | string;
    closing_debit?: number | string;
    closing_credit?: number | string;
    closing_balance: number | string;
    closing_type: 'Dr' | 'Cr';
    children?: TrialBalanceNode[];
}

export interface PnLSectionItem {
    name: string;
    parent_group?: string;
    amount: number | string;
}

export interface PnLSection {
    section_name: string;
    total: number | string;
    items: PnLSectionItem[];
}

export interface PnLReport {
    sales_revenue: PnLSection;
    cost_of_goods_sold: PnLSection;
    gross_profit: number | string;
    indirect_expenses: PnLSection;
    net_profit: number | string;
}

export interface BalanceSheetReport {
    assets: { name: string; amount: number }[];
    total_assets: number;
    liabilities: { name: string; amount: number }[];
    total_liabilities: number;
    working_capital: number;
}

export interface LedgerItem {
    guid: string;
    name: string;
    parent: string;
    opening_balance: number | string;
    closing_balance: number | string;
    pan?: string;
}

export interface VoucherItem {
    guid: string;
    voucher_type: string;
    voucher_number: string;
    date: string;
    amount: number | string;
    party_ledger_name: string;
    narration?: string;
}

export interface AnomalyItem {
    id: string;
    title: string;
    description: string;
    severity: 'High' | 'Medium' | 'Low';
    category: 'GST' | 'TDS' | 'Benford' | 'Cash Limit';
    affected_record?: string;
    amount?: number | string;
}

export interface AIDigestResponse {
    digest?: string;
    executive_summary?: string;
    audit_risks?: string[];
    liquidity_insights?: string[];
    remediation_steps?: string[];
}

export interface SyncRunItem {
    id: number;
    run_token: string;
    company_id: string;
    run_type: string;
    started_at: string;
    finished_at?: string;
    status: 'running' | 'committed' | 'failed';
    rows_upserted?: number;
    rows_skipped?: number;
}
