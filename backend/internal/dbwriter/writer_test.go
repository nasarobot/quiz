package dbwriter

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"
)

// fakeDB stands in for Postgres. Each insert copies its batch onto a channel that the test reads,
// so the test and the writer goroutine share nothing but that channel.
type fakeDB struct {
	batches chan []Answer
	fail    error // if set, every insert returns it (after recording the batch)
}

func newFakeDB() *fakeDB {
	return &fakeDB{batches: make(chan []Answer, 100)}
}

func (f *fakeDB) insert(ctx context.Context, batch []Answer) error {
	// Copy: the writer reuses its slice after insert returns.
	f.batches <- append([]Answer(nil), batch...)
	return f.fail
}

// next waits for the next insert, failing the test if none comes in time.
func (f *fakeDB) next(t *testing.T) []Answer {
	t.Helper()
	select {
	case b := <-f.batches:
		return b
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for an insert")
		return nil
	}
}

// expectNone checks that no insert happens within d.
func (f *fakeDB) expectNone(t *testing.T, d time.Duration) {
	t.Helper()
	select {
	case b := <-f.batches:
		t.Fatalf("unexpected insert of %d answers", len(b))
	case <-time.After(d):
	}
}

func answer(i int) Answer {
	return Answer{ParticipantID: fmt.Sprintf("p%d", i), SessionQuestionID: "q1", Points: i}
}

// start runs a writer and returns a function that stops it and waits for Run to return.
func start(t *testing.T, fake *fakeDB, size int, interval time.Duration) (*Writer, func()) {
	t.Helper()
	w := newWriter(fake.insert, size, interval)
	ctx, cancel := context.WithCancel(context.Background())
	go w.Run(ctx)

	stop := func() {
		cancel()
		select {
		case <-w.Done():
		case <-time.After(2 * time.Second):
			t.Fatal("writer did not stop")
		}
	}
	t.Cleanup(cancel) // in case a test fails before calling stop
	return w, stop
}

func TestFlushesWhenBatchIsFull(t *testing.T) {
	fake := newFakeDB()
	w, stop := start(t, fake, 3, time.Hour) // ticker never fires
	defer stop()

	for i := range 7 {
		w.Submit(answer(i))
	}

	for n := range 2 {
		if got := len(fake.next(t)); got != 3 {
			t.Errorf("batch %d: len = %d, want 3", n, got)
		}
	}
	fake.expectNone(t, 50*time.Millisecond) // the 7th waits for the ticker or shutdown
}

func TestFlushesOnTicker(t *testing.T) {
	fake := newFakeDB()
	w, stop := start(t, fake, 100, 20*time.Millisecond)
	defer stop()

	w.Submit(answer(1))
	w.Submit(answer(2))

	batch := fake.next(t)
	if len(batch) != 2 || batch[0].Points != 1 || batch[1].Points != 2 {
		t.Errorf("batch = %+v, want answers 1 and 2 in order", batch)
	}
}

func TestEmptyTicksDoNotInsert(t *testing.T) {
	fake := newFakeDB()
	_, stop := start(t, fake, 100, 5*time.Millisecond)
	defer stop()

	fake.expectNone(t, 50*time.Millisecond)
}

func TestFinalFlushOnShutdown(t *testing.T) {
	fake := newFakeDB()
	w, stop := start(t, fake, 3, time.Hour)

	for i := range 5 {
		w.Submit(answer(i))
	}
	fake.next(t) // the first 3, flushed because the batch filled
	stop()

	if got := len(fake.next(t)); got != 2 {
		t.Errorf("final batch len = %d, want 2", got)
	}
}

func TestFailedBatchIsDroppedAndWriterContinues(t *testing.T) {
	fake := newFakeDB()
	fake.fail = errors.New("permanent") // not transient, so WithRetry does not retry
	w, stop := start(t, fake, 2, time.Hour)
	defer stop()

	w.Submit(answer(1))
	w.Submit(answer(2))
	w.Submit(answer(3))
	w.Submit(answer(4))

	// Exactly one attempt per batch, and the second batch holds only new answers: the failed
	// batch was dropped, not carried over.
	first, second := fake.next(t), fake.next(t)
	if len(first) != 2 || len(second) != 2 || second[0].Points != 3 {
		t.Errorf("batches = %+v, %+v; want [1 2] then [3 4]", first, second)
	}
}

func TestSubmitAfterStopDoesNotBlock(t *testing.T) {
	fake := newFakeDB()
	w, stop := start(t, fake, 100, time.Hour)
	stop()

	returned := make(chan struct{})
	go func() {
		w.Submit(answer(1))
		close(returned)
	}()
	select {
	case <-returned:
	case <-time.After(time.Second):
		t.Fatal("Submit blocked after the writer stopped")
	}
}
