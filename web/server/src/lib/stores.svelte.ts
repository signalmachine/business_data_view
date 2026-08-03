import type { Company } from './types';

class AppState {
    activeCompanyId = $state<string>('');
    companies = $state<Company[]>([]);
    isOnline = $state<boolean>(true);
    selectedPeriod = $state<string>('FY 2024-25');
    fromDate = $state<string>('2024-04-01');
    toDate = $state<string>('2025-03-31');
    searchQuery = $state<string>('');

    get activeCompany(): Company | undefined {
        const getId = (c: Company) => c.company_id || c.guid;
        return this.companies.find(c => getId(c) === this.activeCompanyId) || (this.companies.length > 0 ? this.companies[0] : undefined);
    }

    setActiveCompany(id: string) {
        this.activeCompanyId = id;
    }

    setPeriod(period: string, from?: string, to?: string) {
        this.selectedPeriod = period;
        if (from) this.fromDate = from;
        if (to) this.toDate = to;
    }

    setCompanies(list: Company[]) {
        if (!list || list.length === 0) return;

        const getId = (c: Company) => c.company_id || c.guid;
        const isDifferent =
            this.companies.length !== list.length ||
            this.companies.some((c, i) => getId(c) !== getId(list[i]) || c.company_name !== list[i].company_name);

        if (isDifferent) {
            this.companies = list;
            if (!this.companies.some(c => getId(c) === this.activeCompanyId)) {
                this.activeCompanyId = getId(this.companies[0]);
            }
        }
    }

    syncFromURL(url: URL) {
        const companyIdParam = url.searchParams.get('company_id');
        const getId = (c: Company) => c.company_id || c.guid;
        if (companyIdParam && companyIdParam !== this.activeCompanyId && this.companies.some(c => getId(c) === companyIdParam)) {
            this.activeCompanyId = companyIdParam;
        }
        const fromParam = url.searchParams.get('from_date');
        const toParam = url.searchParams.get('to_date');
        if (fromParam) this.fromDate = fromParam;
        if (toParam) this.toDate = toParam;
    }
}

export const appState = new AppState();
