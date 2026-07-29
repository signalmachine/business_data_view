import { api, getJWTToken } from '$lib/api';
import { redirect } from '@sveltejs/kit';
import { base } from '$app/paths';
import type { LayoutLoad } from './$types';

export const ssr = false;

export const load: LayoutLoad = async ({ url }) => {
    // Auth route guard
    const isLoginPage = url.pathname.endsWith('/login');
    const token = getJWTToken();

    const healthRes = await api.health().catch(err => {
        console.error('Failed to load health:', err);
        return null;
    });

    const isDemo = healthRes?.demo_mode || false;

    if (!token && !isDemo && !isLoginPage && typeof window !== 'undefined') {
        throw redirect(307, `${base}/login`);
    }

    if (isLoginPage) {
        return { companies: [], health: healthRes, isAuthenticated: false, isDemo };
    }

    try {
        const compRes = await api.companies.list().catch(err => {
            console.error('Failed to load companies:', err);
            return { data: [] };
        });
        return { companies: compRes.data || [], health: healthRes, isAuthenticated: !!token, isDemo };
    } catch (err) {
        return { companies: [], health: healthRes, isAuthenticated: !!token, isDemo, error: err instanceof Error ? err.message : 'Initialization error' };
    }
};
