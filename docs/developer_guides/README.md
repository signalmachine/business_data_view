# Business Data View — Master Developer Guides

Welcome to the comprehensive developer documentation suite for **Business Data View**. This collection of guides provides new and existing software engineers, database engineers, security auditors, and system administrators with a complete, end-to-end technical understanding of the application architecture, domain models, sync engines, security guarantees, frontend frameworks, and developer workflows.

---

## 📚 Master Index of Developer Guides

| # | Guide Title | Primary Scope & Focus |
| :--- | :--- | :--- |
| **01** | [01: Running & Operating the Application](01_running_and_operating_application.md) | Operational setup, fresh DB initialization, bootstrapping, first sync, multi-tenant onboarding, Windows Service management, REPL CLI usage. |
| **02** | [02: Architecture & Design Philosophy](02_architecture_and_design_philosophy.md) | High-level system architecture, monorepo layout, Go engineering philosophy, component boundaries, end-to-end data flow, major technical trade-offs. |
| **03** | [03: Database Schema & Domain Model](03_database_schema_and_domain_model_v2.md) | PostgreSQL relational schema (`tally`, `reports`, `analytics`), migrations (`0001`-`0010`), entity relationships, `DBTX` interface pattern, statement-level balance triggers, child allocation tables, RLS policies. |
| **04** | [04: Money Handling & Paisa-Precision Arithmetic](04_money_handling_and_paisa_precision_arithmetic.md) | CockroachDB `apd/v3` arbitrary-precision decimal math in Go, `NUMERIC(28,10)` in SQL, strict condition flag validation, double-entry arithmetic invariants, multi-source ingestion. |
| **05** | [05: Tally Prime XML Sync Engine](05_tally_xml_sync_engine.md) | Desktop Courier ETL architecture (`cmd/tally_connector`), TDL XML request generation, memory-bounded streaming parser (`internal/tallyxml`), `AlterID` watermarking, tombstone deletion sweeps, auto-discovery & binding. |
| **06** | [06: Multi-Tenant Isolation & Security](06_multi_tenant_isolation_and_security.md) | Owner scoping (`user_id`), PostgreSQL Row-Level Security (`app.company_id`), `store.WithTenantTx`, JWT authentication, Connector API Key hashing (`crypto/rand`, SHA-256), `X-Company-GUID` header verification, Denial of Service (CWE-400) body limits. |
| **07** | [07: API Design & Wire Contracts](07_api_design_and_wire_contracts.md) | Cloud Core REST API reference (`cmd/server`), JSON DTO wire payloads (`internal/tallywire`), authentication headers, HTTP status code semantics, request body size limits (`POST /api/v1/vouchers`). |
| **08** | [08: Financial Reporting & Compliance Engine](08_financial_reporting_and_compliance_engine.md) | Statutory reporting SQL views (`reports.trial_balance`, `reports.pnl`, `reports.balance_sheet`), Monthly balance reconciliation service (`internal/service`), Compliance anomaly views (`analytics.*`), Vertex AI LLM Audit Digest (`POST /api/v1/ai/digest`). |
| **09** | [09: Frontend Architecture & Web UI](09_frontend_architecture_and_web_ui.md) | Dual web application frontends: Server Reporting Portal (`web/server`, SvelteKit static SPA embedded via `//go:embed`) and Connector Control Panel (`web/connector`, Vite SPA at `:9090`). Svelte 5 Runes ($state, $derived, $effect), context-guarded API effects, route guards, Global 401 interceptors, SvelteKit base path handling (`$app/paths`). |
| **10** | [10: Testing, Quality & Developer Tooling](10_testing_quality_and_developer_tooling.md) | Testing architecture & build tags (`unit`, `//go:build integration`, `//go:build e2e`), live Tally Prime sync testing (`tests/live`), Go race detector compliance (`go test -race`), Admin CLI (`cmd/admin`), REPL diagnostic shell (`cmd/repl`), database diagnostic scripts (`scripts/check_*`). |
| **11** | [11: Multi-Source Ingestion & AI Agent Integration](11_multi_source_ingestion_and_ai_agent.md) | Non-Tally multi-source ingestion pipelines (`internal/multisource` for Stripe, Shopify, Bank feeds), synthetic double-entry voucher generation, Google Go ADK v2 agent architecture (`internal/agent`), Vertex AI Gemini client setup, custom agent tool definitions, and executive audit digest generation. |
| **12** | [12: Application Workflows & Workflow Modification Guide](12_updating_application_workflows.md) | Composition roots (`cmd/` main entry points), end-to-end workflow tracing (ingestion, sync, auth, financial reporting), step-by-step developer guides for updating/extending workflows, safety invariants checklist. |
| **13** | [13: Application Workflow Review & Critical Audit Process](13_application_workflow_review_and_analysis_process.md) | Forensic 4-Phase audit methodology, 7 vulnerability vectors (watermark skew, enum coercion, UUID collisions, savepoint safety, decimal precision, query batching, UI triad), reusable SOP checklist. |

---

## 🎯 Recommended Onboarding Path for New Developers

1. **Step 1:** Read **Guide 01** to set up a local development environment and run the application against PostgreSQL.
2. **Step 2:** Read **Guide 02 & Guide 03** to understand the monorepo architecture, Go engineering philosophy, and PostgreSQL relational data model.
3. **Step 3:** Read **Guide 04 & Guide 05** if working on core ledger ingestion, double-entry balance validation, or Tally Prime XML sync logic.
4. **Step 4:** Read **Guide 06 & Guide 07** if building or modifying Cloud Core REST API endpoints or auth middleware.
5. **Step 5:** Read **Guide 08 & Guide 09** if working on statutory reporting, financial analytics, AI audit digests, or Svelte 5 web frontends.
6. **Step 6:** Read **Guide 10** before submitting code changes to run unit tests, database integration tests, and race detector checks.
7. **Step 7:** Read **Guide 11** if building non-Tally integrations (Stripe, Shopify, Bank feeds) or extending the Google Go ADK v2 Vertex AI LLM audit digest agent.
8. **Step 8:** Read **Guide 12** when modifying or adding new end-to-end application workflows across backend, frontend, or ETL components.
9. **Step 9:** Read **Guide 13** before performing architectural code reviews, auditing workflows, or stress-testing complex application components.
