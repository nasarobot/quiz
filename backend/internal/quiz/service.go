package quiz

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"quiz/internal/db"
	"quiz/internal/question"
)

// ErrNotFound means the quiz doesn't exist or belongs to another host. The two cases are
// deliberately the same, so IDs can't be probed (docs/rest-api.md → Ownership).
var ErrNotFound = errors.New("quiz not found")

// Service holds quiz CRUD and its database access.
type Service struct {
	pool *pgxpool.Pool
}

func NewService(pool *pgxpool.Pool) *Service {
	return &Service{pool: pool}
}

// querier is the part of the pgx API that both the pool and a transaction (pgx.Tx) have, so
// loadQuiz can run either on its own or inside a save's transaction.
//
// Go interfaces are satisfied implicitly: *pgxpool.Pool and pgx.Tx never mention querier, they
// just happen to have these methods, and that is enough.
type querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// List returns the host's quizzes, most recently updated first.
//
// session_count and last_played_at count only sessions that were started: a session created
// but never started doesn't make the quiz "played".
func (s *Service) List(ctx context.Context, userID string) ([]Summary, error) {
	var list []Summary
	err := db.WithRetry(ctx, func(ctx context.Context) error {
		rows, err := s.pool.Query(ctx, `
			select q.id, q.title,
			       (select count(*) from questions where quiz_id = q.id),
			       count(s.id), max(s.started_at), q.updated_at
			from quizzes q
			left join sessions s on s.quiz_id = q.id and s.started_at is not null
			where q.user_id = $1
			group by q.id
			order by q.updated_at desc`, userID)
		if err != nil {
			return err
		}
		// Rows hold a connection until closed; defer makes sure that happens on every return.
		defer rows.Close()

		list = []Summary{} // reset on retry; and encodes as [] rather than null when empty
		for rows.Next() {
			var sm Summary
			if err := rows.Scan(&sm.ID, &sm.Title, &sm.QuestionCount, &sm.SessionCount,
				&sm.LastPlayedAt, &sm.UpdatedAt); err != nil {
				return err
			}
			list = append(list, sm)
		}
		// rows.Next returns false both at the end and on an error; rows.Err tells them apart.
		return rows.Err()
	})
	if err != nil {
		return nil, fmt.Errorf("list quizzes: %w", err)
	}
	return list, nil
}

// Get returns one quiz with its questions, or ErrNotFound.
func (s *Service) Get(ctx context.Context, userID, quizID string) (Quiz, error) {
	var quiz Quiz
	err := db.WithRetry(ctx, func(ctx context.Context) error {
		var err error
		quiz, err = loadQuiz(ctx, s.pool, userID, quizID)
		return err
	})
	if err != nil {
		return Quiz{}, wrap("get quiz", err)
	}
	return quiz, nil
}

// Create saves a new quiz with its questions.
//
// Errors: validate.Errors, or an unexpected (internal) error.
func (s *Service) Create(ctx context.Context, userID string, in Input) (Quiz, error) {
	in.normalize()
	if v := in.check(); len(v) > 0 {
		return Quiz{}, v
	}

	var quiz Quiz
	err := db.WithRetry(ctx, func(ctx context.Context) error {
		// BeginFunc starts a transaction, runs the function, and commits if it returns nil or
		// rolls back if it returns an error. Inside a retry, a failed attempt leaves nothing
		// behind, so the next attempt starts clean.
		return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
			var quizID string
			err := tx.QueryRow(ctx,
				`insert into quizzes (user_id, title) values ($1, $2) returning id`,
				userID, in.Title,
			).Scan(&quizID)
			if err != nil {
				return err
			}
			if err := insertQuestions(ctx, tx, quizID, in.Questions); err != nil {
				return err
			}
			quiz, err = loadQuiz(ctx, tx, userID, quizID)
			return err
		})
	})
	if err != nil {
		return Quiz{}, fmt.Errorf("create quiz: %w", err)
	}
	return quiz, nil
}

// Update replaces the quiz's title and all of its questions in one transaction
// (docs/rest-api.md → Quizzes). Sessions already created keep their own copies.
//
// Errors: validate.Errors, ErrNotFound, or an unexpected (internal) error.
func (s *Service) Update(ctx context.Context, userID, quizID string, in Input) (Quiz, error) {
	in.normalize()
	if v := in.check(); len(v) > 0 {
		return Quiz{}, v
	}

	var quiz Quiz
	err := db.WithRetry(ctx, func(ctx context.Context) error {
		return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
			// The user_id condition is the ownership check: another host's quiz matches no row.
			tag, err := tx.Exec(ctx,
				`update quizzes set title = $1, updated_at = now() where id = $2 and user_id = $3`,
				in.Title, quizID, userID)
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				return ErrNotFound // not transient: WithRetry stops, BeginFunc rolls back
			}

			if _, err := tx.Exec(ctx, `delete from questions where quiz_id = $1`, quizID); err != nil {
				return err
			}
			if err := insertQuestions(ctx, tx, quizID, in.Questions); err != nil {
				return err
			}
			quiz, err = loadQuiz(ctx, tx, userID, quizID)
			return err
		})
	})
	if err != nil {
		return Quiz{}, wrap("update quiz", err)
	}
	return quiz, nil
}

// Delete removes the quiz; its questions go with it (on delete cascade). Past sessions stay, with
// quiz_id set to null.
//
// Errors: ErrNotFound, or an unexpected (internal) error.
func (s *Service) Delete(ctx context.Context, userID, quizID string) error {
	err := db.WithRetry(ctx, func(ctx context.Context) error {
		tag, err := s.pool.Exec(ctx,
			`delete from quizzes where id = $1 and user_id = $2`, quizID, userID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		return nil
	})
	return wrap("delete quiz", err)
}

// insertQuestions inserts the questions with position = their index in the list.
//
// A pgx.Batch sends all the inserts to Postgres in one round trip instead of one per question.
func insertQuestions(ctx context.Context, tx pgx.Tx, quizID string, questions []question.Input) error {
	if len(questions) == 0 {
		return nil
	}
	batch := &pgx.Batch{}
	for i, q := range questions {
		batch.Queue(`
			insert into questions (quiz_id, position, text, options, correct_index, time_limit_seconds)
			values ($1, $2, $3, $4, $5, $6)`,
			quizID, i, q.Text, q.Options, q.CorrectIndex, *q.TimeLimitSeconds)
	}
	// Close waits for every queued insert and returns the first error, if any.
	return tx.SendBatch(ctx, batch).Close()
}

// loadQuiz reads a quiz and its questions in order, or returns ErrNotFound.
func loadQuiz(ctx context.Context, q querier, userID, quizID string) (Quiz, error) {
	var quiz Quiz
	err := q.QueryRow(ctx,
		`select id, title, created_at, updated_at from quizzes where id = $1 and user_id = $2`,
		quizID, userID,
	).Scan(&quiz.ID, &quiz.Title, &quiz.CreatedAt, &quiz.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Quiz{}, ErrNotFound
	}
	if err != nil {
		return Quiz{}, err
	}

	rows, err := q.Query(ctx, `
		select id, position, text, options, correct_index, time_limit_seconds
		from questions where quiz_id = $1 order by position`, quizID)
	if err != nil {
		return Quiz{}, err
	}
	defer rows.Close()

	quiz.Questions = []question.Question{} // [] rather than null for a quiz with no questions
	for rows.Next() {
		var qn question.Question
		if err := rows.Scan(&qn.ID, &qn.Position, &qn.Text, &qn.Options, &qn.CorrectIndex,
			&qn.TimeLimitSeconds); err != nil {
			return Quiz{}, err
		}
		quiz.Questions = append(quiz.Questions, qn)
	}
	return quiz, rows.Err()
}

// wrap adds context to unexpected errors but returns ErrNotFound unchanged, which keeps the
// handler's errors.Is(err, ErrNotFound) check simple to read. nil stays nil.
func wrap(op string, err error) error {
	if err == nil || errors.Is(err, ErrNotFound) {
		return err
	}
	return fmt.Errorf("%s: %w", op, err)
}
