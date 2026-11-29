package session

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"quiz/internal/db"
	"quiz/internal/validate"
)

// maxRoomCodeAttempts is how many fresh codes Create tries before giving up. With 32^6 (about a
// billion) codes and a handful of live sessions, even a second attempt is very unlikely.
const maxRoomCodeAttempts = 5

var (
	// ErrNotFound means the session (or quiz, or question) doesn't exist or belongs to another
	// host; the two cases look the same so IDs can't be probed.
	ErrNotFound = errors.New("not found")

	// ErrInvalidState means the action isn't allowed in the current status, e.g. invalidating
	// a question before the session has ended.
	ErrInvalidState = errors.New("invalid state")
)

// errNoQuestions is the validation error for starting a session from an empty quiz.
var errNoQuestions = validate.Errors{"questions": "quiz has no questions"}

// Service holds the REST side of sessions and its database access.
type Service struct {
	pool *pgxpool.Pool
}

func NewService(pool *pgxpool.Pool) *Service {
	return &Service{pool: pool}
}

// querier is what both the pool and a transaction provide (see the same type in internal/quiz).
type querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// Create makes a waiting session from a quiz, with a new room code, and copies the quiz's
// questions into it, all in one transaction (docs/schema.md → Snapshot rule).
//
// Errors: ErrNotFound, validate.Errors (quiz has no questions), or an unexpected error.
func (s *Service) Create(ctx context.Context, userID, quizID string) (Created, error) {
	// Two kinds of retry, one inside the other:
	//   - outer loop: the room code is already used by a live session → try a new code;
	//   - WithRetry: a transient database failure → run the same transaction again.
	for attempt := 1; attempt <= maxRoomCodeAttempts; attempt++ {
		code, err := newRoomCode()
		if err != nil {
			return Created{}, err
		}

		created := Created{RoomCode: code, Status: StatusWaiting}
		err = db.WithRetry(ctx, func(ctx context.Context) error {
			return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
				// insert ... select copies the quiz title and checks ownership in one statement:
				// if the quiz isn't this host's, the select finds nothing and no row is inserted.
				err := tx.QueryRow(ctx, `
					insert into sessions (user_id, quiz_id, quiz_title, room_code)
					select user_id, id, title, $3 from quizzes where id = $1 and user_id = $2
					returning id`,
					quizID, userID, code,
				).Scan(&created.ID)
				if errors.Is(err, pgx.ErrNoRows) {
					return ErrNotFound
				}
				if err != nil {
					return err
				}

				// Copy the questions (SQL from docs/schema.md → session_questions).
				tag, err := tx.Exec(ctx, `
					insert into session_questions
					  (session_id, position, text, options, correct_index, time_limit_seconds)
					select $1, (row_number() over (order by position)) - 1,
					       text, options, correct_index, time_limit_seconds
					from questions
					where quiz_id = $2`,
					created.ID, quizID)
				if err != nil {
					return err
				}
				// Checked on what was actually copied, so a quiz emptied by a concurrent save
				// can't slip through. Returning an error rolls the session insert back too.
				if tag.RowsAffected() == 0 {
					return errNoQuestions
				}
				return nil
			})
		})

		if db.IsUniqueViolation(err, "sessions_live_room_code_key") {
			continue // code taken by a live session; loop round for a new one
		}
		if err != nil {
			return Created{}, wrap("create session", err)
		}
		return created, nil
	}
	return Created{}, fmt.Errorf("create session: no free room code after %d attempts", maxRoomCodeAttempts)
}

// List returns the host's sessions, newest first.
func (s *Service) List(ctx context.Context, userID string) ([]Summary, error) {
	var list []Summary
	err := db.WithRetry(ctx, func(ctx context.Context) error {
		rows, err := s.pool.Query(ctx, `
			select s.id, s.quiz_title, s.room_code, s.status,
			       (select count(*) from participants where session_id = s.id),
			       s.created_at, s.started_at, s.ended_at
			from sessions s
			where s.user_id = $1
			order by s.created_at desc`, userID)
		if err != nil {
			return err
		}
		defer rows.Close()

		list = []Summary{}
		for rows.Next() {
			var sm Summary
			if err := rows.Scan(&sm.ID, &sm.QuizTitle, &sm.RoomCode, &sm.Status,
				&sm.ParticipantCount, &sm.CreatedAt, &sm.StartedAt, &sm.EndedAt); err != nil {
				return err
			}
			list = append(list, sm)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, fmt.Errorf("list sessions: %w", err)
	}
	return list, nil
}

// Get returns a session with its questions and leaderboard, or ErrNotFound.
func (s *Service) Get(ctx context.Context, userID, sessionID string) (Detail, error) {
	var detail Detail
	err := db.WithRetry(ctx, func(ctx context.Context) error {
		var err error
		detail, err = loadDetail(ctx, s.pool, userID, sessionID)
		return err
	})
	if err != nil {
		return Detail{}, wrap("get session", err)
	}
	return detail, nil
}

// Invalidate marks a completed question of an ended session as invalidated and recalculates
// every participant's score from the remaining valid answers, in one transaction. Answer rows are
// kept (docs/schema.md → Score handling).
//
// Errors: ErrNotFound, ErrInvalidState, or an unexpected error.
func (s *Service) Invalidate(ctx context.Context, userID, sessionID, questionID string) (Detail, error) {
	var detail Detail
	err := db.WithRetry(ctx, func(ctx context.Context) error {
		return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
			// "for update" locks the rows until commit, so two invalidations of the same
			// question (a double click) run one after the other: the second sees "invalidated"
			// and gets 409, instead of both passing the check.
			var sessionStatus, questionStatus string
			err := tx.QueryRow(ctx, `
				select s.status, sq.status
				from sessions s
				join session_questions sq on sq.session_id = s.id
				where s.id = $1 and s.user_id = $2 and sq.id = $3
				for update`,
				sessionID, userID, questionID,
			).Scan(&sessionStatus, &questionStatus)
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrNotFound
			}
			if err != nil {
				return err
			}
			if sessionStatus != StatusEnded || questionStatus != QuestionCompleted {
				return ErrInvalidState
			}

			if _, err := tx.Exec(ctx,
				`update session_questions set status = $1 where id = $2`,
				QuestionInvalidated, questionID); err != nil {
				return err
			}

			// Recalculate totals from scratch (SQL from docs/schema.md → Score handling). Only
			// completed questions count, the same rule as during the live game: a question left
			// `active` by a crash mid-question has some answers saved but was never scored, and
			// must not start counting now.
			if _, err := tx.Exec(ctx, `
				update participants p
				set score = coalesce((
				  select sum(a.points)
				  from answers a
				  join session_questions sq on sq.id = a.session_question_id
				  where a.participant_id = p.public_id and sq.status = 'completed'
				), 0)
				where p.session_id = $1`, sessionID); err != nil {
				return err
			}

			detail, err = loadDetail(ctx, tx, userID, sessionID)
			return err
		})
	})
	if err != nil {
		return Detail{}, wrap("invalidate question", err)
	}
	return detail, nil
}

// loadDetail reads a session, its questions with answer counts, and its leaderboard.
func loadDetail(ctx context.Context, q querier, userID, sessionID string) (Detail, error) {
	var d Detail
	err := q.QueryRow(ctx, `
		select id, quiz_id, quiz_title, room_code, status, created_at, started_at, ended_at
		from sessions where id = $1 and user_id = $2`,
		sessionID, userID,
	).Scan(&d.ID, &d.QuizID, &d.QuizTitle, &d.RoomCode, &d.Status,
		&d.CreatedAt, &d.StartedAt, &d.EndedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Detail{}, ErrNotFound
	}
	if err != nil {
		return Detail{}, err
	}

	if d.Questions, err = loadQuestions(ctx, q, sessionID); err != nil {
		return Detail{}, err
	}
	if d.Leaderboard, err = loadLeaderboard(ctx, q, sessionID); err != nil {
		return Detail{}, err
	}
	return d, nil
}

// loadQuestions reads the session's questions in order, with how many answered each and how
// many were correct. The left join keeps questions nobody answered (counts 0).
func loadQuestions(ctx context.Context, q querier, sessionID string) ([]Question, error) {
	rows, err := q.Query(ctx, `
		select sq.id, sq.position, sq.text, sq.options, sq.correct_index, sq.time_limit_seconds,
		       sq.status,
		       count(a.participant_id),
		       count(*) filter (where a.is_correct)
		from session_questions sq
		left join answers a on a.session_question_id = sq.id
		where sq.session_id = $1
		group by sq.id
		order by sq.position`, sessionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	questions := []Question{}
	for rows.Next() {
		var qn Question
		if err := rows.Scan(&qn.ID, &qn.Position, &qn.Text, &qn.Options, &qn.CorrectIndex,
			&qn.TimeLimitSeconds, &qn.Status, &qn.AnswerCount, &qn.CorrectCount); err != nil {
			return nil, err
		}
		questions = append(questions, qn)
	}
	return questions, rows.Err()
}

// loadLeaderboard reads every participant ranked by score. rank() gives tied scores the same
// rank and skips the next ones (1, 2, 2, 4), as docs/scoring.md specifies. Ties have no further
// ordering.
func loadLeaderboard(ctx context.Context, q querier, sessionID string) ([]LeaderboardEntry, error) {
	rows, err := q.Query(ctx, `
		select public_id, display_name, score, rank() over (order by score desc)
		from participants
		where session_id = $1
		order by score desc`, sessionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	board := []LeaderboardEntry{}
	for rows.Next() {
		var e LeaderboardEntry
		if err := rows.Scan(&e.PublicID, &e.DisplayName, &e.Score, &e.Rank); err != nil {
			return nil, err
		}
		board = append(board, e)
	}
	return board, rows.Err()
}

// wrap adds context to unexpected errors but leaves the errors the handler checks for
// (ErrNotFound, ErrInvalidState, validate.Errors) unchanged. nil stays nil.
func wrap(op string, err error) error {
	var v validate.Errors
	if err == nil || errors.Is(err, ErrNotFound) || errors.Is(err, ErrInvalidState) || errors.As(err, &v) {
		return err
	}
	return fmt.Errorf("%s: %w", op, err)
}
