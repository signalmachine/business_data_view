# Workflow Documentation Standard & Preparation Guide — v2

> **Supersedes**: `workflow_preparation_guide.md` (v1)
> **Last Updated**: 2026-08-05
> **Why v2?** This guide was revised after two workflow documents (`01_company_discovery_and_credential_binding`, `02_incremental_master_entity_sync`) were subjected to full end-to-end code reviews. **Seven** categories of recurring failures were identified across both docs. This version adds concrete authoring rules designed to prevent those failures.

---

## 1. Purpose & Philosophy

A **workflow document** describes one coherent, tightly integrated unit of system behavior — end-to-end — in enough detail that a reviewer or AI agent can audit, trace, and reason about the code without navigating the entire codebase blind.

### Why Workflow-Based Code Reviews?

Reviewing a monolithic codebase as a whole causes cognitive overload: reviewers miss race conditions, edge cases, and broken invariants buried across architectural layers. By dividing the system into **tightly scoped workflow units**, a reviewer can:

1. Read the Intent, Mermaid diagram, and key invariants in 5 minutes to get oriented.
2. Trace the exact execution path file-by-file using the doc's links and function names.
3. Verify schema constraints and transaction boundaries with a specific checklist.
4. Confirm test coverage for this exact workflow unit.

This format favors **precision, safety, and traceability** over broad narrative summaries.

### The Two Jobs of a Workflow Document

A workflow doc must serve two distinct consumers equally well:

| Consumer | Job | Success Criterion |
| :--- | :--- | :--- |
| **Code Reviewer / AI Agent** | Navigate to the right code quickly and know what to verify | Every function, file, and SQL table referenced in the doc should be findable in < 30 seconds |
| **Developer Building / Debugging** | Understand the exact runtime behavior without reading all the code | Every factual claim in the doc should be verifiable against the code and produce the same answer |

**A doc that helps reviewers but misleads developers is only half-done.**

---

## 2. Umbrella Definition of "Workflow"

The term **"workflow"** is an umbrella concept for any coherent, reviewable unit of execution that produces a meaningful system outcome.

In this codebase, a workflow unit includes:
- **ETL Data Pipelines**: Master entity sync, voucher ingestion, tombstone sweeps.
- **Accounting & Multi-Source Engine**: Statement balance triggers, `apd/v3` paisa arithmetic, Stripe/Shopify webhooks.
- **Security & Multi-Tenant Foundations**: Bcrypt authentication, JWT sessions, RLS session context injection.
- **Reporting & Analytics**: Trial balance, P&L, daybooks, statutory tax compliance, Benford's law anomaly detection, AI digest generation.
- **CLI & Infrastructure Services**: Admin CLI provisioning, interactive SQL REPL, Windows Service daemon management, server startup migrations, and admin observability portals.

> **Rule of Thumb:** Every line of production code should belong to at least one workflow unit.

---

## 3. Granularity & Scope

Divide workflows by **outcome and trigger**, not by codebase layer or developer ticket.

- **One clear trigger + one clear end state = One workflow document.**
- Distinct triggers warrant separate documents even if they share tables or files.
- Shared cross-cutting code (auth middleware, RLS helpers, `apd` parsers) is documented within each workflow that uses it and tagged `// workflow: shared`.

---

## 4. Tiering System

| Tier | Description |
| :--- | :--- |
| **Tier 1** | Routine master sync, operational reporting, analytics views, AI digest generation, local UI, CLI diagnostics, server infrastructure. |
| **Tier 2** | Monetary computations (`apd/v3`), PostgreSQL balance triggers, multi-tenant credential binding, password/JWT auth, RLS injection, soft deletes, SQL query guards. |

> Tier 2 workflows **MUST** include an explicit Transactions, Concurrency & Security Invariants section.

---

## 5. Mandatory Document Structure (8-Section Standard)

Every workflow document MUST follow this layout in order. Sections may not be omitted.

### Section 1: Metadata & Classification
`Workflow ID`, `Title`, `Tier`, `Primary Category`, `Last Reviewed Date`, `Covered Code Base Tags`.

### Section 2: Intent & Contract

**2.1 Purpose & Intent** — Plain-language explanation of what the flow does.

**2.2 Triggers** — Specific API endpoints, daemons, CLI commands, or UI events.
> ⚠️ **AUTHORING RULE**: Only list triggers that are **actually implemented and reachable in the running system**. If a trigger is stubbed, returns HTTP 501, or is planned-but-not-built, mark it explicitly: `(not yet implemented — returns HTTP 501)`. Never list a planned feature as a current trigger without this qualification.

**2.3 Expected End State** — Quantitative criteria: which tables change, what HTTP response is returned, what status updates occur.

---

### Section 3: Ordered Execution Trace

#### Mermaid Sequence Diagram

A clean visual sequence diagram showing step-by-step participant interactions.

> ⚠️ **AUTHORING RULE — Verify Every Message Label**: Every arrow label in the diagram must reflect the **actual JSON/XML shape** that flows across the wire, not an idealized or simplified version. Before finalizing the diagram:
> - Look at the actual handler response encoding (`json.NewEncoder(w).Encode(...)`) and confirm the field names.
> - Look at the actual request body struct the client constructs and confirm the payload structure.
> - If the endpoint is called in a loop (e.g., once per record type), show a `loop` block in the diagram — do not collapse N calls into one arrow.

#### 3.1 Step-by-Step Activity Across Files

A sequential, chronological list of file locations, line ranges (with clickable `file:///` links), function calls, and error handling branches.

> ⚠️ **AUTHORING RULE — Accuracy Over Aspiration**: Describe what the code **actually does**, not what it should do or what was intended. Common traps:
>
> | Common Inaccuracy | How to Verify |
> | :--- | :--- |
> | Claiming "streams XML" when the code does `xml.Unmarshal(fullBuffer)` | Check the actual function signature: does it take `[]byte` or `io.Reader`? |
> | Claiming "batch-flushes records" when all records are sent in one POST | Check if there is a `batchSize` constant and a flush loop in the connector |
> | Claiming cursor status returns a multi-type map | Check the actual `json.NewEncoder(w).Encode(...)` call in the handler |

---

### Section 4: Data Touched & Relational Schema

Explicit enumeration of all PostgreSQL tables, columns, constraints, triggers, and JSON wire DTOs read or written.

> ⚠️ **AUTHORING RULE — Schema Must Span All Migrations**: Do not describe the schema only from `0001_init.up.sql`. If columns are added by later migrations (`0012_...`, `0015_...`), the schema table MUST:
> 1. List **all columns** that the production code reads or writes (not just what the base migration creates).
> 2. Annotate each column that was added by a non-base migration with: `(Added in migration: N_name.up.sql)`.
> 3. List `deleted_at`, `is_deleted`, and soft-delete columns even if they are not directly written by the workflow — they affect tombstone and RLS behavior.

**Column checklist before publishing** — for each table listed, verify these columns against the actual store functions:

```
[ ] Every column in the store INSERT list is present in the migration
[ ] Every column in the ON CONFLICT DO UPDATE SET list is present in the migration
[ ] Soft-delete columns (is_deleted, deleted_at) are listed
[ ] Primary key type matches (UUID vs BIGSERIAL vs IDENTITY)
[ ] Timestamp column names match (occurred_at vs created_at vs synced_at)
```

---

### Section 5: Transactions, Concurrency & Security

Transaction boundaries, mutex locking, RLS session injection, `apd/v3` decimal condition checks, and security guards.

**Required sub-items for every workflow involving database writes**:

| Sub-Item | Applies To | What to Document |
| :--- | :--- | :--- |
| **Transaction pattern** | All | `pool.Begin` vs `store.WithTenantTx` vs savepoint loop; which one and why |
| **`set_config` injection** | All RLS-protected tables | Does the handler inject `app.company_id` before any write? In which transaction scope? |
| **Multi-tenant SQL scoping** | All write paths | Does every `UPDATE`/`DELETE` have an explicit `WHERE company_id = $N` or `WHERE owner_user_id = $N`? No unscoped writes permitted. |
| **Telemetry write scope** | Workflows with audit logging | Does the audit write (`sync_runs`, audit log) use `pool.Exec` (survives rollback) or `tx.Exec` (rolls back with data)? |
| **Watermark / cursor scope** | ETL sync workflows | Is the watermark (`SetCursor`) advanced inside or outside the per-record savepoint? Inside or outside the parent tx? |
| **Mutex coverage** | Daemon / background workers | List every package-level shared variable and confirm each is consistently accessed under the same mutex |
| **`apd/v3` condition flags** | Monetary workflows | Is `cond.Any()` checked after every `SetString` / `NewFromString` call? No triple-discard `_, _, _` permitted. |

> ⚠️ **AUTHORING RULE — Describe Behavior, Not Just Intention**:
> - If an `ON CONFLICT DO UPDATE WHERE` clause is a **silent no-op** (not an error) when the condition is false — say which fields are silently frozen and what the caller receives.
> - If a shared variable write is not mutex-protected, name the race.
> - If an error return is silently swallowed as a log warning and execution continues, say so.
> These behavioral nuances are exactly what reviewers check and what bugs hide in.

---

### Section 6: Known Weak Points & Edge Cases

Specific failure modes, watermark skews, memory limits, network timeouts, or fallback behaviors to inspect during review.

> ⚠️ **AUTHORING RULE — Known Weak Points Must Be Grounded in the Code**: Do not list generic categories ("network failure"). List specific, named behaviors with code context:
> - ✅ Good: "`alter_id = 0` bypass in `IngestGroup`/`IngestGodown`/`IngestStockItem` allows Tally records with a missing ALTERID to overwrite records with higher stored `alter_id`. `IngestLedger` avoids this by gating the bypass on `data_source != 'tally'`."
> - ❌ Weak: "Records with missing fields may cause issues."

---

### Section 7: Tests & Verification

Unit, integration, and E2E test files and build tags that exercise this workflow.

> ⚠️ **AUTHORING RULE — Every Test Reference Must Exist**: Before publishing, verify each listed test against the actual codebase:
>
> ```
> [ ] File path exists (e.g., internal/tallyxml/parser_test.go, NOT xml_test.go)
> [ ] Function name exists in that file (grep for `func TestXxx`)
> [ ] Build tag is correct (//go:build integration, //go:build e2e, or none for unit tests)
> [ ] The test actually exercises this workflow's code path — not just a related package
> ```
>
> If a test **should exist but doesn't**, list it as: `(MISSING — needed to cover [scenario])`. This converts a documentation lie into a tracked gap.

---

### Section 8: Related Workflows

Upstream data providers and downstream consumers, with links to their workflow documents.

---

## 6. Code Base Tagging & Traceability

Production source files MUST be tagged with code comments linking them to their workflow:

```go
// workflow: master-sync
// workflow: voucher-ingestion
// workflow: shared
```

Files used across multiple workflows are tagged `// workflow: shared` and referenced in each consuming workflow's Execution Trace.

---

## 7. The Seven Failure Patterns to Actively Avoid

These patterns were found in two consecutive workflow doc reviews. They are listed here as a final gate to run before publishing any workflow document.

---

### Pattern 1: Claiming a Feature Exists When It Returns 501

**Example found**: Workflow 02, §2.2 listed `POST /api/trigger-sync` as a working manual sync trigger. The actual handler returns HTTP 501 Not Implemented.

**Rule**: If a feature is stubbed, returns 501, or is planned-but-not-built, write: `(not yet implemented — POST /api/sync/trigger returns HTTP 501 Not Implemented)`. Never list it as a working trigger.

---

### Pattern 2: Wrong API Response Shape in Mermaid Diagrams

**Example found**: Workflow 02, §3 Mermaid showed `Return { "cursors": { "ledger": N, ... } }`. The actual endpoint returns `{ "company_id", "record_type", "last_alter_id" }` for a single `record_type` per call.

**Rule**: Copy-paste the actual `json.NewEncoder(w).Encode(...)` statement from the handler into the diagram label. If there is a loop in the connector (one call per record type), draw a `loop` block.

---

### Pattern 3: Describing Implementation Intent Rather Than Implementation Reality

**Example found**: Both Workflow 01 and 02 described XML parsing as "streaming" when the connector used `io.ReadAll` (Workflow 01) or full in-memory `Decode` into a struct (Workflow 02). Only the `NewXMLSanitizingReader` wrapper is streaming.

**Rule**: Check the function signature. If it accepts `[]byte` it is NOT streaming. If it `Decode`s into a top-level envelope struct, all records are in memory simultaneously. Use the words "buffers entire response" or "in-memory decode" when that is what happens.

---

### Pattern 4: Schema Tables Built From Memory or a Single Migration File

**Example found**: Workflow 02, §4.1 listed `closing_balance` and `closing_value` as columns of `tally.stock_items`, but these columns are absent from `0001_init.up.sql`. They are added by migration 0012. The doc also omitted `deleted_at` which IS in the base migration.

**Rule**: Generate schema tables by cross-referencing:
1. The store function's `INSERT INTO ... (col1, col2, ...)` column list
2. The migration file(s) for that table
3. Any `ALTER TABLE` in subsequent migrations

If there is a mismatch, the migration is the source of truth. Document which migration adds which column.

---

### Pattern 5: Test References Without Verification

**Example found**: Both Workflow 01 and Workflow 02 referenced tests that do not exist. Workflow 01 claimed `TestConnectorAuthMiddleware_PreBinding` in `auth_test.go`. Workflow 02 claimed `TestXMLSanitizingReader_ControlCharacters` in `xml_test.go` (file doesn't exist; test doesn't exist).

**Rule**: For every test listed in Section 7, run this grep before publishing:
```powershell
# PowerShell — recursive search across all _test.go files
Get-ChildItem -Recurse -Filter "*_test.go" | Select-String -Pattern "func TestMyTestName"
```
```bash
# Bash / Git Bash equivalent
grep -rn "func TestMyTestName" ./internal/ ./cmd/
```
If neither returns a match, the test does not exist. Either remove it or mark it `(MISSING)`.

---

### Pattern 6: Monotonicity and Bypass Semantics Left Undescribed

**Example found**: Workflow 02, §5 said `SetCursor` "can never regress" — true, but incomplete. It didn't say that when the guard fires, `last_synced_at` is also silently frozen, and the function returns `nil` (callers can't distinguish "advanced" from "suppressed"). Similarly, the `alter_id = 0` bypass (which overwrites newer records for non-ledger entities) was in §6 but without the important detail that `IngestLedger` uses a safer `data_source`-aware guard while the other three functions do not.

**Rule**: For any SQL `ON CONFLICT ... WHERE` guard, document all three behaviors:
1. What happens when the condition is **true** (normal case)
2. What happens when the condition is **false** (guard fires: what is silently skipped?)
3. What the caller receives in each case (error vs nil)

---

### Pattern 7: Unscoped Multi-Tenant SQL Writes

**Example found**: Workflow 01, §5 described the credential binding step as an `UPDATE tally.connector_credentials SET company_id = $1 WHERE company_id IS NULL`. This `WHERE` clause has no `owner_user_id` or tenant scope — it would set the first unbound credential found regardless of which tenant owns it. In a multi-tenant system this silently assigns the discovered company to the wrong user.

**This is the highest-risk failure class in the codebase.** An unscoped `UPDATE` or `DELETE` on a multi-tenant table is a data-correctness and security failure that affects every tenant simultaneously and produces no error.

**Rule**: For every `UPDATE` and `DELETE` statement documented in §5 and §3.1, explicitly state the tenant-scoping `WHERE` clause:
- ✅ Good: `WHERE company_id = $1 AND owner_user_id = $2` — dual-scoped by tenant and owner
- ✅ Good: `WHERE company_id IS NULL AND connector_key_hash = $1` — scoped to the credential being bound
- ❌ Dangerous: `WHERE company_id IS NULL` — matches ALL unbound credentials across ALL tenants

If the `WHERE` clause does not include a tenant identifier, the doc author must explain why this is safe (e.g., the table has no multi-tenant rows, or a unique index makes it impossible to match across tenants). Silence on this is not acceptable for Tier 2 workflows.

---

## 8. Pre-Publication Checklist

Run this checklist against every workflow document before committing it.

### 8.1 Structure

```
[ ] All 8 sections present and in order
[ ] Workflow ID is unique and matches file name
[ ] Last Reviewed Date is today's date
[ ] Tier classification is correct (Tier 1 or Tier 2)
```

### 8.2 Triggers (§2.2)

```
[ ] Every listed trigger is actually reachable (no HTTP 501 stubs listed as working)
[ ] Daemon ticker references correct line range in main.go
[ ] Cron interval / poll interval is stated
```

### 8.3 Mermaid Diagram (§3)

```
[ ] Connector-to-Cloud HTTP calls show the actual URL path
[ ] Response labels match the actual json.NewEncoder(w).Encode(...) struct field names
[ ] Loop blocks shown where the connector makes N calls (one per record type, one per batch)
[ ] No arrow label uses { "key": "idealized_value" } without cross-checking the handler
```

### 8.4 Execution Trace (§3.1)

```
[ ] Every file:/// link opens to the correct file
[ ] Line number ranges are accurate (within ±5 lines)
[ ] Function names match what is actually in the file (grep to verify)
[ ] XML/JSON processing described as buffered or streaming based on actual code (not aspiration)
[ ] Error handling branches described (what happens on failure, not just the happy path)
```

### 8.5 Schema (§4)

```
[ ] Every column written by the store functions exists in at least one migration
[ ] Columns added by non-base migrations are annotated with the migration name
[ ] Soft-delete columns (is_deleted, deleted_at) listed even if the workflow only reads them
[ ] PK type correct (UUID vs BIGSERIAL vs IDENTITY)
[ ] Timestamp columns named correctly (occurred_at / created_at / synced_at / last_synced_at)
```

### 8.6 Transactions & Security (§5)

```
[ ] Transaction pattern documented (pool.Begin / WithTenantTx / savepoint loop)
[ ] set_config('app.company_id') injection documented with transaction scope
[ ] Every UPDATE and DELETE has tenant-scoping WHERE clause documented (see Pattern 7)
[ ] ON CONFLICT WHERE clause silent-skip behavior documented (what is frozen, what caller receives)
[ ] For workflows with audit logging: telemetry write confirmed as pool.Exec or tx.Exec with reason
[ ] For ETL sync workflows: watermark (SetCursor) location documented — inside/outside savepoint
[ ] For daemon / background workers: every shared package-level variable and its mutex confirmed
[ ] For monetary workflows: apd/v3 cond.Any() check confirmed on every SetString / NewFromString call
```

### 8.7 Known Weak Points (§6)

```
[ ] Each weak point has a specific code reference (file, function, or SQL clause) — not a generic category
[ ] Every ON CONFLICT WHERE guard has true/false/caller-return documented
[ ] Any unscoped UPDATE or DELETE is explicitly justified (see Pattern 7)
[ ] For ETL sync workflows: alter_id = 0 bypass behavior documented with data_source guard noted
[ ] For ETL sync workflows: in-memory accumulation risk documented if no batch flushing
[ ] For ETL sync workflows: zero-record batch behavior documented if a network round-trip still occurs
[ ] For daemon workflows: startup credential guard behavior (fail-fast vs graceful skip) documented
[ ] For auth workflows: pre-binding vs post-binding paths documented separately
```

### 8.8 Tests (§7)

```
[ ] Every test file path confirmed to exist
[ ] Every test function name confirmed to exist (grep: func TestXxx)
[ ] Build tag confirmed (integration / e2e / none)
[ ] Missing tests listed as: (MISSING — needed to cover [specific scenario])
```

---

## 9. Workflow Maintenance Rules

1. **Staleness Tracking**: The `Last Reviewed Date` in Section 1 MUST be updated whenever any of the following change: function signatures, line paths, HTTP route paths, SQL schema, JSON wire format, or execution steps. Stale line number references are acceptable (within ~10 lines); stale function names or wrong field names are not.

2. **Code Change → Doc Update**: When a PR changes a file tagged with `// workflow: <tag>`, the PR author must find all workflow documents that reference that tag and update their line references, Mermaid labels, and Section 7 test references accordingly. The tagging system (`// workflow: tag`) is the index — if a file has no tag, add one before merging.

3. **The Two-Tier Review**: Before approving any workflow document, a second person (or AI agent) must verify it against the two-tier standard:
   - **Tier A — Navigation Accuracy**: Do all file links, function names, and line ranges resolve correctly?
   - **Tier B — Behavioral Accuracy**: Do the Mermaid labels, API shapes, schema columns, and test references match the running code exactly?

4. **Prefer Acknowledging Gaps Over Hiding Them**: A workflow doc that says "Manual sync trigger is not yet implemented (returns HTTP 501)" is far more useful than one that silently omits the trigger. Gaps acknowledged in the doc become tracked items; gaps hidden in the doc become bugs in reviewers' mental models.

5. **Windows `file:///` Link Formatting**: All `file:///` deep-links in workflow docs MUST use **forward slashes** and the format `file:///D:/TALLY_PROJECTS/...`. Never use backslashes (`file:///D:\TALLY_PROJECTS\...`) — they break link rendering in all Markdown viewers. Line anchors use `#LN-LM` format: `file:///D:/TALLY_PROJECTS/business_data_view/internal/store/cursor.go#L23-L32`.

---

## 10. Template

Copy this skeleton to start a new workflow document. Fill every field; do not leave placeholders.

```markdown
# Workflow NN: [Title]

## 1. Metadata & Classification

| Property | Value |
| :--- | :--- |
| **Workflow ID** | `NN_slug_name` |
| **Title** | Full descriptive title |
| **Tier** | **Tier 1** or **Tier 2** |
| **Primary Category** | e.g., ETL & Master Synchronization |
| **Last Reviewed Date** | YYYY-MM-DD |
| **Covered Code Base Tags** | `// workflow: tag-name` |

---

## 2. Intent & Contract

### 2.1 Purpose & Intent
[Plain-language description of what this workflow does and why it exists.]

### 2.2 Triggers
- [Specific endpoint, daemon, or CLI command — with file:/// link and line range]
- [If stub/not-implemented: mark with `(not yet implemented — returns HTTP 501)`]

### 2.3 Expected End State
1. [Database table + change: e.g., "Row upserted in tally.ledgers"]
2. [Cursor advancement: e.g., "tally.sync_cursors.last_alter_id advances to maxAlterID"]
3. [HTTP response: e.g., "HTTP 200 { status: 'success', rows_upserted: N }"]

---

## 3. Ordered Execution Trace

```mermaid
sequenceDiagram
    participant A as [Actor A — e.g., Connector Daemon]
    participant B as [Actor B — e.g., Tally Prime]
    participant C as [Actor C — e.g., Cloud Core API]
    participant D as [Actor D — e.g., PostgreSQL]

    A->>B: [HTTP/XML request — verify URL and payload against actual code]
    B-->>A: [Response — verify actual shape, not idealized]
    loop [For each batch / record type — draw loop if N calls occur]
        A->>C: POST /api/v1/... { "field": value } — copy from json.Encode(...)
        C->>D: INSERT INTO schema.table ... [verify against store function]
        D-->>C: OK
        C-->>A: { "status": "...", "rows_upserted": N } — copy from json.Encode(...)
    end
```

### 3.1 Step-by-Step Activity Across Files

1. **[`file/path.go`](file:///D:/TALLY_PROJECTS/business_data_view/path/to/file.go#L10-L50)** — `FunctionName()`: [what it does — happy path AND error branch: what is returned/logged on failure?]
2. ...

---

## 4. Data Touched & Relational Schema

### 4.1 Database Tables

- **`schema.table_name`**: list columns written by this workflow. Annotate non-base columns: `closing_balance NUMERIC(28,10) (Added in migration: 0012_stock_item_closing_valuation.up.sql)`

---

## 5. Transactions, Concurrency & Security

1. **Transaction Pattern**: [pool.Begin / WithTenantTx / savepoint loop]
2. **RLS Injection**: [set_config location and transaction scope]
3. **Cursor Update**: [SetCursor location — inside/outside savepoint, inside/outside parent tx]
4. **Telemetry Write**: [pool.Exec (survives rollback) or tx.Exec (rolls back with data)]
5. **Mutex Coverage** (if daemon): [list shared vars and their mutex protection]
6. **ON CONFLICT Guards**: [document true/false/caller-receives behavior for each]

---

## 6. Known Weak Points & Edge Cases

1. **[Specific named behavior]**: [Code reference + what can go wrong + when it triggers]
2. ...

---

## 7. Tests & Verification

- **[Test Name]**: [`path/to/file_test.go`](file:///path#LN) — build tag: `integration` / none
- **[MISSING — TestXxx]**: Needed to cover [scenario]. Currently untested.

---

## 8. Related Workflows

- **[`NN_name.md`](file:///path)**: [Upstream/downstream relationship]
```
