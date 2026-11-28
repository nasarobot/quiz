package db

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
)

// Retry settings (docs/architecture.md → Retry with backoff). Variables rather than constants
// only so tests can shorten the delays.
var (
	maxAttempts = 5
	baseDelay   = 100 * time.Millisecond
	maxDelay    = 2 * time.Second
)

// Postgres error codes (SQLSTATE) this package checks for.
// Full list: https://www.postgresql.org/docs/current/errcodes-appendix.html
const (
	codeUniqueViolation      = "23505"
	codeSerializationFailure = "40001"
	codeDeadlockDetected     = "40P01"
	codeTooManyConnections   = "53300"
	codeAdminShutdown        = "57P01"
	codeCrashShutdown        = "57P02"
	codeCannotConnectNow     = "57P03"
)

// WithRetry runs fn, and runs it again if it fails with a transient error, waiting longer each
// time (100 ms, 200 ms, 400 ms, 800 ms; capped at 2 s), up to 5 attempts in total.
//
// Non-transient errors (constraint violations, bad SQL, "no rows") are returned immediately.
// If ctx is cancelled while waiting, WithRetry stops and returns ctx's error.
//
// fn must be safe to run more than once. When a write spans several statements, put the whole
// transaction inside fn, so a retry starts the transaction again from the beginning:
//
//	err := db.WithRetry(ctx, func(ctx context.Context) error {
//		return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error { ... })
//	})
func WithRetry(ctx context.Context, fn func(ctx context.Context) error) error {
	delay := baseDelay
	var err error

	for attempt := 1; attempt <= maxAttempts; attempt++ {
		err = fn(ctx)
		if err == nil || !IsTransient(err) || attempt == maxAttempts {
			return err
		}

		// Wait before the next attempt, but give up early if ctx is cancelled. A select waits
		// for whichever channel is ready first.
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}

		delay *= 2
		if delay > maxDelay {
			delay = maxDelay
		}
	}
	return err
}

// IsTransient reports whether err is worth retrying: the failure is likely temporary (a dropped
// connection, the database restarting or overloaded, a deadlock) rather than a problem with
// the query itself.
func IsTransient(err error) bool {
	if err == nil {
		return false
	}
	// Cancellation and timeouts are the caller's decision to stop; don't fight them.
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return false
	}

	// errors.As looks through wrapped errors (fmt.Errorf("...: %w", err)) for a *pgconn.PgError,
	// which is an error reported by the Postgres server itself.
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		switch pgErr.Code {
		case codeSerializationFailure, codeDeadlockDetected, codeTooManyConnections,
			codeAdminShutdown, codeCrashShutdown, codeCannotConnectNow:
			return true
		}
		// SQLSTATE class 08 = connection exceptions.
		return len(pgErr.Code) == 5 && pgErr.Code[:2] == "08"
	}

	// Could not open a connection at all (network down, pooler unreachable).
	var connectErr *pgconn.ConnectError
	if errors.As(err, &connectErr) {
		return true
	}

	// pgx reports that the failure happened before anything was sent to the server, so running
	// the query again cannot apply it twice.
	return pgconn.SafeToRetry(err)
}

// IsUniqueViolation reports whether err is a unique-constraint violation, optionally for one
// specific constraint or index (pass "" to match any).
//
// Used for: duplicate email on signup (users_email_key), and room-code collisions on session
// creation (sessions_live_room_code_key).
func IsUniqueViolation(err error, constraint string) bool {
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != codeUniqueViolation {
		return false
	}
	return constraint == "" || pgErr.ConstraintName == constraint
}
