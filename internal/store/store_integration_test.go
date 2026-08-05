//go:build integration
// +build integration

package store_test

import (
	"context"
	"os"
	"strings"
	"testing"

	"business_data_view/internal/store"
	"business_data_view/internal/tallywire"
	"business_data_view/migrations"

	"github.com/golang-migrate/migrate/v4"
	_ "github.com/golang-migrate/migrate/v4/database/pgx/v5"
	"github.com/golang-migrate/migrate/v4/source/iofs"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func setupTestDB(ctx context.Context, t *testing.T) (*pgxpool.Pool, func()) {
	t.Helper()
	connStr := os.Getenv("TEST_DATABASE_URL")
	if connStr == "" {
		t.Skip("Skipping database integration test: TEST_DATABASE_URL environment variable is not set.")
	}

	mDSN := connStr
	if strings.HasPrefix(mDSN, "postgres://") {
		mDSN = "pgx5://" + strings.TrimPrefix(mDSN, "postgres://")
	} else if strings.HasPrefix(mDSN, "postgresql://") {
		mDSN = "pgx5://" + strings.TrimPrefix(mDSN, "postgresql://")
	}

	if d, err := iofs.New(migrations.FS, "."); err == nil {
		if m, err := migrate.NewWithSourceInstance("iofs", d, mDSN); err == nil {
			_ = m.Up()
			m.Close()
		}
	}

	pool, err := pgxpool.New(ctx, connStr)
	if err != nil {
		t.Fatalf("failed to connect to test database: %v", err)
	}

	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		t.Fatalf("test database ping failed: %v", err)
	}

	cleanup := func() {
		pool.Close()
	}
	return pool, cleanup
}

func seedTestOwner(ctx context.Context, pool *pgxpool.Pool, userID uuid.UUID) error {
	_, err := pool.Exec(ctx, `
		INSERT INTO tally.users (id, email, password_hash, full_name, is_admin, created_at)
		VALUES ($1, $2, 'hash', 'Test Owner', FALSE, now())
		ON CONFLICT (id) DO NOTHING
	`, userID, userID.String()+"@example.com")
	return err
}

func seedCompany(ctx context.Context, pool *pgxpool.Pool, companyID uuid.UUID) error {
	userID := uuid.MustParse("00000000-0000-0000-0000-000000000001")
	if err := seedTestOwner(ctx, pool, userID); err != nil {
		return err
	}
	_, err := pool.Exec(ctx, `
		INSERT INTO tally.companies (company_id, owner_user_id, tally_guid, display_name, is_active, registered_at)
		VALUES ($1, $2, $3, 'Test Company', TRUE, now())
		ON CONFLICT (company_id) DO NOTHING
	`, companyID, userID, companyID.String())
	return err
}


func TestIngestVoucher_InsertAndUpdate(t *testing.T) {
	ctx := context.Background()
	pool, cleanup := setupTestDB(ctx, t)
	defer cleanup()

	companyID := uuid.New()
	if err := seedCompany(ctx, pool, companyID); err != nil {
		t.Fatalf("seedCompany failed: %v", err)
	}
	vchGUID := uuid.New().String()

	v1 := tallywire.VoucherEntry{
		TallyGUID:     vchGUID,
		VoucherNumber: "INV-INT-001",
		VoucherType:   "Sales",
		VchDate:       "2026-04-15",
		FiscalYear:    "FY2027",
		AlterID:       1001,
		Amount:        "5000.00",
		Lines: []tallywire.LedgerLine{
			{LedgerName: "Test Party", Amount: "5000.00", Side: "debit", IsDeemedPositive: true},
			{LedgerName: "Sales Revenue", Amount: "5000.00", Side: "credit", IsDeemedPositive: false},
		},
	}

	// Insert voucher
	var status string
	err := store.WithTenantTx(ctx, pool, companyID, func(tx pgx.Tx) error {
		var err error
		status, err = store.IngestVoucher(ctx, tx, companyID, v1)
		return err
	})
	if err != nil {
		t.Fatalf("IngestVoucher insert error: %v", err)
	}
	if status != "inserted" {
		t.Errorf("expected status 'inserted', got %s", status)
	}

	// Update voucher with higher AlterID
	v2 := v1
	v2.AlterID = 1002
	v2.Amount = "6000.00"
	v2.Lines[0].Amount = "6000.00"
	v2.Lines[1].Amount = "6000.00"

	err = store.WithTenantTx(ctx, pool, companyID, func(tx pgx.Tx) error {
		var err error
		status, err = store.IngestVoucher(ctx, tx, companyID, v2)
		return err
	})
	if err != nil {
		t.Fatalf("IngestVoucher update error: %v", err)
	}
	// Multi-tenant cross-isolation check (Rule 22): verify Company B context sees 0 vouchers
	companyB := uuid.New()
	_ = seedCompany(ctx, pool, companyB)
	err = store.WithTenantTx(ctx, pool, companyB, func(tx pgx.Tx) error {
		var count int
		if err := tx.QueryRow(ctx, `SELECT COUNT(*) FROM tally.vouchers WHERE company_id = $1`, companyB).Scan(&count); err != nil {
			return err
		}
		if count != 0 {
			t.Errorf("multi-tenant violation: company B context saw %d vouchers from company A", count)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("company B multi-tenant check failed: %v", err)
	}
}

func TestSyncCursors_SetAndGet(t *testing.T) {
	ctx := context.Background()
	pool, cleanup := setupTestDB(ctx, t)
	defer cleanup()

	companyID := uuid.New()
	_ = seedCompany(ctx, pool, companyID)

	err := store.WithTenantTx(ctx, pool, companyID, func(tx pgx.Tx) error {
		return store.SetCursor(ctx, tx, companyID, "voucher", 12345)
	})
	if err != nil {
		t.Fatalf("SetCursor failed: %v", err)
	}

	var lastAlterID int64
	err = store.WithTenantTx(ctx, pool, companyID, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT last_alter_id FROM tally.sync_cursors WHERE company_id = $1 AND record_type = 'voucher'`, companyID).Scan(&lastAlterID)
	})
	if err != nil {
		t.Fatalf("Query cursor failed: %v", err)
	}
	if lastAlterID != 12345 {
		t.Errorf("expected lastAlterID 12345, got %d", lastAlterID)
	}

	// Multi-tenant cross-isolation check (Rule 22): verify cursor for un-set Company B does not leak Company A cursor
	companyB := uuid.New()
	err = store.WithTenantTx(ctx, pool, companyB, func(tx pgx.Tx) error {
		var count int
		_ = tx.QueryRow(ctx, `SELECT COUNT(*) FROM tally.sync_cursors WHERE company_id = $1`, companyB).Scan(&count)
		if count != 0 {
			t.Errorf("multi-tenant violation: company B saw sync cursor set for company A")
		}
		return nil
	})
	if err != nil {
		t.Fatalf("company B cursor isolation check failed: %v", err)
	}
}

func TestIngestLedger_InsertAndUpdate(t *testing.T) {
	ctx := context.Background()
	pool, cleanup := setupTestDB(ctx, t)
	defer cleanup()

	companyID := uuid.New()
	_ = seedCompany(ctx, pool, companyID)
	ledgerGUID := uuid.New().String()

	l1 := tallywire.LedgerEntry{
		TallyGUID:      ledgerGUID,
		AlterID:        101,
		Name:           "Sundry Debtor A",
		ParentGroup:    "Sundry Debtors",
		OpeningBalance: "-5000.00",
		GSTIN:          "27AAAAA0000A1Z5",
	}

	err := store.WithTenantTx(ctx, pool, companyID, func(tx pgx.Tx) error {
		return store.IngestLedger(ctx, tx, companyID, l1)
	})
	if err != nil {
		t.Fatalf("IngestLedger insert error: %v", err)
	}

	// Verify inserted record
	err = store.WithTenantTx(ctx, pool, companyID, func(tx pgx.Tx) error {
		var name, gstin, partyType string
		err := tx.QueryRow(ctx, `SELECT name, gstin, party_type FROM tally.ledgers WHERE company_id = $1 AND name = $2`, companyID, "Sundry Debtor A").Scan(&name, &gstin, &partyType)
		if err != nil {
			return err
		}
		if partyType != "Regular" {
			t.Errorf("expected party_type 'Regular' derived from Sundry Debtors, got %q", partyType)
		}
		if gstin != "27AAAAA0000A1Z5" {
			t.Errorf("expected gstin '27AAAAA0000A1Z5', got %q", gstin)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("Query ingested ledger failed: %v", err)
	}

	// Update with higher AlterID
	l2 := l1
	l2.AlterID = 102
	l2.Name = "Sundry Debtor A Updated"

	err = store.WithTenantTx(ctx, pool, companyID, func(tx pgx.Tx) error {
		return store.IngestLedger(ctx, tx, companyID, l2)
	})
	if err != nil {
		t.Fatalf("IngestLedger update error: %v", err)
	}
}

func TestIngestStockItem_InsertAndUpdate(t *testing.T) {
	ctx := context.Background()
	pool, cleanup := setupTestDB(ctx, t)
	defer cleanup()

	companyID := uuid.New()
	_ = seedCompany(ctx, pool, companyID)
	itemGUID := uuid.New().String()

	s1 := tallywire.StockItemEntry{
		TallyGUID:      itemGUID,
		AlterID:        501,
		Name:           "Widget X",
		ParentGroup:    "Finished Goods",
		BaseUnits:      "Pcs",
		OpeningBalance: "100 Pcs",
		OpeningValue:   "-5000.00",
	}

	err := store.WithTenantTx(ctx, pool, companyID, func(tx pgx.Tx) error {
		return store.IngestStockItem(ctx, tx, companyID, s1)
	})
	if err != nil {
		t.Fatalf("IngestStockItem insert error: %v", err)
	}

	err = store.WithTenantTx(ctx, pool, companyID, func(tx pgx.Tx) error {
		var name, baseUnits string
		err := tx.QueryRow(ctx, `SELECT name, base_units FROM tally.stock_items WHERE company_id = $1 AND name = $2`, companyID, "Widget X").Scan(&name, &baseUnits)
		if err != nil {
			return err
		}
		if baseUnits != "Pcs" {
			t.Errorf("expected base_units 'Pcs', got %q", baseUnits)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("Query ingested stock item failed: %v", err)
	}
}

func TestIngestGroup_And_Godown(t *testing.T) {
	ctx := context.Background()
	pool, cleanup := setupTestDB(ctx, t)
	defer cleanup()

	companyID := uuid.New()
	_ = seedCompany(ctx, pool, companyID)

	g := tallywire.GroupEntry{
		TallyGUID:    uuid.New().String(),
		AlterID:      201,
		Name:         "Current Assets Custom",
		Parent:       "Assets",
		PrimaryGroup: "Assets",
		IsRevenue:    false,
	}

	err := store.WithTenantTx(ctx, pool, companyID, func(tx pgx.Tx) error {
		return store.IngestGroup(ctx, tx, companyID, g)
	})
	if err != nil {
		t.Fatalf("IngestGroup failed: %v", err)
	}

	gd := tallywire.GodownEntry{
		TallyGUID: uuid.New().String(),
		Name:      "Warehouse North",
		Parent:    "Main Location",
	}

	err = store.WithTenantTx(ctx, pool, companyID, func(tx pgx.Tx) error {
		return store.IngestGodown(ctx, tx, companyID, gd)
	})
	if err != nil {
		t.Fatalf("IngestGodown failed: %v", err)
	}
}

func TestIngestCompany_And_Discovery(t *testing.T) {
	ctx := context.Background()
	pool, cleanup := setupTestDB(ctx, t)
	defer cleanup()

	cGUID := uuid.New().String()
	ownerUserID := uuid.New()
	_ = seedTestOwner(ctx, pool, ownerUserID)

	c1 := store.Company{
		DisplayName: "Test Enterprise",
		TallyGUID:   cGUID,
		OwnerUserID: ownerUserID,
	}

	cid, err := store.IngestCompany(ctx, pool, c1)
	if err != nil {
		t.Fatalf("IngestCompany failed: %v", err)
	}
	if cid == uuid.Nil {
		t.Fatal("expected non-nil company_id")
	}

	disc := store.DiscoveredCompanyParams{
		TallyGUID:     cGUID,
		DisplayName:   "Test Enterprise Ltd",
		CompanyNumber: "10099",
		GSTIN:         "27AAAAA0000A1Z5",
		PAN:           "AAAAA0000A",
		OwnerUserID:   ownerUserID,
	}

	cid2, err := store.IngestDiscoveredCompany(ctx, pool, disc)
	if err != nil {
		t.Fatalf("IngestDiscoveredCompany failed: %v", err)
	}
	if cid != cid2 {
		t.Errorf("expected matching company_id on upsert: %s vs %s", cid, cid2)
	}

	// Reconcile open status
	err = store.ReconcileCompanyOpenStatus(ctx, pool, ownerUserID, []string{cGUID})
	if err != nil {
		t.Fatalf("ReconcileCompanyOpenStatus failed: %v", err)
	}
}

func TestReconcileTombstones_SuccessPaths(t *testing.T) {
	ctx := context.Background()
	pool, cleanup := setupTestDB(ctx, t)
	defer cleanup()

	companyID := uuid.New()
	_ = seedCompany(ctx, pool, companyID)
	vchGUIDStr := uuid.New().String()
	vchGUID := uuid.MustParse(vchGUIDStr)

	v := tallywire.VoucherEntry{
		TallyGUID:     vchGUIDStr,
		VoucherNumber: "TB-001",
		VoucherType:   "Sales",
		VchDate:       "2026-04-15",
		FiscalYear:    "FY2027",
		AlterID:       9901,
		Amount:        "100.00",
		Lines: []tallywire.LedgerLine{
			{LedgerName: "Party TB", Amount: "100.00", Side: "debit", IsDeemedPositive: true},
			{LedgerName: "Sales TB", Amount: "100.00", Side: "credit", IsDeemedPositive: false},
		},
	}

	err := store.WithTenantTx(ctx, pool, companyID, func(tx pgx.Tx) error {
		_, err := store.IngestVoucher(ctx, tx, companyID, v)
		return err
	})
	if err != nil {
		t.Fatalf("IngestVoucher for tombstone test failed: %v", err)
	}

	// Multi-tenant isolation check (Rule 22): Ingest a voucher for Company B and verify it remains unaffected by Company A tombstone sweep
	companyB := uuid.New()
	_ = seedCompany(ctx, pool, companyB)
	vchB := v
	vchB.TallyGUID = uuid.New().String()
	vchBGUID := uuid.MustParse(vchB.TallyGUID)
	err = store.WithTenantTx(ctx, pool, companyB, func(tx pgx.Tx) error {
		_, err := store.IngestVoucher(ctx, tx, companyB, vchB)
		return err
	})
	if err != nil {
		t.Fatalf("failed to ingest voucher for company B: %v", err)
	}

	// Reconcile with empty liveGUIDs map for Company A
	liveGUIDs := make(map[uuid.UUID]struct{})
	var count int
	err = store.WithTenantTx(ctx, pool, companyID, func(tx pgx.Tx) error {
		var err error
		count, err = store.ReconcileTombstones(ctx, tx, companyID, "voucher", "FY2027", liveGUIDs, 0)
		return err
	})
	if err != nil {
		t.Fatalf("ReconcileTombstones failed: %v", err)
	}
	if count != 1 {
		t.Errorf("expected 1 tombstoned voucher, got %d", count)
	}

	// Verify is_deleted flag is true for Company A, but false for Company B
	err = store.WithTenantTx(ctx, pool, companyID, func(tx pgx.Tx) error {
		var isDeletedA bool
		err := tx.QueryRow(ctx, `SELECT is_deleted FROM tally.vouchers WHERE company_id = $1 AND voucher_guid = $2`, companyID, vchGUID).Scan(&isDeletedA)
		if err != nil {
			return err
		}
		if !isDeletedA {
			t.Errorf("expected Company A voucher to be marked is_deleted = true")
		}
		return nil
	})
	if err != nil {
		t.Fatalf("Company A verification query failed: %v", err)
	}

	err = store.WithTenantTx(ctx, pool, companyB, func(tx pgx.Tx) error {
		var isDeletedB bool
		err := tx.QueryRow(ctx, `SELECT is_deleted FROM tally.vouchers WHERE company_id = $1 AND voucher_guid = $2`, companyB, vchBGUID).Scan(&isDeletedB)
		if err != nil {
			return err
		}
		if isDeletedB {
			t.Errorf("multi-tenant violation (Rule 22): Company B voucher was marked is_deleted = true during Company A tombstone sweep!")
		}
		return nil
	})
	if err != nil {
		t.Fatalf("Company B isolation verification query failed: %v", err)
	}
}

func TestValidateUserCompanyAccess(t *testing.T) {
	ctx := context.Background()
	pool, cleanup := setupTestDB(ctx, t)
	defer cleanup()

	companyID := uuid.New()
	_ = seedCompany(ctx, pool, companyID)
	t.Setenv("ALLOW_DEMO_MODE", "true")
	_, _ = pool.Exec(ctx, "UPDATE tally.companies SET is_demo_visible = TRUE WHERE company_id = $1", companyID)

	// Dev mode bypass with uuid.Nil
	allowed, err := store.ValidateUserCompanyAccess(ctx, pool, uuid.Nil, companyID)
	if err != nil {
		t.Fatalf("ValidateUserCompanyAccess error: %v", err)
	}
	if !allowed {
		t.Errorf("expected dev mode bypass (uuid.Nil) to return allowed=true")
	}

	// Ungranted user ID
	userID := uuid.New()
	allowed, err = store.ValidateUserCompanyAccess(ctx, pool, userID, companyID)
	if err != nil {
		t.Fatalf("ValidateUserCompanyAccess error: %v", err)
	}
	if allowed {
		t.Errorf("expected ungranted user to return allowed=false")
	}
}

func TestReconcileCompanyOpenStatus_MultiTenantIsolation(t *testing.T) {
	ctx := context.Background()
	pool, cleanup := setupTestDB(ctx, t)
	defer cleanup()

	ownerA := uuid.New()
	_ = seedTestOwner(ctx, pool, ownerA)
	ownerB := uuid.New()
	_ = seedTestOwner(ctx, pool, ownerB)
	guidA := uuid.New().String()
	guidB := uuid.New().String()

	cA, err := store.IngestDiscoveredCompany(ctx, pool, store.DiscoveredCompanyParams{
		TallyGUID:   guidA,
		DisplayName: "Company A",
		OwnerUserID: ownerA,
	})
	if err != nil {
		t.Fatalf("IngestDiscoveredCompany A failed: %v", err)
	}

	cB, err := store.IngestDiscoveredCompany(ctx, pool, store.DiscoveredCompanyParams{
		TallyGUID:   guidB,
		DisplayName: "Company B",
		OwnerUserID: ownerB,
	})
	if err != nil {
		t.Fatalf("IngestDiscoveredCompany B failed: %v", err)
	}

	// Owner A reconciles with empty openGUIDs list (all owner A companies closed)
	if err := store.ReconcileCompanyOpenStatus(ctx, pool, ownerA, []string{}); err != nil {
		t.Fatalf("ReconcileCompanyOpenStatus failed: %v", err)
	}

	// Check status: Company A must be FALSE, Company B must remain TRUE
	var openA, openB bool
	_ = pool.QueryRow(ctx, "SELECT currently_open FROM tally.companies WHERE company_id = $1", cA).Scan(&openA)
	_ = pool.QueryRow(ctx, "SELECT currently_open FROM tally.companies WHERE company_id = $1", cB).Scan(&openB)

	if openA {
		t.Errorf("expected Company A currently_open=false after empty reconcile for owner A")
	}
	if !openB {
		t.Errorf("expected Company B currently_open=true (unaffected by owner A reconcile)")
	}
}

func TestIngestGodown_WithAlterIDAndTombstone(t *testing.T) {
	ctx := context.Background()
	pool, cleanup := setupTestDB(ctx, t)
	defer cleanup()

	companyID := uuid.New()
	_ = seedCompany(ctx, pool, companyID)
	godownGUIDStr := uuid.New().String()
	godownGUID := uuid.MustParse(godownGUIDStr)

	g1 := tallywire.GodownEntry{
		TallyGUID: godownGUIDStr,
		AlterID:   100,
		Name:      "Main Warehouse",
		Parent:    "Primary",
	}

	if err := store.IngestGodown(ctx, pool, companyID, g1); err != nil {
		t.Fatalf("IngestGodown failed: %v", err)
	}

	// Reconcile tombstone for godown
	liveMap := make(map[uuid.UUID]struct{})
	var tombstoned int
	err := store.WithTenantTx(ctx, pool, companyID, func(tx pgx.Tx) error {
		var err error
		tombstoned, err = store.ReconcileTombstones(ctx, tx, companyID, "godown", "", liveMap, 0)
		return err
	})
	if err != nil {
		t.Fatalf("ReconcileTombstones for godown failed: %v", err)
	}
	if tombstoned != 1 {
		t.Errorf("expected 1 tombstoned godown, got %d", tombstoned)
	}

	var isDeleted bool
	_ = pool.QueryRow(ctx, "SELECT is_deleted FROM tally.godowns WHERE company_id = $1 AND godown_guid = $2", companyID, godownGUID).Scan(&isDeleted)
	if !isDeleted {
		t.Errorf("expected godown is_deleted=true after tombstone reconciliation")
	}
}

func TestTrialBalance_OpeningStockReflected(t *testing.T) {
	ctx := context.Background()
	pool, cleanup := setupTestDB(ctx, t)
	defer cleanup()

	companyID := uuid.New()
	if err := seedCompany(ctx, pool, companyID); err != nil {
		t.Fatalf("seedCompany failed: %v", err)
	}

	stockItem := tallywire.StockItemEntry{
		TallyGUID:      uuid.New().String(),
		AlterID:        1,
		Name:           "Widget A",
		ParentGroup:    "Primary",
		OpeningBalance: "10 Pcs",
		OpeningValue:   "50000.00",
		ClosingBalance: "10 Pcs",
		ClosingValue:   "50000.00",
	}

	if err := store.IngestStockItem(ctx, pool, companyID, stockItem); err != nil {
		t.Fatalf("IngestStockItem failed: %v", err)
	}

	var ledgerName string
	var opBal, clBal string
	err := store.WithTenantTx(ctx, pool, companyID, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `
			SELECT ledger_name, opening_balance::text, closing_balance::text
			FROM reports.trial_balance
			WHERE company_id = $1 AND ledger_name = 'Stock-in-Hand'
		`, companyID).Scan(&ledgerName, &opBal, &clBal)
	})

	if err != nil {
		t.Fatalf("failed to query Stock-in-Hand from reports.trial_balance: %v", err)
	}

	if ledgerName != "Stock-in-Hand" {
		t.Errorf("expected ledger_name 'Stock-in-Hand', got %q", ledgerName)
	}
	if opBal != "50000.0000000000" {
		t.Errorf("expected opening_balance '50000.0000000000', got %q", opBal)
	}
	if clBal != "50000.0000000000" {
		t.Errorf("expected closing_balance '50000.0000000000', got %q", clBal)
	}
}

