# Workflow 17: Server Startup, Embedded Migration Engine & SPA Hosting

## 1. Metadata & Classification

| Property | Value |
| :--- | :--- |
| **Workflow ID** | `17_server_startup_migration_and_spa_hosting` |
| **Title** | Server Startup, Embedded Migration Engine & Single-Binary SPA Hosting |
| **Tier** | **Tier 1** (Server Binary Infrastructure, Auto-Migrations, Single-Binary SPA Delivery) |
| **Primary Category** | Core Server Infrastructure |
| **Last Reviewed Date** | 2026-08-05 |
| **Covered Code Base Tags** | `// workflow: server-startup` |

---

## 2. Intent & Contract

### 2.1 Purpose & Intent
This workflow orchestrates the startup lifecycle of the Cloud Core server binary (`server.exe`). On execution, it loads environment variables, initializes PostgreSQL connection pools (`*pgxpool.Pool`), automatically runs pending database schema migrations via embedded `//go:embed` SQL files and `golang-migrate` `iofs` driver ([`cmd/server/migrate.go`](file:///D:/TALLY_PROJECTS/business_data_view/cmd/server/migrate.go)), configures REST API routes with JWT middleware, and serves the embedded SvelteKit frontend static SPA (`web/server/embed.go`) with single-binary fallback routing.

### 2.2 Triggers
- Cloud Core server binary launch: `server.exe` or `go run cmd/server/*.go`.
- System service manager (systemd / Docker entrypoint) startup.

### 2.3 Expected End State
1. Database pool connected and verified via `pool.Ping(ctx)`.
2. Database schema updated to latest migration version without requiring external migration binaries or disk files (Rule 3).
3. HTTP server listening on configured port (default `:8080`), serving REST API routes under `/api/v1/*` and SvelteKit SPA assets under `/`.

---

## 3. Ordered Execution Trace

```mermaid
sequenceDiagram
    autonumber
    participant Process as Operating System Process
    participant Main as cmd/server/main.go
    participant Migrate as cmd/server/migrate.go
    participant FS as migrations/embed.go (iofs)
    participant UI as cmd/server/ui.go (web/server/embed.go)
    participant DB as PostgreSQL

    Process->>Main: Launch server.exe
    Main->>Main: config.LoadEnv()
    Main->>DB: pgxpool.New(ctx, dbDSN) & pool.Ping(ctx)
    Main->>Migrate: RunMigrations(dbDSN)
    Migrate->>FS: iofs.New(migrations.FS, ".")
    Migrate->>DB: Execute pending UP migrations (0001_init to 0008_fix...)
    DB-->>Migrate: Migrations Applied Successfully
    
    Main->>Main: Register HTTP routes (Auth, Ingestion, Reports, Analytics, AI, Admin)
    Main->>UI: Register SPA handler (ui.go) via webserver.FS()
    Main->>Process: ListenAndServe(":8080")
```

### 3.1 Step-by-Step Activity Across Files

1. **[`cmd/server/main.go`](file:///D:/TALLY_PROJECTS/business_data_view/cmd/server/main.go#L25-L115)**
   - `main()` loads configuration parameters (`PORT`, `DATABASE_URL`, `JWT_SECRET`, `ALLOW_DEV_ANONYMOUS`).
   - Connects to PostgreSQL: `pool, err := pgxpool.New(ctx, dbURL)`.
   - Calls `RunMigrations(dbURL)`.

2. **[`cmd/server/migrate.go`](file:///D:/TALLY_PROJECTS/business_data_view/cmd/server/migrate.go#L14-L52)** & **[`migrations/embed.go`](file:///D:/TALLY_PROJECTS/business_data_view/migrations/embed.go)**
   - `RunMigrations(dbDSN)`:
     - Wraps embedded SQL filesystem `migrations.FS` with `golang-migrate/migrate/v4/source/iofs`.
     - Opens database connection driver `postgres.WithInstance(db, &postgres.Config{})`.
     - Calls `m.Up()` to execute unapplied `.up.sql` files in sequential order. Ignores `migrate.ErrNoChange` if database is already up to date.

3. **[`cmd/server/ui.go`](file:///D:/TALLY_PROJECTS/business_data_view/cmd/server/ui.go#L12-L45)** & **[`web/server/embed.go`](file:///D:/TALLY_PROJECTS/business_data_view/web/server/embed.go)**
   - `RegisterUIHandlers(mux)`:
     - Wraps embedded SvelteKit dist assets `webserver.FS()` in `http.FileServer`.
     - Implements SPA fallback handler: if requested file does not exist on disk/embed, serves `index.html` with HTTP 200 to allow client-side SvelteKit router to resolve page routes (Rule 3).

---

## 4. Data Touched & Relational Schema

### 4.1 PostgreSQL System Tables
- **`schema_migrations`**: Created and updated by `golang-migrate` (`version`, `dirty`).

---

## 5. Transactions, Concurrency & Security

1. **Embedded Assets & Zero Disk Dependencies (Rule 3)**:
   - Server routines MUST NOT attempt relative filesystem disk fallbacks (e.g. `http.Dir("web/server/dist")`). All migration files and static web assets MUST be embedded directly into the compiled Go binary using `//go:embed`.
2. **Server-Controlled Dev Mode Guard (Rule 20)**:
   - Dev anonymous bypass is strictly governed by environment variable `ALLOW_DEV_ANONYMOUS=true` and prints a security warning on startup.

---

## 6. Known Weak Points & Edge Cases

1. **Dirty Migration Version**:
   - If a migration fails mid-execution, PostgreSQL flags `schema_migrations.dirty = true`. Admin CLI (`admin migrate-force -version=<v>`) must be used to clear dirty state before server restart.

---

## 7. Tests & Verification

- **Migration Integration Tests**: [`internal/store/migrations_integration_test.go`](file:///D:/TALLY_PROJECTS/business_data_view/internal/store/migrations_integration_test.go).
- **Embedded SPA Tests**: [`web/server/embed_test.go`](file:///D:/TALLY_PROJECTS/business_data_view/web/server/embed_test.go) (`TestEmbeddedFilesPresent`).

---

## 8. Related Workflows

- **[`06_user_authentication_and_jwt_session.md`](file:///D:/TALLY_PROJECTS/business_data_view/docs/workflows/06_user_authentication_and_jwt_session.md)**: Authenticates web users accessing SPA routes hosted by this server.
- **[`13_admin_provisioning_and_cli.md`](file:///D:/TALLY_PROJECTS/business_data_view/docs/workflows/13_admin_provisioning_and_cli.md)**: Admin CLI used to force dirty migration states.
