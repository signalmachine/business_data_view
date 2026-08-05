# Workflow 14: Interactive SQL REPL Diagnostic Shell

## 1. Metadata & Classification

| Property | Value |
| :--- | :--- |
| **Workflow ID** | `14_interactive_sql_repl_diagnostic_shell` |
| **Title** | Interactive SQL REPL Diagnostic Shell |
| **Tier** | **Tier 2** (Interactive Shell Security, Word-Boundary Mutation Guard Regex, RLS Context Enforcement) |
| **Primary Category** | Diagnostic Tooling |
| **Last Reviewed Date** | 2026-08-05 |
| **Covered Code Base Tags** | `// workflow: sql-repl` |

---

## 2. Intent & Contract

### 2.1 Purpose & Intent
This workflow provides an interactive SQL query shell (`cmd/repl`) for engineers to run diagnostic queries against a tenant's PostgreSQL database. It validates input queries against a strict security guard (`IsQueryAllowed`), stripping comments and enforcing word-boundary regex patterns (`\b(DROP|ALTER|TRUNCATE...)\b`), injects `app.company_id` RLS session variables, and formats tabular query results inspecting `apd/v3` decimal condition flags.

### 2.2 Triggers
- Terminal execution: `repl -company=<company_uuid> [-dsn=<db_dsn>]`.

### 2.3 Expected End State
1. Security guard validates SQL query is read-only (`SELECT` / `WITH`).
2. Query runs within transaction with `SET LOCAL app.company_id = '<uuid>'`.
3. Results rendered in formatted console table. Any mutating statement (`INSERT`, `UPDATE`, `DELETE`, `DROP`) is rejected with a security error.

---

## 3. Ordered Execution Trace

```mermaid
sequenceDiagram
    autonumber
    participant Engineer as Developer / Auditor (Console Terminal)
    participant CLI as cmd/repl/main.go
    participant REPL as internal/repl/repl.go
    participant Guard as internal/repl/guard.go
    participant DB as PostgreSQL (pgxpool.Pool)

    Engineer->>CLI: Launch repl -company=1234-5678...
    CLI->>REPL: New(pool, companyID) & Shell.Run()
    
    loop Interactive Prompt Loop
        Engineer->>REPL: Enter SQL query (e.g. SELECT * FROM reports.trial_balance)
        REPL->>Guard: IsQueryAllowed(sqlQuery)
        Guard->>Guard: Strip comments (/*...*/ and --)
        Guard->>Guard: Check word boundary regex \b(DROP|ALTER|INSERT|UPDATE|DELETE|TRUNCATE...)\b
        
        alt Query Violates Guard / Contains Mutating Keyword
            Guard-->>REPL: Return false
            REPL-->>Engineer: Security Error: Query rejected by read-only guard
        else Query Allowed (Read-Only SELECT/WITH)
            Guard-->>REPL: Return true
            REPL->>DB: BEGIN + SET LOCAL app.company_id = '<company_uuid>'
            REPL->>DB: Execute query
            DB-->>REPL: Return Rows & Column Metadata
            REPL->>REPL: Format tabular output (apd/v3 decimal condition checks)
            REPL-->>Engineer: Render ASCII Table Output
        end
    end
```

### 3.1 Step-by-Step Activity Across Files

1. **[`cmd/repl/main.go`](file:///D:/TALLY_PROJECTS/business_data_view/cmd/repl/main.go)**
   - Entry point parses `-company` UUID and `-dsn` flags. Initializes `pgxpool.Pool` and launches [`repl.New(pool, companyID).Run()`](file:///D:/TALLY_PROJECTS/business_data_view/internal/repl/repl.go#L23-L60). Supports interactive helper commands `:company`, `:trial_balance`, `:outliers`, and `:health`.

2. **[`internal/repl/guard.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/repl/guard.go)**
   - **`IsQueryAllowed(sqlQuery)`** (Rule 6):
     - Strips comments using regex `commentRegex` (`(?s)/\*.*?\*/|--[^\r\n]*`).
     - Trims whitespace and verifies query starts with `SELECT` or `WITH`.
     - Validates against forbidden word boundary regex `forbiddenWordRegex`:
       `\b(DROP|ALTER|INSERT|UPDATE|DELETE|TRUNCATE|GRANT|REVOKE|SET)\b`.
     - Word boundaries prevent matching keywords inside identifier strings or column aliases (e.g. `updated_at` or `setting`).

3. **[`internal/repl/repl.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/repl/repl.go#L249-L295)**
   - `cmdAdhocQuery`:
     - Calls `IsQueryAllowed(query)`.
     - Opens transaction `tx, err := pool.Begin(ctx)`.
     - Injects tenant RLS session context `SET LOCAL app.company_id = '<uuid>'`.
     - Executes query and formats output columns. Numeric columns are parsed into `apd.Decimal` inspecting `cond.Any()` condition flags (Rule 5).

---

## 4. Data Touched & Relational Schema

### 4.1 PostgreSQL Context
- Enforces `SET LOCAL app.company_id = '<uuid>'` on all REPL queries.
- Reads `reports.*`, `analytics.*`, `tally.*` tables.

---

## 5. Transactions, Concurrency & Security

1. **Word Boundary Regex for Security Guards (Rule 6)**:
   - Security guards MUST enforce strict word boundaries (`\b(DROP|ALTER...)\b`) and strip SQL comments (`/*...*/`, `--`) before pattern matching to prevent obfuscation bypasses via tabs, newlines, or inline comments.
2. **Mandatory RLS Context Injection (Rule 1)**:
   - Queries executed in REPL MUST set `app.company_id` to ensure tenant multi-tenant data isolation rules are preserved during interactive debugging.

---

## 6. Known Weak Points & Edge Cases

1. **Obfuscated Stacked Queries**:
   - Multiple semicolon-separated queries (`SELECT 1; DROP TABLE tally.vouchers;`) are rejected by the query guard during semicolon count validation.

---

## 7. Tests & Verification

- **REPL Guard Unit Tests**: [`internal/repl/repl_test.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/repl/repl_test.go#L26-L57) (`TestIsQueryAllowed`).
  - Tests `SELECT`, `WITH` CTEs, multiline queries, string literals containing semicolons, and confirms rejection of stacked queries, comments (`/**/`), tabs (`\t`), and mutation keywords.

---

## 8. Related Workflows

- **[`07_tenant_company_context_resolution.md`](file:///D:/TALLY_PROJECTS/business_data_view/docs/workflows/07_tenant_company_context_resolution.md)**: Supplies company context for REPL session RLS injection.
- **[`08_financial_statement_reporting.md`](file:///D:/TALLY_PROJECTS/business_data_view/docs/workflows/08_financial_statement_reporting.md)**: RLS views queried interactively during REPL diagnostic sessions.
