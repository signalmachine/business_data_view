<script lang="ts">
    interface Cursor {
        master_type: string;
        last_alter_id: number;
        record_count: number;
    }

    interface Props {
        cursors?: Cursor[];
    }

    let { cursors }: Props = $props();

    let displayCursors = $derived(cursors || []);
</script>

<div class="panel">
    <h2 class="table-title">Sync Watermarks & AlterID Cursors</h2>
    <table class="cursor-table">
        <thead>
            <tr>
                <th>Master / Voucher Collection</th>
                <th class="num-col">Last AlterID Cursor</th>
                <th class="num-col">Total Records</th>
            </tr>
        </thead>
        <tbody>
            {#each displayCursors as row}
                <tr>
                    <td class="font-semibold">{row.master_type}</td>
                    <td class="num-col font-mono">{row.last_alter_id.toLocaleString()}</td>
                    <td class="num-col font-mono">{row.record_count.toLocaleString()}</td>
                </tr>
            {/each}
        </tbody>
    </table>
</div>

<style>
    .table-title { font-size: 1rem; font-weight: 600; margin-bottom: 1rem; }
    .cursor-table { width: 100%; border-collapse: collapse; font-size: 0.8125rem; }
    th { background: var(--bg-surface-hover); padding: 0.625rem; border-bottom: 1px solid var(--border-color); text-align: left; font-size: 0.6875rem; text-transform: uppercase; color: var(--text-muted); }
    td { padding: 0.625rem; border-bottom: 1px solid var(--border-color); color: var(--text-sub); }
    .num-col { text-align: right; }
</style>
