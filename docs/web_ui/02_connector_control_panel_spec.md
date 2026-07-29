# Phase Specification: Desktop Connector Local Control Panel

This document defines the technical specification, UI architecture, navigation structure, and REST API integration for the **Desktop Connector Local Control Panel** (`web/connector`).

---

## 1. Scope & Objective

The Connector Control Panel is a lightweight web dashboard that runs locally on the desktop alongside Tally Prime.

- **Primary Goal:** Provide local accountants and IT administrators with visibility into Tally connection health, active company discovery, sync cursors (`last_alter_id`), live sync logs, and manual backfill execution.
- **Tech Stack:** Svelte 5 SPA built with Vite, sharing the master flat-panel design system tokens (`Inter` + `JetBrains Mono`, flat border panels, soft status badges).
- **Deployment Target:** Embedded directly into the `tally_connector.exe` binary via `//go:embed` from `web/connector/dist` and served locally on `http://127.0.0.1:9090`.

---

## 2. Navigation Architecture & UI Layout

The Desktop Control Panel aligns with the monorepo's 2-tier dual navigation design system, elevated for local industrial administration:

```
+---------------------------------------------------------------------------------------------------+
|  [Logo] Tally Connector  |  [Status: Tally Prime Connected]  [Cloud API: Online]  |  [Config Gear] |
+---------------------------------------------------------------------------------------------------+
| TOP CATEGORIES: (Overview)   [Watermarks]   [Sync Operations]   [Logs & Settings]                 |
+---------------------------------------------------------------------------------------------------+
| CONTEXTUAL SIDEBAR (200px)       | MAIN CONTROL WORKBENCH                                         |
| ▌ 📊 AlterID Cursors             | [Sync Watermarks Table / Live SSE Streamer / Control Buttons]  |
|   ⚡ Backfill Controls           |                                                                |
|   💻 Active SSE Logs             |                                                                |
+---------------------------------------------------------------------------------------------------+
```

### 2.1 Navigation Layout Flow & Ergonomics
- **Top Navigation Bar (`.top-nav`):** Top-level category tabs featuring subtle active background highlights (`rgba(79, 70, 229, 0.08)`), bold typography, and a crisp primary accent underline (`border-bottom: 2px solid var(--primary)`).
- **Contextual Left Sidebar (`.sidebar`):** Fixed 200px panel with elevated item active states. Active links feature a **left accent indicator bar (`border-left: 3px solid var(--primary)`)**, soft surface hover highlighting (`var(--bg-surface-hover)`), and dual-tone active icons.

### 2.2 Navigation Categories & Contextual Sub-Items

```ts
const connectorNav = [
    {
        id: 'overview',
        label: 'Overview',
        items: [
            { label: 'System Health', path: '/health', icon: '...' },
            { label: 'Active Company', path: '/company', icon: '...' }
        ]
    },
    {
        id: 'watermarks',
        label: 'Watermarks',
        items: [
            { label: 'AlterID Cursors', path: '/cursors', icon: '...' },
            { label: 'Master Statistics', path: '/stats', icon: '...' }
        ]
    },
    {
        id: 'operations',
        label: 'Sync Operations',
        items: [
            { label: 'Manual Backfill', path: '/backfill', icon: '...' },
            { label: 'Tombstone Sweep', path: '/tombstones', icon: '...' }
        ]
    },
    {
        id: 'logs',
        label: 'Logs & Settings',
        items: [
            { label: 'Live Log Stream', path: '/logs/stream', icon: '...' },
            { label: 'Local Configuration', path: '/settings', icon: '...' }
        ]
    }
];
```

---

## 3. Page & Component Structure

```
web/connector/src/
├── assets/
│   └── styles/
│       └── connector.css        # Shared flat-panel design system tokens & industrial dashboard styling
├── components/
│   ├── Header.svelte            # Brand logo, Tally local health badge, Cloud API connectivity status
│   ├── TopNav.svelte             # Major category tab bar
│   ├── ContextSidebar.svelte    # Contextual sub-item navigation sidebar (200px)
│   ├── StatusBanner.svelte      # Connection status gauges and latency metrics
│   ├── CompanyCard.svelte       # Currently open Tally company details & books start date
│   ├── CursorTable.svelte       # AlterID watermark table formatted with JetBrains Mono
│   ├── SyncControl.svelte       # Manual Backfill / Tombstone Sweep action panel
│   ├── LogStreamer.svelte       # Terminal-style scrolling SSE live sync log viewer
│   └── ConfigDrawer.svelte      # Settings drawer for Tally port (9000), Cloud URL, and API Key
├── lib/
│   └── connector_api.ts         # REST client fetching from http://127.0.0.1:9090/api
└── App.svelte                   # Main application layout shell
```

---

## 4. Shared Design System Integration

- **Flat Panel Cards:** Replaces dark/glass styling with crisp white cards (`#ffffff`), `1px` subtle borders (`#e5e7eb`), and soft shadow accents.
- **High-Density Data Display:** High-density tables (`CursorTable.svelte`) utilizing `JetBrains Mono` for `alter_id` counters and transaction totals.
- **Status Indicators:** Pill badges for Tally Prime XML status (`Connected` / `Disconnected`) and Cloud API handshake (`Online` / `Degraded`).
- **Live Terminal View:** Custom scrolling dark terminal panel (`LogStreamer.svelte`) for displaying real-time ingestion log messages streamed over Server-Sent Events (SSE).

---

## 5. Local API Endpoints & Operations

### 5.1 Status & Health Gauges
- `GET http://127.0.0.1:9090/api/status`: Polls local Tally XML port (`http://localhost:9000`) and Cloud API latency.

### 5.2 Watermark & Cursor Monitors
- `GET http://127.0.0.1:9090/api/cursors`: Returns table of last synchronized `alter_id` for vouchers, ledgers, stock items, groups, and godowns.

### 5.3 Operations & Execution Controls
- `POST http://127.0.0.1:9090/api/sync/trigger`: Triggers manual historical backfill run from company books start date (`STARTINGFROM`).
- `POST http://127.0.0.1:9090/api/tombstones/trigger`: Initiates GUID universe export to reconcile deleted records in Tally.
- `POST http://127.0.0.1:9090/api/config`: Updates local Connector API Key and Cloud Server URL.

### 5.4 Live Log Streamer
- `GET http://127.0.0.1:9090/api/logs/stream`: Server-Sent Events (SSE) endpoint delivering real-time batch counts, extraction sizes, transmission status, and backoff retries.

---

## 6. Local Web Server Binding (Go)

Go embedding implementation in `web/connector/embed.go`:
```go
package connectorui

import (
	"embed"
	"io/fs"
	"net/http"
)

//go:embed all:dist
var dist embed.FS

func FS() http.FileSystem {
	sub, err := fs.Sub(dist, "dist")
	if err != nil {
		return http.Dir("web/connector/dist")
	}
	return http.FS(sub)
}
```

Local web server binding in `cmd/tally_connector/ui.go`:
```go
package main

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"

	connectorui "business_data_view/web/connector"
)

func StartControlPanelServer(addr string) error {
	mux := http.NewServeMux()
	mux.Handle("/", http.FileServer(connectorui.FS()))

	// Local control panel endpoints
	mux.HandleFunc("GET /api/status", handleLocalStatus)
	mux.HandleFunc("GET /api/cursors", handleLocalCursors)
	mux.HandleFunc("POST /api/sync/trigger", handleLocalSyncTrigger)
	mux.HandleFunc("POST /api/tombstones/trigger", handleLocalTombstoneTrigger)
	mux.HandleFunc("POST /api/config", handleLocalConfigSave)
	mux.HandleFunc("GET /api/logs/stream", handleLocalLogStream)

	// Bind strictly to 127.0.0.1 for local desktop security
	log.Printf("[Control Panel]: Listening on http://127.0.0.1:%s", addr)
	return http.ListenAndServe("127.0.0.1:"+addr, mux)
}
```

