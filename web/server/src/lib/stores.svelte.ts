import type { Company } from './types';

class AppState {
    activeCompanyId = $state<string>('');
    companies = $state<Company[]>([]);
    isOnline = $state<boolean>(true);
    selectedPeriod = $state<string>('FY 2024-25');
    searchQuery = $state<string>('');

    get activeCompany(): Company | undefined {
        const getId = (c: Company) => c.company_id || c.guid;
        return this.companies.find(c => getId(c) === this.activeCompanyId) || (this.companies.length > 0 ? this.companies[0] : undefined);
    }

    setActiveCompany(id: string) {
        this.activeCompanyId = id;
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
    }
}

export const appState = new AppState();
