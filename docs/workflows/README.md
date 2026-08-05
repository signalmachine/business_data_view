# Business Data View — Application Workflows Directory

This directory contains individual, end-to-end technical documentation for every application workflow in **Business Data View**.

Each workflow document follows the codebase workflow documentation standard defined in [`docs/workflows/documentation_guide/workflow_preparation_guide.md`](file:///D:/TALLY_PROJECTS/business_data_view/docs/workflows/documentation_guide/workflow_preparation_guide.md).

---

## 📚 Workflow Catalog Index

| ID | Workflow Document | Tier | Primary Category | Triggers & Entry Points | Key Security / Invariant Scope |
| :--- | :--- | :---: | :--- | :--- | :--- |
| **01** | [`01_company_discovery_and_credential_binding.md`](file:///D:/TALLY_PROJECTS/business_data_view/docs/workflows/01_company_discovery_and_credential_binding.md) | **Tier 2** | ETL & Master Ingestion | Daemon ticker / Tally Prime discovery; `POST /api/v1/masters/companies` | Credential auto-binding (`company_id IS NULL`), `tally_guid` deduplication, `X-Connector-API-Key` SHA-256 auth. |
| **02** | [`02_incremental_master_entity_sync.md`](file:///D:/TALLY_PROJECTS/business_data_view/docs/workflows/02_incremental_master_entity_sync.md) | **Tier 1** | ETL & Master Sync | Daemon sync ticker; `GET /api/v1/sync/status`, `POST /api/v1/masters/*` | Monotonic `alter_id` watermark advancement (`maxAlterID > currentCursor`), stream XML parsing, JSON batch ingestion. |
| **03** | [`03_double_entry_voucher_ingestion.md`](file:///D:/TALLY_PROJECTS/business_data_view/docs/workflows/03_double_entry_voucher_ingestion.md) | **Tier 2** | Accounting & Ingestion | Daemon voucher ticker; `POST /api/v1/vouchers` | Paisa precision (`apd/v3` condition checks), PostgreSQL statement-level double-entry balance triggers ($\sum\text{Dr}-\sum\text{Cr}=0$), single-statement line batching. |
| **04** | [`04_multi_fy_voucher_and_tombstone_sweep.md`](file:///D:/TALLY_PROJECTS/business_data_view/docs/workflows/04_multi_fy_voucher_and_tombstone_sweep.md) | **Tier 2** | Deletion & Audit Consistency | Daemon tombstone sweep daemon; `POST /api/v1/sync/tombstones` | Multi-FY GUID scanning, tenant-scoped soft deletes (`is_deleted = TRUE`), historical ledger audit preservation. |
| **05** | [`05_multi_source_financial_ingestion.md`](file:///D:/TALLY_PROJECTS/business_data_view/docs/workflows/05_multi_source_financial_ingestion.md) | **Tier 2** | Multi-Source Ingestion | Stripe / Shopify / Bank Feed webhooks or CSV ingestion | Multi-source event mapping, `apd/v3` decimal condition propagation, synthetic double-entry voucher generation. |
| **06** | [`06_user_authentication_and_jwt_session.md`](file:///D:/TALLY_PROJECTS/business_data_view/docs/workflows/06_user_authentication_and_jwt_session.md) | **Tier 2** | Auth & Security | Portal Login Form submission; `POST /api/v1/auth/login` | Bcrypt password hashing, JWT bearer token signing & claims, client-side `localStorage` session handling. |
| **07** | [`07_tenant_company_context_resolution.md`](file:///D:/TALLY_PROJECTS/business_data_view/docs/workflows/07_tenant_company_context_resolution.md) | **Tier 2** | Multi-Tenant Security | SPA Layout initialization (`+layout.svelte`); `GET /api/v1/companies` | Owner user scoping (`owner_user_id`), RLS session setup (`SET LOCAL app.company_id`), company selector context. |
| **08** | [`08_financial_statement_reporting.md`](file:///D:/TALLY_PROJECTS/business_data_view/docs/workflows/08_financial_statement_reporting.md) | **Tier 2** | Reporting & Accounting | User visits Trial Balance, P&L, or Balance Sheet routes | SQL view aggregation under RLS (`store.WithTenantTx`), `apd/v3` numeric precision scanning, Svelte 5 reactive `$derived` totals. |
| **09** | [`09_operational_registers_and_ledger_exploration.md`](file:///D:/TALLY_PROJECTS/business_data_view/docs/workflows/09_operational_registers_and_ledger_exploration.md) | **Tier 1** | Reporting & Exploration | User navigates Daybook, Registers, or Ledger Vouchers | Parameterized raw SQL date filtering under RLS, running balance calculations, frontend completeness triad. |
| **10** | [`10_monthly_balance_reconciliation_service.md`](file:///D:/TALLY_PROJECTS/business_data_view/docs/workflows/10_monthly_balance_reconciliation_service.md) | **Tier 2** | Accounting Integrity | Admin API call / service trigger; `POST /api/v1/admin/reconcile` | Monthly cumulative opening/closing ledger balance computation, `apd/v3` precision math, database summary upserts. |
| **11** | [`11_statutory_tax_compliance_and_anomaly_engine.md`](file:///D:/TALLY_PROJECTS/business_data_view/docs/workflows/11_statutory_tax_compliance_and_anomaly_engine.md) | **Tier 1** | Compliance & Audits | User opens Statutory Audits or Anomaly Detection pages | Payload pre-validation (`json.Valid`), SQL audit view queries (`analytics.*`), tax risk indicator rendering. |
| **12** | [`12_ai_agent_executive_audit_digest.md`](file:///D:/TALLY_PROJECTS/business_data_view/docs/workflows/12_ai_agent_executive_audit_digest.md) | **Tier 1** | AI & Insights | User clicks "Generate AI Executive Digest"; `POST /api/v1/ai/digest` | Request body limit (`1<<20`), OpenAI Go SDK Responses API (`github.com/openai/openai-go`), structured extraction DTOs. |
| **13** | [`13_admin_provisioning_and_cli.md`](file:///D:/TALLY_PROJECTS/business_data_view/docs/workflows/13_admin_provisioning_and_cli.md) | **Tier 2** | Administration & Security | CLI invocation (`cmd/admin create-user`, `cmd/admin create-connector-key`) | Bcrypt password hashing, SHA-256 credential hashing, embedded SQL migration runner (`iofs`). |
| **14** | [`14_interactive_sql_repl_diagnostic_shell.md`](file:///D:/TALLY_PROJECTS/business_data_view/docs/workflows/14_interactive_sql_repl_diagnostic_shell.md) | **Tier 2** | Diagnostic Tooling | CLI invocation (`cmd/repl -company=<uuid>`) | SQL query security guard regex with word boundaries (`\b...`), comment stripping, tenant RLS session enforcement. |
| **15** | [`15_desktop_control_panel_local_ui.md`](file:///D:/TALLY_PROJECTS/business_data_view/docs/workflows/15_desktop_control_panel_local_ui.md) | **Tier 1** | Desktop ETL UI | User visits local dashboard (`http://localhost:9090`) | Embedded Vite SPA server, local daemon HTTP endpoints, thread-safe sync state access (`syncStateMu`). |
| **16** | [`16_windows_service_daemon_lifecycle.md`](file:///D:/TALLY_PROJECTS/business_data_view/docs/workflows/16_windows_service_daemon_lifecycle.md) | **Tier 1** | Service Management | Administrator / SCM command (`service start`, `install`) | Windows SCM API integration, service control signals, graceful background worker context cancellation. |
| **17** | [`17_server_startup_migration_and_spa_hosting.md`](file:///D:/TALLY_PROJECTS/business_data_view/docs/workflows/17_server_startup_migration_and_spa_hosting.md) | **Tier 1** | Core Infrastructure | Cloud Core binary launch (`server.exe`) | Embedded `iofs` migration runner (`m.Up()`), single-binary SPA fallback file server, startup configuration guards. |
| **18** | [`18_admin_telemetry_and_sync_observability_portal.md`](file:///D:/TALLY_PROJECTS/business_data_view/docs/workflows/18_admin_telemetry_and_sync_observability_portal.md) | **Tier 1** | Admin Telemetry | Admin opens `/admin/sync-runs` or `/admin/system-logs` | Admin privilege context check (`is_admin = TRUE`), `tally.sync_runs` failure status survival outside rollback. |
| **19** | [`19_operational_health_and_db_diagnostic_utilities.md`](file:///D:/TALLY_PROJECTS/business_data_view/docs/workflows/19_operational_health_and_db_diagnostic_utilities.md) | **Tier 1** | Diagnostics | Monitor polls `GET /health` or DBA runs `scripts/*.go` | Non-mutating read-only DB diagnostic queries, pool ping health checks, double-entry invariant verification. |

---

## 🛠️ Document Tiering & Architecture Overview

Workflows are classified into two tiers according to system criticality and risk:

- **Tier 1 (Default)**: Workflows covering routine master synchronization, operational reporting, analytics views, AI digest generation, and local UI management.
- **Tier 2 (High Risk / Strict Security)**: Workflows handling monetary computations, PostgreSQL statement balance triggers, multi-tenant credential binding, password hashing, JWT authorization, RLS context injection, soft deletes, and interactive SQL REPL query guards.

---

## 🏷️ Standard Documentation Format

Each document contains:
1. **Header Metadata**: Intent, Trigger, End State, Tier, Last Reviewed Date, Covered Files.
2. **Intent & Contract**: Plain-language specification of inputs and outputs.
3. **Execution Trace**: Sequential step-by-step file & function flow with clickable links.
4. **Data Touched & Schema**: Relational database tables, columns, triggers, RLS policies, and wire DTOs.
5. **Transactions, Concurrency & Security**: Transaction boundaries, savepoint constraints, decimal condition checks (`apd/v3`), and security guards.
6. **Known Weak Points & Edge Cases**: Failure modes, watermark skews, type coercion pitfalls, and mitigation strategies.
7. **Tests & Verification**: Unit, integration, and E2E test files covering the flow.
8. **Related Workflows**: Interdependencies between flows.
