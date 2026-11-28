// Package dbwriter is the single goroutine that writes answers to Postgres.
//
// Every hub sends its scored answers here (docs/architecture.md → Answer write path). The writer
// collects them from all sessions into one batch and inserts the batch in one statement when it
// reaches batchSize answers or every flushInterval, whichever comes first.
//
// The batch is owned by the writer goroutine alone: hubs never touch it, they only send Answer
// values on a channel. That is why there is no mutex here (docs/concurrency.md).
package dbwriter

import (
	"context"
	"log"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"quiz/internal/db"
)

const (
	batchSize     = 100                    // flush as soon as this many answers are waiting
	flushInterval = 500 * time.Millisecond // ...or this often, whichever comes first
	queueSize     = 4096                   // answers that can wait on the channel before Submit blocks
	flushTimeout  = 10 * time.Second       // max time for one batch, retries included
)

// Answer is one scored answer, a row of the answers table (docs/schema.md).
//
// Hubs send it by value, so the writer gets its own copy and shares nothing with the hub.
type Answer struct {
	ParticipantID     string // the participant's public_id
	SessionQuestionID string
	SelectedIndex     int
	IsCorrect         bool
	Points            int
	AnsweredAt        time.Time // server time, taken by readPump on receipt
}

// insertFunc writes one batch. In production it is insertAnswers; tests pass a fake, so they
// don't need a database. It must not keep the slice after returning: the writer reuses it.
type insertFunc func(ctx context.Context, batch []Answer) error

// Writer is the handle hubs and main use. Its fields are set once in New and never changed,
// so sharing a *Writer between goroutines is safe.
type Writer struct {
	answers chan Answer   // hubs → writer
	done    chan struct{} // closed by Run when it returns

	insert        insertFunc
	batchSize     int
	flushInterval time.Duration
}

// New returns a writer that inserts into pool. Start it with go w.Run(ctx).
func New(pool *pgxpool.Pool) *Writer {
	insert := func(ctx context.Context, batch []Answer) error {
		return insertAnswers(ctx, pool, batch)
	}
	return newWriter(insert, batchSize, flushInterval)
}

// newWriter lets tests choose the insert function and the limits.
func newWriter(insert insertFunc, size int, interval time.Duration) *Writer {
	return &Writer{
		answers:       make(chan Answer, queueSize),
		done:          make(chan struct{}),
		insert:        insert,
		batchSize:     size,
		flushInterval: interval,
	}
}

// Submit queues an answer for writing. Hubs call it.
//
// The channel is buffered, so this normally returns at once. If the buffer is full (the database
// has been failing for a while) it waits for space rather than losing the answer. If the writer
// has already stopped, the answer is dropped and Submit returns at once instead of blocking
// forever: a send on a channel nobody reads never finishes, so the select also listens on done.
func (w *Writer) Submit(a Answer) {
	// Check done first. In the select below, if both cases are ready (writer stopped but the
	// buffer has room), Go picks one at random, and the answer could sit unread in the buffer.
	select {
	case <-w.done:
		log.Printf("dbwriter: stopped, dropping answer %s/%s", a.ParticipantID, a.SessionQuestionID)
		return
	default:
	}

	select {
	case w.answers <- a:
	case <-w.done:
		log.Printf("dbwriter: stopped, dropping answer %s/%s", a.ParticipantID, a.SessionQuestionID)
	}
}

// Done is closed once Run has returned and its final flush is finished. main waits on it during
// shutdown, before closing the database pool.
func (w *Writer) Done() <-chan struct{} {
	return w.done
}

// Run is the writer goroutine's loop. It returns when ctx is cancelled, after writing every
// answer already submitted.
func (w *Writer) Run(ctx context.Context) {
	defer close(w.done) // only Run closes done, exactly once

	// A Ticker's channel C receives a value every flushInterval. Stop releases it when Run returns.
	ticker := time.NewTicker(w.flushInterval)
	defer ticker.Stop()

	batch := make([]Answer, 0, w.batchSize)

	for {
		select {
		case a := <-w.answers:
			batch = append(batch, a)
			if len(batch) >= w.batchSize {
				batch = w.flush(batch)
			}

		case <-ticker.C:
			if len(batch) > 0 {
				batch = w.flush(batch)
			}

		case <-ctx.Done():
			w.drain(batch)
			return
		}
	}
}

// drain runs on shutdown: it takes whatever is still on the channel, without waiting for more,
// and writes it all.
func (w *Writer) drain(batch []Answer) {
	for {
		// A select with a default case never waits: if no answer is ready, default runs.
		select {
		case a := <-w.answers:
			batch = append(batch, a)
			if len(batch) >= w.batchSize {
				batch = w.flush(batch)
			}
		default:
			if len(batch) > 0 {
				w.flush(batch)
			}
			return
		}
	}
}

// flush writes one batch, retrying transient failures, and returns the emptied slice for reuse.
//
// It uses its own context rather than Run's: during shutdown Run's ctx is already cancelled, and
// the final flush must still be allowed to reach the database.
//
// If the batch still fails (retries used up, or a permanent error such as a foreign-key
// violation) it is logged and dropped. Scores stay correct because the hub writes
// participants.score separately (docs/architecture.md → Answer write path).
func (w *Writer) flush(batch []Answer) []Answer {
	ctx, cancel := context.WithTimeout(context.Background(), flushTimeout)
	defer cancel()

	err := db.WithRetry(ctx, func(ctx context.Context) error {
		return w.insert(ctx, batch)
	})
	if err != nil {
		log.Printf("dbwriter: dropping batch of %d answers: %v", len(batch), err)
	}

	// batch[:0] keeps the same underlying array (no new allocation) but with length 0.
	return batch[:0]
}

// insertAnswers writes a batch in one statement. Each column is sent as an array and unnest
// turns the arrays back into rows, so 100 answers are still one round trip.
//
// ON CONFLICT DO NOTHING: the primary key (participant_id, session_question_id) allows one answer
// per participant per question, so a retried batch can never create duplicates.
func insertAnswers(ctx context.Context, pool *pgxpool.Pool, batch []Answer) error {
	participantIDs := make([]string, len(batch))
	questionIDs := make([]string, len(batch))
	selected := make([]int, len(batch))
	correct := make([]bool, len(batch))
	points := make([]int, len(batch))
	answeredAt := make([]time.Time, len(batch))
	for i, a := range batch {
		participantIDs[i] = a.ParticipantID
		questionIDs[i] = a.SessionQuestionID
		selected[i] = a.SelectedIndex
		correct[i] = a.IsCorrect
		points[i] = a.Points
		answeredAt[i] = a.AnsweredAt
	}

	_, err := pool.Exec(ctx, `
		insert into answers
			(participant_id, session_question_id, selected_index, is_correct, points, answered_at)
		select * from unnest(
			$1::uuid[], $2::uuid[], $3::smallint[], $4::boolean[], $5::int[], $6::timestamptz[]
		)
		on conflict do nothing`,
		participantIDs, questionIDs, selected, correct, points, answeredAt)
	return err
}
