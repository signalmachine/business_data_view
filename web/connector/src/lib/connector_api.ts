const BASE = '/api';

export interface APIResult {
    ok: boolean;
    status?: string;
    error?: string;
}

export async function fetchConnectorStatus() {
    const res = await fetch(`${BASE}/status`);
    if (!res.ok) throw new Error(`HTTP ${res.status}: Failed to fetch connector status`);
    return await res.json();
}

export async function fetchCursors() {
    const res = await fetch(`${BASE}/cursors`);
    if (!res.ok) throw new Error(`HTTP ${res.status}: Failed to fetch sync cursors`);
    return await res.json();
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
