package session

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"quiz/internal/db"
)

// store is every database write a hub makes (docs/architecture.md → Database write paths).
// The hub depends on this interface rather than on the pool, so its tests can use a fake and
// run without Postgres.
//
// Each method retries transient failures. The `where status = ...` guards make every write safe
// to repeat and stop a status from ever moving backwards.
type store interface {
	startSession(ctx context.Context, sessionID string, at time.Time) error
	publishQuestion(ctx context.Context, questionID string, at time.Time) error
	completeQuestion(ctx context.Context, questionID string, at time.Time, scores []scoreEntry) error
	invalidateQuestion(ctx context.Context, questionID string) error
	endSession(ctx context.Context, sessionID string, at time.Time) error
}

// pgStore is the real store.
type pgStore struct {
	pool *pgxpool.Pool
}

// exec runs one statement with retry.
func (s *pgStore) exec(ctx context.Context, sql string, args ...any) error {
	return db.WithRetry(ctx, func(ctx context.Context) error {
		_, err := s.pool.Exec(ctx, sql, args...)
		return err
	})
}

func (s *pgStore) startSession(ctx context.Context, sessionID string, at time.Time) error {
	return s.exec(ctx, `
		update sessions set status = 'active', started_at = $2
		where id = $1 and status = 'waiting'`, sessionID, at)
}

func (s *pgStore) publishQuestion(ctx context.Context, questionID string, at time.Time) error {
	return s.exec(ctx, `
		update session_questions set status = 'active', started_at = $2
		where id = $1 and status = 'pending'`, questionID, at)
}

// completeQuestion marks the question completed and writes every participant's total score, in
// one transaction. Totals rather than increments, so a retry cannot add points twice
// (docs/schema.md → Score handling).
func (s *pgStore) completeQuestion(ctx context.Context, questionID string, at time.Time, scores []scoreEntry) error {
	ids := make([]string, len(scores))
	totals := make([]int, len(scores))
	for i, e := range scores {
		ids[i] = e.PublicID
		totals[i] = e.Score
	}

	return db.WithRetry(ctx, func(ctx context.Context) error {
		return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, `
				update session_questions set status = 'completed', ended_at = $2
				where id = $1 and status = 'active'`, questionID, at); err != nil {
				return err
			}
			_, err := tx.Exec(ctx, `
				update participants p
				set score = s.score
				from unnest($1::uuid[], $2::int[]) as s(public_id, score)
				where p.public_id = s.public_id`, ids, totals)
			return err
		})
	})
}

func (s *pgStore) invalidateQuestion(ctx context.Context, questionID string) error {
	return s.exec(ctx, `
		update session_questions set status = 'invalidated'
		where id = $1 and status = 'pending'`, questionID)
}

func (s *pgStore) endSession(ctx context.Context, sessionID string, at time.Time) error {
	return s.exec(ctx, `
		update sessions set status = 'ended', ended_at = $2
		where id = $1 and status <> 'ended'`, sessionID, at)
}
