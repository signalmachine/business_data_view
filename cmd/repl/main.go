package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"time"

	"business_data_view/internal/config"
	"business_data_view/internal/repl"
	"github.com/jackc/pgx/v5/pgxpool"
)

func main() {
	if err := config.LoadEnv(); err != nil {
		log.Printf("[Config Warning]: Failed to load .env file: %v", err)
	}

	dsn := flag.String("dsn", os.Getenv("DATABASE_URL"), "PostgreSQL DSN")
	companyID := flag.String("company", os.Getenv("COMPANY_ID"), "Company UUID context")
	flag.Parse()

	if *dsn == "" {
		log.Fatalf("FATAL: DATABASE_URL is not set and no -dsn flag was provided. Add DATABASE_URL to your .env file.")
	}
	if *companyID == "" {
		fmt.Println("Warning: No -company flag provided. Using default zero UUID context.")
		*companyID = "00000000-0000-0000-0000-000000000000"
	}

	ctx := context.Background()
	pool, err := pgxpool.New(ctx, *dsn)
	if err != nil {
		log.Fatalf("FATAL: Failed to initialize database pool: %v", err)
	}
	defer pool.Close()

	pingCtx, pingCancel := context.WithTimeout(ctx, 5*time.Second)
	defer pingCancel()

	if err := pool.Ping(pingCtx); err != nil {
		log.Fatalf("FATAL: Database is unavailable: %v. Cannot start REPL shell.", err)
	}

	shell, err := repl.New(pool, *companyID)
	if err != nil {
		log.Fatalf("Failed to initialize REPL shell: %v", err)
	}

	shell.Run()
}
