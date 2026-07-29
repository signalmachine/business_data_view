// Package store provides native pgx/v5 database access, transactional primitives,
// and high-precision APD arithmetic balance checking for the Business Data View unified accounting ledger.
//
// NOTE: DBTX MUST NOT include CopyFrom. PostgreSQL binary COPY protocol operations cannot be safely
// rolled back inside savepoint transactions without corrupting connection protocol state (Rule #1).
package store

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// DBTX is the common database interface satisfied by both *pgxpool.Pool and pgx.Tx,
// enabling transaction-agnostic query execution.
type DBTX interface {
	Exec(ctx context.Context, sql string, arguments ...any) (pgconn.CommandTag, error)
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// Store wraps a native pgxpool.Pool connection pool.
type Store struct {
	pool *pgxpool.Pool
}

// New initializes a new Store with production-tuned connection pool settings.
func New(ctx context.Context, dsn string) (*Store, error) {
	config, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, err
	}

	config.MaxConns = 25
	config.MinConns = 5
	config.MaxConnLifetime = 30 * time.Minute
	config.MaxConnIdleTime = 10 * time.Minute

	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		return nil, err
	}

	return &Store{pool: pool}, nil
}

// Pool returns the underlying *pgxpool.Pool instance.
func (s *Store) Pool() *pgxpool.Pool {
	return s.pool
}

// Close closes the database connection pool.
func (s *Store) Close() {
	if s.pool != nil {
		s.pool.Close()
	}
}
