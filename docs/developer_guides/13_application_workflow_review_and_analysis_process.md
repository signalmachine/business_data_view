# 13: Application Workflow Review & Critical Audit Process

This guide documents the systematic forensic audit methodology used to analyze, trace, and stress-test application workflows in **Business Data View**. It provides future AI assistants, senior engineers, and security auditors with a repeatable, step-by-step framework to uncover latent edge cases, state inconsistencies, watermark skews, concurrency races, and performance bottlenecks across backend, database, ETL, and frontend boundaries.

---

## 🎯 Purpose & Scope of the Audit Process

Surface-level code reviews often fail to catch subtle failure modes that only emerge when multiple architectural layers interact under stress—such as a network retry during a database savepoint, partial batch rejections, or type coercion mismatches between wire DTOs and SQL queries. 

This process enforces **deep line-by-line verification** across every layer of a workflow, evaluating code against core engineering philosophy, database invariants, and multi-tenant security rules (`AGENTS.md`).

---

## 🔬 The 4-Phase Critical Audit Methodology

```
┌───────────────────────────────────────────────────────────────────┐
│ Phase 1: Entry Point & Composition Root Discovery                 │
│ Locate main.go, dependency injection, middleware, & route mounts   │
└─────────────────────────────────┬─────────────────────────────────┘
                                  │
                                  ▼
┌───────────────────────────────────────────────────────────────────┐
│ Phase 2: End-to-End File Activity Flow Tracing (->)               │
│ Trace sequential file chain from client to database & UI          │
└─────────────────────────────────┬─────────────────────────────────┘
                                  │
                                  ▼
┌───────────────────────────────────────────────────────────────────┐
│ Phase 3: Deep Line-by-Line Forensic Code Inspection               │
│ Stress-test 7 critical vulnerability vectors                      │
└─────────────────────────────────┬─────────────────────────────────┘
                                  │
                                  ▼
┌───────────────────────────────────────────────────────────────────┐
│ Phase 4: Vulnerability Matrix & Remediation Synthesis            │
│ Document observations with file paths, code snippets, & fixes     │
└───────────────────────────────────────────────────────────────────┘
```

---

### Phase 1: Entry Point & Composition Root Discovery

1. **Identify the Composition Root**:
   - Locate the starting point in `cmd/` (`cmd/server/main.go`, `cmd/tally_connector/main.go`, `cmd/admin/main.go`, `cmd/repl/main.go`).
2. **Map Infrastructure & Security Middleware**:
   - Trace database pool creation (`pgxpool.Pool`), migration initialization, and middleware wrappers (`auth.JWTAuthMiddleware`, `auth.ConnectorAuthMiddleware`).
3. **Locate Target Endpoint or Service Handler**:
   - Map URL routes or service tickers to specific handler functions in `internal/handler/` or `cmd/`.

---

### Phase 2: End-to-End File Activity Flow Tracing (`->`)

Construct an explicit sequential file path detailing how control flow and data structures pass across boundaries:

`[Client / Trigger File]` -> `[Transport / DTO File]` -> `[Middleware File]` -> `[Handler File]` -> `[Domain Service / Parser File]` -> `[Database Store File]` -> `[PostgreSQL Schema / Trigger]` -> `[Frontend UI File]`

*Example Flow Path*:
[`cmd/tally_connector/main.go`](file:///D:/TALLY_PROJECTS/business_data_view/cmd/tally_connector/main.go) -> [`internal/tallyxml/parser.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/tallyxml/parser.go) -> [`internal/tallywire/dto.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/tallywire/dto.go) -> [`cmd/server/main.go`](file:///D:/TALLY_PROJECTS/business_data_view/cmd/server/main.go) -> [`internal/auth/connector.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/auth/connector.go) -> [`internal/handler/ingestion.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/handler/ingestion.go) -> [`internal/store/voucher.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/store/voucher.go) -> PostgreSQL Database (`tally.vouchers`) -> [`web/server/src/routes/app/reports/daybook/+page.svelte`](file:///D:/TALLY_PROJECTS/business_data_view/web/server/src/routes/app/reports/daybook/+page.svelte)

---

### Phase 3: Deep Line-by-Line Forensic Code Inspection

Systematically audit the code across **7 critical vulnerability vectors**:

#### Vector 1: State & Cursor Watermark Skew
* **Check Question**: If item $N$ in a batch fails while item $N+1$ succeeds, does the cursor watermark advance past item $N$?
* **Verification Technique**: Inspect `maxAlterID` loop accumulators in handlers. Verify if cursor advancement can skip un-ingested records, causing permanent synchronization gaps.

#### Vector 2: Enum & Type Coercion Edge Cases
* **Check Question**: How are strings, enums, and short-codes parsed and matched?
* **Verification Technique**: Search for exact string comparisons (e.g. `side == "credit"`). Verify if alternative wire formats (e.g. `"cr"`, `"Cr"`, `"1"`, `"debit"`) trigger fallback branches that corrupt data logic or cause false validation rejections.

#### Vector 3: Entity Resolution & GUID Collisions
* **Check Question**: How are missing foreign keys or external IDs resolved?
* **Verification Technique**: Check `ResolveUUID` fallback logic. Verify if temporary UUID v5 hashes generated for auto-created entities clash when real master records are later ingested, causing split-entity reporting rows.

#### Vector 4: Transaction & Savepoint Safety
* **Check Question**: Are savepoints (`spTx := tx.Begin()`) managed cleanly without binary `CopyFrom` calls? Do telemetry updates survive rollbacks?
* **Verification Technique**:
  - Verify that `db.CopyFrom` is **never** executed inside savepoint transactions (Rule 1).
  - Verify that failure logging (e.g. `UPDATE sync_runs SET status='failed'`) runs directly against `*pgxpool.Pool` outside rolled-back transactions (Rule 8).
  - Confirm that read-only queries on RLS tables set `app.company_id` via `store.WithTenantTx` (Rule 1).

#### Vector 5: Paisa-Precision Decimal Arithmetic
* **Check Question**: Are all monetary operations strictly accurate without float conversion or swallowed parse errors?
* **Verification Technique**: Verify that CockroachDB `apd/v3` condition flags (`cond.Any()`) are inspected after *every* `SetString`, `NewFromString`, `Add`, or `Sub` call (Rule 5). Confirm PostgreSQL uses `NUMERIC(28,10)`.

#### Vector 6: Single-Statement Batching vs Loop Latency
* **Check Question**: Do database operations satisfy statement-level triggers and avoid N+1 network roundtrips?
* **Verification Technique**: Check if multi-line entities (e.g. voucher lines) are inserted via a single multi-row `INSERT` statement to avoid tripping `AFTER STATEMENT` debit=credit balance check triggers (`trg_voucher_balance_check_insert`) (Rule 10). Inspect child allocations for per-row `Exec` loop overhead.

#### Vector 7: Frontend Completeness Triad & Reactive Derivations
* **Check Question**: Does the UI handle loading, error, and data states properly without hardcoded static values?
* **Verification Technique**: Confirm that Svelte 5 components implement context-guarded `$effect` blocks (`if (!companyId) return;`), render loading skeletons and diagnostic error panels, and compute totals dynamically using `$derived` bindings (Rule 13, Rule 21).

#### Vector 8: Database Schema & Relational Contract Audit (Mandatory for DB-Touching Workflows)
* **Check Question**: If the workflow touches the database, does the schema (`migrations/*.sql`) support the data integrity, performance, and multi-tenant isolation assumptions of the application code?
* **Verification Technique**:
  - **Constraints & Indexes**: Audit `PRIMARY KEY`, `FOREIGN KEY ... ON DELETE CASCADE`, and `UNIQUE` constraints (e.g. `(company_id, tally_guid)`). Verify index coverage for query filter predicates.
  - **Data Types**: Confirm monetary columns use `NUMERIC(28,10)` (Rule 5).
  - **Triggers & Functions**: Inspect statement-level triggers (e.g. `trg_voucher_balance_check_*`) to ensure single-statement batch insertions do not trip false imbalance exceptions (Rule 10).
  - **Row-Level Security (RLS)**: Verify `ENABLE ROW LEVEL SECURITY` on tenant tables and confirm views include `WITH (security_invoker = true)` to prevent multi-tenant data leaks (Rule 39).

---

### Phase 4: Vulnerability Matrix & Remediation Synthesis

Document all observations in a standardized **Vulnerability Matrix** containing:
1. **Title & Summary**: High-level issue description.
2. **File Location & Line Range**: Precise file paths with clickable line range links.
3. **Code Mechanism Snippet**: Annotated snippet showing the vulnerable logic.
4. **Impact Analysis**: Operational or business risk (data loss, skipped records, false errors).
5. **Recommended Remediation**: Actionable code fix adhering to codebase standards.

---

## 📋 Standard Operating Procedure (SOP) for Audit Execution

Execute this checklist whenever reviewing an existing or newly introduced workflow:

```markdown
- [ ] 1. Identify the composition root in `cmd/` and trace route registration.
- [ ] 2. Map the complete sequential file path using `->` arrows.
- [ ] 3. Audit Database Schema (Mandatory for DB Workflows): Inspect table definitions, indexes, foreign keys, triggers, and RLS policies in migrations/*.sql.
- [ ] 4. Audit Cursor Monotonicity: Verify partial batch failure behavior.
- [ ] 5. Audit Data Types & Enums: Test short-codes, case sensitivity, and null fallbacks.
- [ ] 6. Audit Entity Resolution: Check UUID generation vs master upsert logic.
- [ ] 7. Audit Transactions & Savepoints: Ensure no CopyFrom in savepoints; verify telemetry rollback survival.
- [ ] 8. Audit Money Math: Verify apd/v3 condition flag checking on all decimal operations.
- [ ] 9. Audit SQL Statement Batching: Verify single multi-row INSERT statements for trigger compliance.
- [ ] 10. Audit Frontend Triad: Verify context guards, loading/error states, and $derived totals.
- [ ] 11. Compile Vulnerability Matrix with exact line links and code fixes.
```

