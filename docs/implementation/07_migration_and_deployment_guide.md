# Phase 7: Migration & Production Deployment Guide

This document defines the production deployment architecture, SQL database migration pipelines, PostgreSQL performance tuning, and Windows desktop service installation guidelines for the Unified Ledger Platform.

---

## 1. Database Schema Migrations (Go / `golang-migrate`)

Database schema updates are managed via explicit, versioned SQL migration files located in `/migrations`. 

### 1.1 Migration File Structure
Migrations use sequential numbering with `.up.sql` and `.down.sql` pairs:
```
migrations/
├── 0001_init.up.sql
├── 0001_init.down.sql
├── 0002_add_reporting_views.up.sql
└── 0002_add_reporting_views.down.sql
```
*(Note: `0001_init.up.sql` contains the complete schema specified in Phase 1, including `tally.users`, user foreign key constraints, `item_guid` on `tally.voucher_inventory_lines`, and core indexes).*

### 1.2 Programmatic Migration Execution (Go / Native pgx/v5)
The server binary runs schema migrations automatically on startup before opening the connection pool:

```go
package main

import (
	"context"
	"fmt"
	"log"

	"github.com/golang-migrate/migrate/v4"
	_ "github.com/golang-migrate/migrate/v4/database/pgx/v5"
	_ "github.com/golang-migrate/migrate/v4/source/file"
)

func RunMigrations(dsn string, migrationsPath string) error {
	// golang-migrate URL format for native pgx/v5
	migrationURL := fmt.Sprintf("pgx5://%s", dsn)
	
	m, err := migrate.New("file://"+migrationsPath, migrationURL)
	if err != nil {
		return fmt.Errorf("failed to initialize migration runner: %w", err)
	}
	defer m.Close()

	if err := m.Up(); err != nil && err != migrate.ErrNoChange {
		return fmt.Errorf("failed to apply migrations: %w", err)
	}

	log.Println("[Migration]: Database schema is up to date.")
	return nil
}
```

---

## 2. Server Deployment Architecture (`finance_server`)

The server is deployed on Linux/Docker as a stateless container connecting to a managed PostgreSQL 16 instance.

### 2.1 Server Dockerfile (Multi-stage Build)
```dockerfile
# Stage 1: Build static Go binary
FROM golang:1.23-alpine AS builder
WORKDIR /app

COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -ldflags="-w -s" -o /finance_server ./cmd/server/main.go

# Stage 2: Minimal runtime image
FROM alpine:3.20
RUN apk add --no-cache ca-certificates tzdata

WORKDIR /app
COPY --from=builder /finance_server .
COPY migrations ./migrations

EXPOSE 8080
CMD ["./finance_server"]
```

### 2.2 Docker Compose Stack (`docker-compose.yml`)
```yaml
version: '3.8'

services:
  postgres:
    image: postgres:16-alpine
    container_name: finance_postgres
    restart: always
    environment:
      POSTGRES_DB: finance_platform
      POSTGRES_USER: postgres
      POSTGRES_PASSWORD: ${DB_PASSWORD}
    ports:
      - "5432:5432"
    volumes:
      - pgdata:/var/lib/postgresql/data
      - ./postgresql.conf:/etc/postgresql/postgresql.conf
    command: postgres -c config_file=/etc/postgresql/postgresql.conf
    healthcheck:
      test: ["CMD-SHELL", "pg_isready -U postgres"]
      interval: 5s
      timeout: 3s
      retries: 5

  server:
    build: .
    container_name: finance_server
    restart: always
    depends_on:
      postgres:
        condition: service_healthy
    environment:
      # Runtime DSN uses app_user (NOSUPERUSER, NOBYPASSRLS) to strictly enforce PostgreSQL Row-Level Security
      DATABASE_URL: "postgres://app_user:${APP_DB_PASSWORD}@postgres:5432/finance_platform?sslmode=disable"
      # Migration DSN uses migrator (table owner) to execute DDL migrations automatically at startup
      MIGRATION_DATABASE_URL: "postgres://migrator:${MIGRATOR_DB_PASSWORD}@postgres:5432/finance_platform?sslmode=disable"
      PORT: "8080"
      JWT_SECRET: ${JWT_SECRET}
    ports:
      - "8080:8080"
    healthcheck:
      test: ["CMD-SHELL", "wget --no-verbose --tries=1 --spider http://localhost:8080/health || exit 1"]
      interval: 10s
      timeout: 5s
      retries: 3
      start_period: 5s

volumes:
  pgdata:
```

---

## 3. PostgreSQL Production Performance Tuning

Accounting ledgers generate high voucher-line volume and analytical aggregations. Postgres settings must be tuned for OLTP write bursts and OLAP view performance:

### 3.1 Recommended `postgresql.conf` Settings (16GB RAM Server)
```ini
# Memory Configuration
shared_buffers = 4GB                  # 25% of total RAM
effective_cache_size = 12GB           # 75% of total RAM
maintenance_work_mem = 1GB            # Fast index creation / migration
work_mem = 64MB                       # Fast hash joins for reporting views

# Write-Ahead Log (WAL) for High Bulk Ingestion
wal_level = replica
max_wal_size = 16GB
min_wal_size = 2GB
checkpoint_completion_target = 0.9

# Query Planner & Worker Parallelism
random_page_cost = 1.1                # Optimized for SSD storage
effective_io_concurrency = 200
max_worker_processes = 8
max_parallel_workers_per_gather = 4
max_parallel_workers = 8

# Autovacuum Tuning for Voucher Line Churn
autovacuum = on
autovacuum_vacuum_scale_factor = 0.05 # Trigger vacuum at 5% table modifications
autovacuum_analyze_scale_factor = 0.02
```

---

## 4. Desktop Connector Windows Service (`tally_connector.exe`)

The desktop connector runs on local Windows machines alongside Tally Prime. It can be installed as a native Windows Service for headless execution.

### 4.1 Windows Service Handler (Go / `kardianos/service`)
Create `/cmd/tally_connector/service.go`:

```go
package main

import (
	"context"
	"log"
	"os"

	"github.com/kardianos/service"
)

type program struct {
	cancel context.CancelFunc
}

func (p *program) Start(s service.Service) error {
	ctx, cancel := context.WithCancel(context.Background())
	p.cancel = cancel
	go p.run(ctx)
	return nil
}

func (p *program) run(ctx context.Context) {
	log.Println("[Service]: Starting Tally Connector background daemon...")
	// Start sync daemon loop (defined in Phase 2)
}

func (p *program) Stop(s service.Service) error {
	log.Println("[Service]: Stopping Tally Connector service...")
	if p.cancel != nil {
		p.cancel()
	}
	return nil
}

func main() {
	svcConfig := &service.Config{
		Name:        "TallyConnector",
		DisplayName: "Tally Data Sync Service",
		Description: "Stateless ETL courier synchronizing local Tally Prime records with Cloud Core.",
	}

	prg := &program{}
	s, err := service.New(prg, svcConfig)
	if err != nil {
		log.Fatal(err)
	}

	// Service commands: install, uninstall, start, stop
	if len(os.Args) > 1 {
		err = service.Control(s, os.Args[1])
		if err != nil {
			log.Fatalf("Control error: %v", err)
		}
		return
	}

	if err := s.Run(); err != nil {
		log.Fatal(err)
	}
}
```

---

## 6. Continuous Backup, WAL Archiving & Point-in-Time Recovery (PITR) Strategy

To guarantee zero data loss for financial accounting ledgers, production PostgreSQL instances enforce continuous Write-Ahead Log (WAL) archiving and scheduled physical base backups.

### 6.1 Nightly Physical Base Backup (`pg_basebackup`)
An automated backup job executes nightly to stream compressed physical cluster snapshots to off-host storage:
```bash
pg_basebackup -h postgres -U migrator -D /backups/base_$(date +%Y%m%d_%H%M%S) -Ft -z -Xs -P
```

### 6.2 Continuous Write-Ahead Log (WAL) Archiving
In `postgresql.conf`, WAL archiving is enabled to preserve transaction logs continuously:
```ini
archive_mode = on
archive_command = 'test ! -f /mnt/wal_archive/%f && cp %p /mnt/wal_archive/%f'
archive_timeout = 300 # Force WAL segment switch every 5 minutes
```

### 6.3 Point-in-Time Recovery (PITR) Protocol
To restore database state to an exact millisecond timestamp preceding an incident:
1. Restore the most recent physical base snapshot to `/var/lib/postgresql/data`.
2. Create `/var/lib/postgresql/data/recovery.signal`.
3. Configure `postgresql.conf` recovery parameters:
```ini
restore_command = 'cp /mnt/wal_archive/%f %p'
recovery_target_time = '2026-07-21 04:00:00 UTC'
recovery_target_action = 'promote'
```

---

## 7. Verification Plan

1. **Migration Up/Down Test:** Apply migrations `0001_init.up.sql` via `golang-migrate` using `MIGRATION_DATABASE_URL`, then roll back `0001_init.down.sql`. Confirm no database objects remain orphaned.
2. **Container Stack Spin-up:** Execute `docker-compose up -d`. Verify that `finance_postgres` starts, passes health checks, `finance_server` runs migrations as `migrator`, and processes requests as `app_user`.
3. **Windows Service Installation Test:** Run `tally_connector.exe install` on Windows test environment. Verify the service appears in Windows Service Manager (`services.msc`) and starts automatically upon reboot.
