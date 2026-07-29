import { api, getJWTToken } from '$lib/api';
import { redirect } from '@sveltejs/kit';
import { base } from '$app/paths';
import type { LayoutLoad } from './$types';

export const ssr = false;

export const load: LayoutLoad = async ({ url }) => {
    // Auth route guard
    const isLoginPage = url.pathname.endsWith('/login');
    const token = getJWTToken();

    if (!token && !isLoginPage && typeof window !== 'undefined') {
        throw redirect(307, `${base}/login`);
    }

    if (isLoginPage) {
        return { companies: [], health: null, isAuthenticated: false };
    }

    try {
        const compRes = await api.companies.list().catch(err => {
            console.error('Failed to load companies:', err);
            return { data: [] };
        });
        const healthRes = await api.health().catch(err => {
            console.error('Failed to load health:', err);
            return null;
        });
        return { companies: compRes.data || [], health: healthRes, isAuthenticated: !!token };
    } catch (err) {
        return { companies: [], health: null, isAuthenticated: !!token, error: err instanceof Error ? err.message : 'Initialization error' };
    }
};
