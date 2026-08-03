<script lang="ts">
    import './assets/styles/connector.css';
    import Header from './components/Header.svelte';
    import TopNav from './components/TopNav.svelte';
    import ContextSidebar from './components/ContextSidebar.svelte';
    import StatusBanner from './components/StatusBanner.svelte';
    import CompanyCard from './components/CompanyCard.svelte';
    import CursorTable from './components/CursorTable.svelte';
    import SyncControl from './components/SyncControl.svelte';
    import LogStreamer from './components/LogStreamer.svelte';
    import ConfigDrawer from './components/ConfigDrawer.svelte';

    import { onMount } from 'svelte';
    import { fetchConnectorStatus, fetchCursors } from './lib/connector_api';

    let activeTab = $state('overview');
    let activeSubItem = $state('health');
    let isConfigOpen = $state(false);

    let status = $state<{
        tally_connected: boolean;
        tally_url: string;
        cloud_api_online: boolean;
        cloud_url: string;
        active_company: string;
        books_start_date: string;
        response_time_ms?: number;
    }>({
        tally_connected: false,
        tally_url: 'http://localhost:9000',
        cloud_api_online: false,
        cloud_url: 'http://localhost:8080',
        active_company: 'Searching for Tally Prime...',
        books_start_date: '-',
        response_time_ms: 0
    });

    let cursors = $state<any[]>([]);

    async function loadData() {
        try {
            const [st, cur] = await Promise.all([
                fetchConnectorStatus(),
                fetchCursors()
            ]);
            if (st) status = st;
            if (cur && Array.isArray(cur)) cursors = cur;
        } catch (err: any) {
            console.error('[Connector UI Status Sync Error]:', err);
        }
    }

    onMount(() => {
        loadData();
        const interval = setInterval(loadData, 5000);
        return () => clearInterval(interval);
    });

    function handleTabSelect(tabId: string) {
        activeTab = tabId;
        if (tabId === 'overview') activeSubItem = 'health';
        else if (tabId === 'watermarks') activeSubItem = 'cursors';
        else if (tabId === 'operations') activeSubItem = 'backfill';
        else if (tabId === 'logs') activeSubItem = 'stream';
    }

    function handleSubSelect(subId: string) {
        activeSubItem = subId;
    }
</script>

<div class="app-container">
    <Header
        tallyConnected={status.tally_connected}
        cloudOnline={status.cloud_api_online}
        onOpenConfig={() => isConfigOpen = true}
    />

    <TopNav
        {activeTab}
        onSelectTab={handleTabSelect}
    />

    <div class="app-body">
        <ContextSidebar
            activeCategory={activeTab}
            {activeSubItem}
            onSelectSubItem={handleSubSelect}
        />

        <main class="content">
            {#if activeTab === 'overview'}
                <StatusBanner
                    tallyURL={status.tally_url}
                    cloudURL={status.cloud_url}
                    latency={status.response_time_ms || 8}
                />
                <CompanyCard
                    companyName={status.active_company}
                    booksStartDate={status.books_start_date}
                />
                <CursorTable {cursors} />
            {:else if activeTab === 'watermarks'}
                <CursorTable {cursors} />
            {:else if activeTab === 'operations'}
                <SyncControl />
            {:else if activeTab === 'logs'}
                <LogStreamer />
            {/if}
        </main>
    </div>

    <ConfigDrawer
        isOpen={isConfigOpen}
        onClose={() => isConfigOpen = false}
    />
</div>
