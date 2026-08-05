import { base } from '$app/paths';
import type {
    Company,
    TrialBalanceNode,
    TrialBalanceResponse,
    PnLReport,
    BalanceSheetReport,
    LedgerItem,
    VoucherItem,
    DayBookEntry,
    CashBankBookEntry,
    LedgerVoucherEntry,
    AnomalyItem,
    PatternAuditReport,
    AIDigestResponse,
    SyncRunItem
} from './types';

export type { SyncRunItem };

const BASE = '/api';

export function getJWTToken(): string {
    if (typeof window !== 'undefined') {
        return localStorage.getItem('jwt_token') || '';
    }
    return '';
}

async function request<T>(path: string, options: RequestInit = {}): Promise<T> {
    const headers = new Headers(options.headers || {});
    const token = getJWTToken();
    if (token) {
        headers.set('Authorization', `Bearer ${token}`);
    }
    if (!headers.has('Content-Type') && options.body && typeof options.body === 'string') {
        headers.set('Content-Type', 'application/json');
    }

    const response = await fetch(`${BASE}${path}`, {
        ...options,
        headers
    });

    if (!response.ok) {
        if (response.status === 401 && typeof window !== 'undefined') {
            localStorage.removeItem('jwt_token');
            if (!window.location.pathname.endsWith('/login')) {
                window.location.href = `${base}/login`;
            }
        }
        let errorMsg = `HTTP ${response.status}: ${response.statusText}`;
        try {
            const errJson = await response.json();
            if (errJson && errJson.error) {
                errorMsg = errJson.error;
            }
        } catch {
            // Ignore non-JSON error body
        }
        throw new Error(errorMsg);
    }

    return response.json();
}

export interface StatutorySummary {
    cgst_output: number;
    cgst_itc: number;
    sgst_output: number;
    sgst_itc: number;
    igst_output: number;
    igst_itc: number;
    tds_sections: { section: string; rate: string; deposited: number }[];
}

export interface OverviewMetrics {
    sales_revenue: number | string;
    gross_margin: number;
    net_profit: number | string;
    anomalies_count: number;
    recent_vouchers: VoucherItem[];
}

export const api = {
    auth: {
        login: (email: string, password: string) =>
            request<{ status: string; token: string; user_id: string }>('/v1/auth/login', {
                method: 'POST',
                body: JSON.stringify({ email, password })
            }),
        status: () => request<{ demo_mode: boolean; dev_mode: boolean }>('/v1/auth/status')
    },
    health: () => request<{ status: string; pool_connections?: number; alter_id?: number; demo_mode?: boolean }>('/v1/health'),
    companies: {
        list: () => request<{ data: Company[] }>('/v1/companies')
    },
    reports: {
        trialBalance: (companyId?: string, hideZero?: boolean, fromDate?: string, toDate?: string) =>
            request<TrialBalanceResponse>(
                `/v1/reports/trial-balance?company_id=${companyId || ''}${hideZero ? '&hide_zero=true' : ''}${fromDate ? `&from_date=${fromDate}` : ''}${toDate ? `&to_date=${toDate}` : ''}`
            ),
        pnl: (companyId?: string, fromDate?: string, toDate?: string) =>
            request<PnLReport>(`/v1/reports/pnl?company_id=${companyId || ''}${fromDate ? `&from_date=${fromDate}` : ''}${toDate ? `&to_date=${toDate}` : ''}`),
        balanceSheet: (companyId?: string, toDate?: string) =>
            request<BalanceSheetReport>(`/v1/reports/balance-sheet?company_id=${companyId || ''}${toDate ? `&to_date=${toDate}` : ''}`),
        dayBook: (companyId?: string) =>
            request<{ data: DayBookEntry[] }>(`/v1/reports/daybook${companyId ? `?company_id=${companyId}` : ''}`),
        cashBankBooks: (companyId?: string) =>
            request<{ data: CashBankBookEntry[] }>(`/v1/reports/cash-bank-books${companyId ? `?company_id=${companyId}` : ''}`),
        salesRegister: (companyId?: string) =>
            request<{ data: DayBookEntry[] }>(`/v1/reports/sales-register${companyId ? `?company_id=${companyId}` : ''}`),
        purchaseRegister: (companyId?: string) =>
            request<{ data: DayBookEntry[] }>(`/v1/reports/purchase-register${companyId ? `?company_id=${companyId}` : ''}`),
        ledgerVouchers: (companyId?: string, ledger?: string) =>
            request<{ data: LedgerVoucherEntry[] }>(`/v1/reports/ledger-vouchers${companyId ? `?company_id=${companyId}${ledger ? `&ledger=${encodeURIComponent(ledger)}` : ''}` : ''}`),
        ledgers: (companyId?: string) =>
            request<{ data: LedgerItem[] }>(`/v1/reports/ledgers${companyId ? `?company_id=${companyId}` : ''}`),
        vouchers: (companyId?: string) =>
            request<{ data: VoucherItem[] }>(`/v1/reports/vouchers${companyId ? `?company_id=${companyId}` : ''}`)
    },
    analytics: {
        anomalies: (companyId?: string) => 
            request<{ data: AnomalyItem[] }>(`/v1/anomalies${companyId ? `?company_id=${companyId}` : ''}`),
        statutory: (companyId?: string) =>
            request<StatutorySummary>(`/v1/analytics/statutory${companyId ? `?company_id=${companyId}` : ''}`),
        patterns: (companyId?: string) =>
            request<PatternAuditReport>(`/v1/analytics/patterns${companyId ? `?company_id=${companyId}` : ''}`)
    },
    aiAgent: {
        digest: (companyId?: string, anomalyJson?: string) =>
            request<AIDigestResponse>('/v1/ai/digest', {
                method: 'POST',
                body: JSON.stringify({ company_id: companyId, anomaly_json: anomalyJson })
            }),
        insights: (companyId?: string) =>
            request<{ insights: string; status: string }>(`/v1/ai/insights${companyId ? `?company_id=${companyId}` : ''}`, {
                method: 'POST'
            })
    },
    dashboard: {
        overview: (companyId?: string) =>
            request<OverviewMetrics>(`/v1/dashboard/overview${companyId ? `?company_id=${companyId}` : ''}`)
    },
    admin: {
        syncRuns: () => request<{ data: SyncRunItem[] }>('/v1/admin/sync-runs'),
        healthExtended: () =>
            request<{
                status: string;
                pool_connections: number;
                idle_connections: number;
                max_connections: number;
                alter_id: number;
                connector_credential_exists: boolean;
            }>('/v1/admin/health'),
        generateCredential: (companyId?: string) =>
            request<{ status: string; credential_id: string; company_id: string; api_key: string }>('/v1/admin/credentials', {
                method: 'POST',
                body: JSON.stringify({ company_id: companyId })
            })
    }
};
