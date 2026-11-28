package db

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// fastRetries shortens the delays for the duration of one test.
func fastRetries(t *testing.T) {
	t.Helper()
	oldBase, oldMax := baseDelay, maxDelay
	baseDelay, maxDelay = time.Millisecond, 2*time.Millisecond
	t.Cleanup(func() { baseDelay, maxDelay = oldBase, oldMax })
}

func pgError(code string) error {
	return &pgconn.PgError{Code: code}
}

func TestIsTransient(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want bool
	}{
		{"nil", nil, false},
		{"deadlock", pgError(codeDeadlockDetected), true},
		{"serialization failure", pgError(codeSerializationFailure), true},
		{"too many connections", pgError(codeTooManyConnections), true},
		{"connection exception class 08", pgError("08006"), true},
		{"admin shutdown", pgError(codeAdminShutdown), true},
		{"wrapped deadlock", fmt.Errorf("save quiz: %w", pgError(codeDeadlockDetected)), true},
		{"unique violation", pgError(codeUniqueViolation), false},
		{"syntax error", pgError("42601"), false},
		{"no rows", pgx.ErrNoRows, false},
		{"context canceled", context.Canceled, false},
		{"deadline exceeded", context.DeadlineExceeded, false},
		{"plain error", errors.New("boom"), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := IsTransient(tt.err); got != tt.want {
				t.Errorf("IsTransient(%v) = %v, want %v", tt.err, got, tt.want)
			}
		})
	}
}

func TestWithRetrySucceedsAfterTransientErrors(t *testing.T) {
	fastRetries(t)
	calls := 0
	err := WithRetry(context.Background(), func(ctx context.Context) error {
		calls++
		if calls < 3 {
			return pgError(codeDeadlockDetected)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("err = %v, want nil", err)
	}
	if calls != 3 {
		t.Errorf("calls = %d, want 3", calls)
	}
}

func TestWithRetryStopsOnPermanentError(t *testing.T) {
	fastRetries(t)
	calls := 0
	want := pgError(codeUniqueViolation)
	err := WithRetry(context.Background(), func(ctx context.Context) error {
		calls++
		return want
	})
	if !errors.Is(err, want) {
		t.Fatalf("err = %v, want %v", err, want)
	}
	if calls != 1 {
		t.Errorf("calls = %d, want 1", calls)
	}
}

func TestWithRetryGivesUpAfterMaxAttempts(t *testing.T) {
	fastRetries(t)
	calls := 0
	err := WithRetry(context.Background(), func(ctx context.Context) error {
		calls++
		return pgError(codeDeadlockDetected)
	})
	if err == nil {
		t.Fatal("err = nil, want the last transient error")
	}
	if calls != maxAttempts {
		t.Errorf("calls = %d, want %d", calls, maxAttempts)
	}
}

func TestWithRetryStopsWhenContextCancelled(t *testing.T) {
	// Real (long) delays: the context is cancelled during the first wait.
	ctx, cancel := context.WithCancel(context.Background())
	calls := 0
	err := WithRetry(ctx, func(ctx context.Context) error {
		calls++
		cancel()
		return pgError(codeDeadlockDetected)
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	if calls != 1 {
		t.Errorf("calls = %d, want 1", calls)
	}
}

func TestIsUniqueViolation(t *testing.T) {
	err := &pgconn.PgError{Code: codeUniqueViolation, ConstraintName: "users_email_key"}

	if !IsUniqueViolation(err, "") {
		t.Error("should match any constraint when name is empty")
	}
	if !IsUniqueViolation(fmt.Errorf("signup: %w", err), "users_email_key") {
		t.Error("should match the named constraint through wrapping")
	}
	if IsUniqueViolation(err, "sessions_live_room_code_key") {
		t.Error("should not match a different constraint")
	}
	if IsUniqueViolation(pgError(codeDeadlockDetected), "") {
		t.Error("deadlock is not a unique violation")
	}
}
