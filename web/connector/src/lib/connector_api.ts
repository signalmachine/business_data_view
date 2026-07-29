const BASE = '/api';

export interface APIResult {
    ok: boolean;
    status?: string;
    error?: string;
}

export async function fetchConnectorStatus() {
    try {
        const res = await fetch(`${BASE}/status`);
        if (!res.ok) throw new Error(`HTTP ${res.status}`);
        return await res.json();
    } catch {
        return {
            tally_connected: false,
            tally_url: 'http://localhost:9000',
            cloud_api_online: false,
            cloud_url: 'http://localhost:8080',
            active_company: 'Searching for Tally Prime...',
            books_start_date: '-'
        };
    }
}

export async function fetchCursors() {
    try {
        const res = await fetch(`${BASE}/cursors`);
        if (!res.ok) throw new Error(`HTTP ${res.status}`);
        return await res.json();
    } catch {
        return [];
    }
}

export async function triggerManualBackfill(): Promise<APIResult> {
    try {
        const res = await fetch(`${BASE}/sync/trigger`, { method: 'POST' });
        if (!res.ok) {
            return { ok: false, error: `HTTP ${res.status}: Failed to trigger backfill` };
        }
        return { ok: true, status: 'triggered' };
    } catch (err: any) {
        return { ok: false, error: err?.message || 'Network error triggering backfill' };
    }
}

export async function triggerTombstoneSweep(): Promise<APIResult> {
    try {
        const res = await fetch(`${BASE}/tombstones/trigger`, { method: 'POST' });
        if (!res.ok) {
            return { ok: false, error: `HTTP ${res.status}: Failed to trigger tombstone sweep` };
        }
        return { ok: true, status: 'triggered' };
    } catch (err: any) {
        return { ok: false, error: err?.message || 'Network error triggering sweep' };
    }
}

export async function saveConfig(config: { cloud_url?: string; api_key?: string; tally_port?: string }): Promise<APIResult> {
    try {
        const res = await fetch(`${BASE}/config`, {
            method: 'POST',
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify(config)
        });
        if (!res.ok) {
            return { ok: false, error: `HTTP ${res.status}: Failed to save configuration` };
        }
        return { ok: true, status: 'saved' };
    } catch (err: any) {
        return { ok: false, error: err?.message || 'Network error connecting to local daemon' };
    }
}
