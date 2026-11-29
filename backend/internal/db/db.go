// Package db creates the shared Postgres connection pool.
//
// There is exactly one *pgxpool.Pool per server. It is created in main.go and passed to every
// service that needs the database. The pool is safe for concurrent use: any goroutine may call
// it. Each query borrows a connection and returns it when done; if all connections are busy,
// the caller waits until one is free or until its context deadline passes.
package db

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Pool limits. Supabase's free tier is a small shared database, so the pool stays small.
const (
	maxConns          = 10
	minConns          = 0 // hold no idle connections open on the shared database
	maxConnIdleTime   = 5 * time.Minute
	maxConnLifetime   = 30 * time.Minute
	healthCheckPeriod = 1 * time.Minute
)

// NewPool creates the connection pool and checks that the database is reachable.
//
// It pings the database before returning, so a wrong DATABASE_URL fails at startup instead of
// on the first request. The caller owns the pool and must call pool.Close() on shutdown.
func NewPool(ctx context.Context, databaseURL string) (*pgxpool.Pool, error) {
	cfg, err := pgxpool.ParseConfig(databaseURL)
	if err != nil {
		// %w wraps the original error, so callers can still inspect it with errors.Is / errors.As.
		return nil, fmt.Errorf("parse DATABASE_URL: %w", err)
	}

	cfg.MaxConns = maxConns
	cfg.MinConns = minConns
	cfg.MaxConnIdleTime = maxConnIdleTime
	cfg.MaxConnLifetime = maxConnLifetime
	cfg.HealthCheckPeriod = healthCheckPeriod

	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("create pool: %w", err)
	}

	if err := pool.Ping(ctx); err != nil {
		pool.Close() // don't leak the pool when returning an error
		return nil, fmt.Errorf("ping database: %w", err)
	}

	return pool, nil
}
