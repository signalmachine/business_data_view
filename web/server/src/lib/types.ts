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
    opening_balance: string;
    opening_type: string;
    debit_total: string;
    credit_total: string;
    closing_debit: string;
    closing_credit: string;
    closing_balance: string;
    closing_type: string;
    children?: TrialBalanceNode[];
}

export interface TrialBalanceResponse {
    nodes: TrialBalanceNode[];
    total_closing_debit: string;
    total_closing_credit: string;
    net_difference: string;
    is_balanced: boolean;
}

export interface PnLSectionItem {
    name: string;
    parent_group?: string;
    amount: string;
}

export interface PnLSection {
    section_name: string;
    total: string;
    items: PnLSectionItem[];
}

export interface PnLReport {
    sales_revenue: PnLSection;
    cost_of_goods_sold: PnLSection;
    gross_profit: string;
    indirect_expenses: PnLSection;
    net_profit: string;
}

export interface BalanceSheetReport {
    assets: { name: string; amount: string }[];
    total_assets: string;
    liabilities: { name: string; amount: string }[];
    total_liabilities: string;
    working_capital: string;
    is_balanced?: boolean;
    imbalance_amount?: string;
}

export interface LedgerItem {
    guid?: string;
    name: string;
    parent: string;
    opening_balance: number | string;
    closing_balance: number | string;
    pan?: string;
}

export interface VoucherItem {
    guid?: string;
    voucher_type: string;
    voucher_number: string;
    date: string;
    amount: number | string;
    party_ledger_name: string;
    narration?: string;
}

export interface DayBookEntry {
    voucher_guid: string;
    date: string;
    voucher_number: string;
    voucher_type: string;
    party_ledger_name: string;
    party_ledger_guid?: string;
    amount: string;
    narration?: string;
}

export interface CashBankBookEntry {
    voucher_guid: string;
    date: string;
    voucher_number: string;
    voucher_type: string;
    bank_cash_ledger: string;
    cash_flow_amount: string;
    line_narration?: string;
}

export interface LedgerVoucherEntry {
    ledger_guid: string;
    ledger_name: string;
    date: string;
    voucher_number: string;
    voucher_type: string;
    party_ledger_name: string;
    party_ledger_guid?: string;
    debit_amount: string;
    credit_amount: string;
    narration?: string;
}

export interface AnomalyItem {
    id?: string;
    title?: string;
    description: string;
    severity: 'HIGH' | 'MEDIUM' | 'LOW' | 'High' | 'Medium' | 'Low';
    category: string;
    affected_record?: string;
    amount?: number | string;
}

export interface BenfordDigit {
    ledger_name: string;
    first_digit: number;
    digit_occurrence: number;
    occurrence_percentage: number;
}

export interface SameDayReversal {
    original_voucher_guid: string;
    reversal_voucher_guid: string;
    date: string;
    ledger_name: string;
    amount: string;
}

export interface StructuredPayment {
    voucher_a: string;
    voucher_b: string;
    date_a: string;
    date_b: string;
    party_ledger_name: string;
    amount_a: string;
    amount_b: string;
    aggregate_amount: string;
}

export interface PatternAuditReport {
    benford_digits: BenfordDigit[];
    same_day_reversals: SameDayReversal[];
    structured_payments: StructuredPayment[];
}

export interface AIDigestResponse {
    digest?: string;
    insights?: string;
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
