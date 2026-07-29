<script lang="ts">
    interface Props {
        companyName?: string;
        booksStartDate?: string;
    }

    let { companyName = '', booksStartDate = '-' }: Props = $props();
</script>

<div class="panel">
    <h2 class="panel-title">Active Tally Company</h2>
    <div class="company-details">
        <div class="company-name">{companyName}</div>
        <div class="meta">Books Starting From: <strong class="font-mono">{booksStartDate}</strong></div>
    </div>
</div>

<style>
    .panel-title { font-size: 0.875rem; color: var(--text-muted); text-transform: uppercase; margin-bottom: 0.75rem; }
    .company-name { font-size: 1.25rem; font-weight: 700; color: var(--text-main); }
    .meta { font-size: 0.8125rem; color: var(--text-sub); margin-top: 0.25rem; }
</style>
