package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"flag"
	"fmt"
	"log"
	"os"
	"strings"
	"time"

	"business_data_view/internal/config"
	"business_data_view/migrations"

	"github.com/golang-migrate/migrate/v4"
	_ "github.com/golang-migrate/migrate/v4/database/pgx/v5"
	"github.com/golang-migrate/migrate/v4/source/iofs"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/crypto/bcrypt"
)

func main() {
	if err := config.LoadEnv(); err != nil {
		log.Printf("[Admin CLI Warning]: Failed to load .env file: %v", err)
	}

	if len(os.Args) < 2 {
		printUsage()
		os.Exit(1)
	}

	subcommand := os.Args[1]
	switch subcommand {
	case "create-user":
		handleCreateUser(os.Args[2:])
	case "create-connector-key":
		handleCreateConnectorKey(os.Args[2:])
	case "migrate-force":
		handleMigrateForce(os.Args[2:])
	default:
		fmt.Printf("Unknown subcommand: %s\n\n", subcommand)
		printUsage()
		os.Exit(1)
	}
}

func printUsage() {
	fmt.Println("Usage:")
	fmt.Println("  admin create-user --email=<email> --password=<password> [--name=<full_name>] [--admin]")
	fmt.Println("  admin create-connector-key [--email=<email>] [--company-id=<uuid>]")
	fmt.Println("  admin migrate-force --version=<version_number>")
}

func runMigrations() {
	migratorDSN := os.Getenv("MIGRATION_DATABASE_URL")
	if migratorDSN == "" {
		migratorDSN = os.Getenv("DATABASE_URL")
	}
	if migratorDSN == "" {
		log.Fatalf("FATAL: DATABASE_URL or MIGRATION_DATABASE_URL is not set — add it to your .env file")
	}
	if strings.HasPrefix(migratorDSN, "postgres://") {
		migratorDSN = "pgx5://" + strings.TrimPrefix(migratorDSN, "postgres://")
	} else if strings.HasPrefix(migratorDSN, "postgresql://") {
		migratorDSN = "pgx5://" + strings.TrimPrefix(migratorDSN, "postgresql://")
	}
	d, err := iofs.New(migrations.FS, ".")
	if err != nil {
		log.Printf("[Admin Migrations Warning]: failed to create iofs source: %v", err)
		return
	}
	m, err := migrate.NewWithSourceInstance("iofs", d, migratorDSN)
	if err != nil {
		log.Printf("[Admin Migrations Warning]: failed to create migrator: %v", err)
		return
	}
	defer m.Close()

	if err := m.Up(); err != nil && err != migrate.ErrNoChange {
		log.Printf("[Admin Migrations Warning]: failed to run up migrations: %v", err)
		return
	}
	log.Println("[Migrations]: Schema up-to-date.")
}

func getDBPool(ctx context.Context) *pgxpool.Pool {
	runMigrations()
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		log.Fatalf("FATAL: DATABASE_URL is not set — add it to your .env file")
	}
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		log.Fatalf("FATAL: Failed to connect to database: %v", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		log.Fatalf("FATAL: Database connection unreachable: %v", err)
	}
	return pool
}


func handleCreateUser(args []string) {
	fs := flag.NewFlagSet("create-user", flag.ExitOnError)
	emailFlag := fs.String("email", "", "Email address for the new user account (required)")
	passwordFlag := fs.String("password", "", "Password for the new user account (required)")
	nameFlag := fs.String("name", "", "Full name for the new user account (optional)")
	adminFlag := fs.Bool("admin", false, "Set platform administrator privileges (optional)")
	if err := fs.Parse(args); err != nil {
		log.Fatalf("Failed to parse create-user flags: %v", err)
	}

	if *emailFlag == "" || *passwordFlag == "" {
		log.Fatalf("FATAL: --email and --password are required flags.")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	pool := getDBPool(ctx)
	defer pool.Close()

	hash, err := bcrypt.GenerateFromPassword([]byte(*passwordFlag), bcrypt.DefaultCost)
	if err != nil {
		log.Fatalf("FATAL: Password hashing failed: %v", err)
	}

	fullName := *nameFlag
	if fullName == "" {
		fullName = *emailFlag
	}

	userID := uuid.New()
	query := `
		INSERT INTO tally.users (id, email, password_hash, full_name, is_admin, created_at)
		VALUES ($1, $2, $3, $4, $5, now())
		ON CONFLICT (email) 
		DO UPDATE SET password_hash = EXCLUDED.password_hash, full_name = EXCLUDED.full_name, is_admin = EXCLUDED.is_admin
		RETURNING id, is_admin
	`

	var returnedID uuid.UUID
	var isUserAdmin bool
	err = pool.QueryRow(ctx, query, userID, *emailFlag, string(hash), fullName, *adminFlag).Scan(&returnedID, &isUserAdmin)
	if err != nil {
		log.Fatalf("FATAL: Failed to create or update user: %v", err)
	}

	log.Printf("[Admin CLI Success]: User account configured successfully.")
	log.Printf("  User ID:   %s", returnedID.String())
	log.Printf("  Email:     %s", *emailFlag)
	log.Printf("  Is Admin:  %t", isUserAdmin)
}

func handleCreateConnectorKey(args []string) {
	fs := flag.NewFlagSet("create-connector-key", flag.ExitOnError)
	emailFlag := fs.String("email", "", "Email of user owning the company (optional)")
	companyIDFlag := fs.String("company-id", "", "Company UUID (optional)")
	keyFlag := fs.String("key", "", "Specific API key string to register (optional)")
	if err := fs.Parse(args); err != nil {
		log.Fatalf("Failed to parse create-connector-key flags: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	pool := getDBPool(ctx)
	defer pool.Close()

	var targetCompanyID uuid.UUID
	var companyFound bool
	var ownerID uuid.UUID
	if *companyIDFlag != "" {
		parsed, err := uuid.Parse(*companyIDFlag)
		if err != nil {
			log.Fatalf("FATAL: Invalid company-id UUID format: %v", err)
		}
		targetCompanyID = parsed
		companyFound = true
		_ = pool.QueryRow(ctx, `SELECT owner_user_id FROM tally.companies WHERE company_id = $1`, targetCompanyID).Scan(&ownerID)
	} else {
		if *emailFlag != "" {
			err := pool.QueryRow(ctx, `SELECT id FROM tally.users WHERE email = $1`, *emailFlag).Scan(&ownerID)
			if err != nil {
				log.Fatalf("FATAL: User with email %q not found: %v", *emailFlag, err)
			}
		} else {
			err := pool.QueryRow(ctx, `SELECT id FROM tally.users ORDER BY created_at ASC LIMIT 1`).Scan(&ownerID)
			if err != nil {
				log.Fatalf("FATAL: No user accounts found in database. Create a user first with 'admin create-user'.")
			}
		}

		err := pool.QueryRow(ctx, `SELECT company_id FROM tally.companies WHERE owner_user_id = $1 AND is_active = TRUE ORDER BY registered_at DESC LIMIT 1`, ownerID).Scan(&targetCompanyID)
		if err == nil {
			companyFound = true
		}
	}

	plaintextKey := *keyFlag
	if plaintextKey == "" {
		randomBytes := make([]byte, 32)
		if _, err := rand.Read(randomBytes); err != nil {
			log.Fatalf("FATAL: Failed to generate cryptographic key: %v", err)
		}
		plaintextKey = hex.EncodeToString(randomBytes)
	}

	hash := sha256.Sum256([]byte(plaintextKey))
	keyHash := hex.EncodeToString(hash[:])

	var compIDArg any
	if companyFound || *companyIDFlag != "" {
		compIDArg = targetCompanyID
	} else {
		compIDArg = nil
	}

	var userIDArg any
	if ownerID != uuid.Nil {
		userIDArg = ownerID
	}

	_, err := pool.Exec(ctx, `
		INSERT INTO tally.connector_credentials (hashed_key, company_id, user_id, is_active, created_at)
		VALUES ($1, $2, $3, TRUE, now())
		ON CONFLICT (hashed_key) DO UPDATE SET 
			company_id = EXCLUDED.company_id,
			user_id = COALESCE(EXCLUDED.user_id, tally.connector_credentials.user_id),
			is_active = TRUE
	`, keyHash, compIDArg, userIDArg)

	if err != nil {
		log.Fatalf("FATAL: Failed to store connector credential: %v", err)
	}

	log.Printf("[Admin CLI Success]: Connector API Key registered successfully!")
	if compIDArg != nil {
		log.Printf("  Company ID: %s", targetCompanyID.String())
	} else {
		log.Printf("  Company ID: (Pending - will auto-bind upon first Tally discovery)")
	}
	log.Printf("  API Key:    %s", plaintextKey)
	log.Printf("\n[IMPORTANT]: Set CONNECTOR_API_KEY=%s in your .env file or pass via -api-key flag to tally_connector.", plaintextKey)
}

func handleMigrateForce(args []string) {
	fs := flag.NewFlagSet("migrate-force", flag.ExitOnError)
	versionFlag := fs.Int("version", -1, "Version number to force in schema_migrations (required)")
	if err := fs.Parse(args); err != nil {
		log.Fatalf("Failed to parse migrate-force flags: %v", err)
	}

	if *versionFlag < 0 {
		log.Fatalf("FATAL: --version=<int> is required.")
	}

	migratorDSN := os.Getenv("MIGRATION_DATABASE_URL")
	if migratorDSN == "" {
		migratorDSN = os.Getenv("DATABASE_URL")
	}
	if migratorDSN == "" {
		log.Fatalf("FATAL: DATABASE_URL or MIGRATION_DATABASE_URL is not set — add it to your .env file")
	}
	if strings.HasPrefix(migratorDSN, "postgres://") {
		migratorDSN = "pgx5://" + strings.TrimPrefix(migratorDSN, "postgres://")
	} else if strings.HasPrefix(migratorDSN, "postgresql://") {
		migratorDSN = "pgx5://" + strings.TrimPrefix(migratorDSN, "postgresql://")
	}
	d, err := iofs.New(migrations.FS, ".")
	if err != nil {
		log.Fatalf("failed to create iofs source: %v", err)
	}
	m, err := migrate.NewWithSourceInstance("iofs", d, migratorDSN)
	if err != nil {
		log.Fatalf("failed to create migrator: %v", err)
	}
	defer m.Close()

	if err := m.Force(*versionFlag); err != nil {
		log.Fatalf("FATAL: Failed to force migration version %d: %v", *versionFlag, err)
	}
	log.Printf("[Admin CLI Success]: Forced database migration version to %d (dirty flag cleared).", *versionFlag)
}



