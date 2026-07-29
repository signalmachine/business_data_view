# Phase 8: Testing & Automated Verification Suite

This document defines the automated testing framework, integration test specifications, and accounting verification gates required to guarantee paisa-level precision and multi-tenant isolation in the monorepo.

---

## 1. Unit Testing Strategy

Unit tests cover deterministic pure functions that validate double-entry balance arithmetic, XML parsing, and data serialization without requiring external network or database connections.

### 1.1 Double-Entry Balance Unit Test (Go / APD)
Create `/internal/store/balance_test.go`:

```go
package store_test

import (
	"testing"

	"business_data_view/internal/store"
	"business_data_view/internal/tallywire"
)

func TestValidateDoubleEntry(t *testing.T) {
	tests := []struct {
		name    string
		entries []tallywire.LedgerLine
		wantErr bool
	}{
		{
			name: "Balanced Voucher (Single Debit & Single Credit)",
			entries: []tallywire.LedgerLine{
				{Amount: "1000.50", Side: "debit"},
				{Amount: "1000.50", Side: "credit"},
			},
			wantErr: false,
		},
		{
			name: "Balanced Split Voucher (Multiple Lines)",
			entries: []tallywire.LedgerLine{
				{Amount: "1180.00", Side: "debit"},
				{Amount: "1000.00", Side: "credit"},
				{Amount: "180.00", Side: "credit"},
			},
			wantErr: false,
		},
		{
			name: "Imbalanced Voucher (1 Paisa Off)",
			entries: []tallywire.LedgerLine{
				{Amount: "1000.50", Side: "debit"},
				{Amount: "1000.49", Side: "credit"},
			},
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := store.ValidateDoubleEntry(tt.entries)
			if (err != nil) != tt.wantErr {
				t.Errorf("ValidateDoubleEntry() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}
```

---

## 2. Integration Testing with `testcontainers-go`

Integration tests execute against live PostgreSQL containers initialized automatically during `go test ./...` using `github.com/testcontainers/testcontainers-go`.

### 2.1 Postgres Container Test Harness
Create `/internal/store/integration_test.go`:

```go
package store_test

import (
	"context"
	"testing"
	"time"

	"business_data_view/internal/store"
	"business_data_view/internal/tallywire"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/modules/postgres"
	"github.com/testcontainers/testcontainers-go/wait"
)

func setupTestDB(ctx context.Context, t *testing.T) (*pgxpool.Pool, func()) {
	pgContainer, err := postgres.RunContainer(ctx,
		testcontainers.WithImage("postgres:16-alpine"),
		postgres.WithDatabase("test_finance"),
		postgres.WithUsername("postgres"),
		postgres.WithPassword("postgres"),
		testcontainers.WithWaitStrategy(
			wait.ForLog("database system is ready to accept connections").
				WithOccurrence(2).
				WithStartupTimeout(30*time.Second)),
	)
	if err != nil {
		t.Fatalf("failed to start postgres container: %v", err)
	}

	connStr, err := pgContainer.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		t.Fatalf("failed to get connection string: %v", err)
	}

	pool, err := pgxpool.New(ctx, connStr)
	if err != nil {
		t.Fatalf("failed to connect to pool: %v", err)
	}

	// Apply production database migrations to test container as table owner (migrator)
	if err := RunMigrations(connStr, "../../migrations"); err != nil {
		t.Fatalf("failed to apply migrations to test container: %v", err)
	}

	// Create non-owner app_user connection pool for application tests to enforce RLS
	appConnStr := replaceUserInConnStr(connStr, "app_user", "app_pass")
	appPool, err := pgxpool.New(ctx, appConnStr)
	if err != nil {
		t.Fatalf("failed to connect to pool as app_user: %v", err)
	}

	cleanup := func() {
		appPool.Close()
		pool.Close()
		pgContainer.Terminate(ctx)
	}
	return appPool, cleanup
}

func TestIngestVoucherIntegration(t *testing.T) {
	ctx := context.Background()
	pool, cleanup := setupTestDB(ctx, t)
	defer cleanup()

	// Seed user and company required by foreign keys
	userID := uuid.New()
	companyID := uuid.New()
	voucherGUID := uuid.New()

	_, err := pool.Exec(ctx, `INSERT INTO tally.users (id, email, password_hash, full_name) VALUES ($1, 'test@example.com', 'hash', 'Test User')`, userID)
	if err != nil {
		t.Fatalf("failed to seed user: %v", err)
	}
	_, err = pool.Exec(ctx, `INSERT INTO tally.companies (company_id, display_name, tally_guid, owner_user_id) VALUES ($1, 'Test Company', 'GUID-001', $2)`, companyID, userID)
	if err != nil {
		t.Fatalf("failed to seed company: %v", err)
	}

	v := tallywire.VoucherEntry{
		TallyGUID:     voucherGUID.String(),
		VoucherNumber: "INV-001",
		VoucherType:   "Sales",
		VchDate:       "2026-04-15",
		Amount:        "1000.00",
		AlterID:       101,
		FiscalYear:    "FY2027",
		Lines: []tallywire.LedgerLine{
			{LedgerGUID: uuid.New().String(), LedgerName: "Sales", Amount: "1000.00", Side: "credit", IsDeemedPositive: false},
			{LedgerGUID: uuid.New().String(), LedgerName: "Customer A", Amount: "1000.00", Side: "debit", IsDeemedPositive: true},
		},
	}

	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatalf("failed to begin transaction: %v", err)
	}

	status, err := store.IngestVoucher(ctx, tx, companyID, v)
	if err != nil {
		tx.Rollback(ctx)
		t.Fatalf("IngestVoucher failed: %v", err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatalf("failed to commit transaction: %v", err)
	}

	if status != "inserted" {
		t.Errorf("expected status 'inserted', got %q", status)
	}

	// Verify that voucher lines were actually inserted in the database
	var lineCount int
	err = pool.QueryRow(ctx, `SELECT COUNT(*) FROM tally.voucher_lines WHERE company_id = $1 AND voucher_guid = $2`, companyID, voucherGUID).Scan(&lineCount)
	if err != nil {
		t.Fatalf("failed to query voucher_lines count: %v", err)
	}

	if lineCount != 2 {
		t.Errorf("expected 2 inserted voucher lines in database, got %d", lineCount)
	}
}

func TestRLSInvariants(t *testing.T) {
	ctx := context.Background()
	pool, cleanup := setupTestDB(ctx, t)
	defer cleanup()

	// Assert that all tenant data tables in schema 'tally' have RLS enabled
	rows, err := pool.Query(ctx, `
		SELECT c.relname
		FROM pg_class c
		JOIN pg_namespace n ON n.oid = c.relnamespace
		WHERE n.nspname = 'tally'
		  AND c.relkind = 'r'
		  AND c.relname NOT IN ('users', 'connector_credentials')
		  AND NOT c.relrowsecurity
	`)
	if err != nil {
		t.Fatalf("failed to query pg_class for RLS invariants: %v", err)
	}
	defer rows.Close()

	var unprotectedTables []string
	for rows.Next() {
		var tbl string
		if err := rows.Scan(&tbl); err != nil {
			t.Fatalf("failed to scan table name: %v", err)
		}
		unprotectedTables = append(unprotectedTables, tbl)
	}

	if len(unprotectedTables) > 0 {
		t.Fatalf("RLS Invariant Violation! The following tenant tables do not have RLS enabled: %v", unprotectedTables)
	}
}
```

---

## 3. Synthetic Anomaly Injection & View Tests

Verifies that PostgreSQL compliance views in `analytics.*` flag intentionally injected anomalous entries.

### 3.1 GST Mismatch Anomaly Test
Injects an interstate transaction where CGST/SGST was incorrectly applied, asserting that `analytics.gst_tax_mismatch` detects the row:

```go
func TestGSTMismatchView(t *testing.T) {
	ctx := context.Background()
	pool, cleanup := setupTestDB(ctx, t)
	defer cleanup()

	// Inject Company in State 'Maharashtra'
	// Inject Vendor in State 'Karnataka' (Interstate)
	// Inject Voucher with CGST/SGST lines
	// Query SELECT * FROM analytics.gst_tax_mismatch
	// Assert 1 row returned with mismatch_reason 'CGST/SGST applied on Interstate transaction'
}
```

---

## 4. Continuous Verification Strategy

| Verification Gate | Frequency | Target Threshold |
| :--- | :--- | :--- |
| **Unit Test Suite** | Every `git push` | 100% Pass |
| **Container Integration Tests** | Pull Requests | 100% Pass |
| **Paisa Precision Balance Audit** | Daily Sync Runs | Net imbalance == `0.0000000000` |
| **Tombstone Parity Check** | Monthly Sweep | Zero orphaned active records |
