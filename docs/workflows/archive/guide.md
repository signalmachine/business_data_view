# Workflow Documentation Standard & Preparation Guide

## 1. Purpose & Philosophy

A **workflow document** describes one coherent, tightly integrated unit of system behavior, end-to-end, in enough detail that a human reviewer or AI agent can audit, trace, and reason about changes without navigating the entire codebase at once.

### Why Workflow-Based Code Reviews?
Reviewing a monolithic codebase as a whole often causes cognitive overload: reviewers get confused across architectural layers and miss critical issues, broken parts, race conditions, or edge cases. By dividing the codebase into **individual, tightly scoped base units**, a reviewer can:
1. Select a single workflow document.
2. Read the Intent, Contract, and Mermaid sequence diagram to understand the flow within 5 minutes.
3. Perform a deep, step-by-step code review by tracing from file to file along the exact execution path.
4. Inspect database schema boundaries, transaction invariants, decimal precision rules, and known edge cases.
5. Execute targeted verification tests for that specific workflow unit.

This format favors **precision, safety, and traceability** over broad narrative summaries.

---

## 2. Umbrella Definition of "Workflow"

The term **"workflow"** is used as an umbrella concept for any coherent, reviewable unit of execution that produces a meaningful system outcome.

In this codebase, a workflow unit includes:
- **ETL Data Pipelines**: Master entity sync, voucher ingestion, tombstone sweeps.
- **Accounting & Multi-Source Engine**: Statement balance triggers, `apd/v3` paisa arithmetic, Stripe/Shopify webhooks.
- **Security & Multi-Tenant Foundations**: Bcrypt authentication, JWT sessions, RLS session context injection.
- **Reporting & Analytics**: Trial balance, P&L, daybooks, statutory tax compliance, Benford's law anomaly detection, AI digest generation.
- **CLI & Infrastructure Services**: Admin CLI provisioning, interactive SQL REPL diagnostic shells, Windows Service daemon management, server startup migrations (`iofs`), and admin observability portals.

> **Rule of Thumb:** Except for a few trivial helper functions or generic utilities, **every line of production code in the repository should belong to at least one workflow unit**.

---

## 3. Granularity & Scope

Divide workflows by **outcome and trigger**, not by codebase layer or developer ticket.

- **One clear trigger + one clear end state = One workflow document**.
- Distinct triggers or outcomes warrant separate workflow documents even if they share database tables or code files (e.g., *Double-Entry Voucher Ingestion* vs. *Multi-FY Voucher Tombstone Sweep*).
- Shared cross-cutting code (e.g., auth middleware, RLS helpers, `apd` decimal parsers) is documented within the workflow units that execute it and tagged as `shared` in code.

---

## 4. Tiering System

Workflows are classified into two tiers based on risk and complexity:

- **Tier 1 (Default)**: Routine master sync, operational reporting, analytics views, AI digest generation, local UI control panels, CLI diagnostics, and server infrastructure.
- **Tier 2 (High Risk & Strict Security)**: Monetary computations (`apd/v3`), PostgreSQL statement balance triggers, multi-tenant credential binding, password hashing, JWT authorization, RLS context injection, soft deletes, and interactive SQL query guards.

> *Note:* Tier 2 workflows MUST include an explicit **Transactions, Concurrency & Security Invariants** section detailing database isolation, mutex safety, decimal condition checks, and security guards.

---

## 5. Mandatory Document Structure (8-Section Standard)

Every workflow document MUST strictly adhere to the following 8-section layout:

### Section 1: Metadata & Classification
Contains Workflow ID, Title, Tier, Primary Category, Last Reviewed Date, and Codebase Tags (`// workflow: <tag>`).

### Section 2: Intent & Contract
- **2.1 Purpose & Intent**: Plain-language explanation of what the flow does.
- **2.2 Triggers**: Specific API endpoints, scheduled daemons, CLI commands, or UI events that launch the flow.
- **2.3 Expected End State**: Clear quantitative criteria detailing database state changes, DTO responses, or status updates upon completion.

### Section 3: Ordered Execution Trace
- **Mermaid Sequence Diagram**: Clean visual sequence diagram illustrating step-by-step participant interactions.
- **3.1 Step-by-Step Activity Across Files**: Sequential chronological list of file locations, line ranges (with clickable `file:///` links), function calls, and error handling branches.

### Section 4: Data Touched & Relational Schema
- Explicit enumeration of all PostgreSQL tables, views, columns, foreign keys, constraints, triggers, and JSON wire DTOs read or written.

### Section 5: Transactions, Concurrency & Security
- Details transaction boundaries (`pool.Begin`, `tx.Begin` savepoints), mutex locking (`syncStateMu`), RLS session injection (`SET LOCAL app.company_id`), CockroachDB `apd/v3` decimal condition flag checks (`cond.Any()`), and regex security guards.

### Section 6: Known Weak Points & Edge Cases
- Specific failure modes, watermark skews, memory limits, network timeouts, or fallback behaviors to inspect during review.

### Section 7: Tests & Verification
- Unit, integration, and E2E test files (`_test.go`) and build tags (`//go:build integration`) that exercise this workflow.

### Section 8: Related Workflows
- Interdependencies showing upstream data providers and downstream report consumers.

---

## 6. Code Base Tagging & Traceability

Production source files MUST be tagged with code comments linking them to their corresponding workflow documentation:

```go
// workflow: voucher-ingestion
```

- **Single-Workflow Files**: Tagged with their specific workflow tag.
- **Shared Utilities**: Tagged `// workflow: shared` and referenced explicitly in the Execution Trace of all consuming workflow documents.

---

## 7. Workflow Maintenance & Review Process

1. **Staleness Tracking**: The `Last Reviewed Date` in each document header tracks freshness. Workflow docs MUST be updated whenever function signatures, line paths, route paths, or execution steps change.
2. **Review Execution**: When reviewing a PR or conducting an architectural audit, pick the target workflow doc, trace its execution path file by file, verify its test coverage, and confirm that all invariants listed in Section 5 are preserved.
