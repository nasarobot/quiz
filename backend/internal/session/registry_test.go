package session

import (
	"context"
	"sync"
	"testing"
	"time"
)

// fakeHubs replaces the real hub constructor: it records each session it was asked to start and
// returns an empty hub, without starting any goroutine.
//
// startHub only ever runs on the registry goroutine, but the test goroutine reads started too,
// so this fake guards it with a mutex. (Test helpers are not bound by the app's no-locking rule.)
type fakeHubs struct {
	mu      sync.Mutex
	started []liveSession
}

func (f *fakeHubs) start(ctx context.Context, s liveSession) *Hub {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.started = append(f.started, s)
	return exitedHub(s)
}

// exitedHub is a hub whose goroutine has already finished: its done channel is closed, so the
// registry's shutdown wait for it returns at once.
func exitedHub(s liveSession) *Hub {
	h := &Hub{session: s, done: make(chan struct{})}
	close(h.done)
	return h
}

func (f *fakeHubs) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.started)
}

// runRegistry starts a registry and returns it with a function that stops it and waits.
func runRegistry(t *testing.T) (*Registry, *fakeHubs, func()) {
	t.Helper()
	fake := &fakeHubs{}
	r := newRegistry(fake.start)
	ctx, cancel := context.WithCancel(context.Background())
	go r.Run(ctx)

	stop := func() {
		cancel()
		select {
		case <-r.done:
		case <-time.After(time.Second):
			t.Fatal("registry did not stop")
		}
	}
	t.Cleanup(cancel)
	return r, fake, stop
}

func TestRegistryCreateThenGet(t *testing.T) {
	r, fake, stop := runRegistry(t)
	defer stop()

	if h := r.Get("s1"); h != nil {
		t.Fatal("Get before Create should return nil")
	}

	h := r.Create(liveSession{ID: "s1", RoomCode: "ABC234"})
	if h == nil || h.session.RoomCode != "ABC234" {
		t.Fatalf("Create returned %+v", h)
	}
	if got := r.Get("s1"); got != h {
		t.Error("Get returned a different hub from the one Create made")
	}
	if r.Get("s2") != nil {
		t.Error("Get for another session should return nil")
	}
	if fake.count() != 1 {
		t.Errorf("hubs started = %d, want 1", fake.count())
	}
}

func TestRegistryConcurrentCreatesShareOneHub(t *testing.T) {
	r, fake, stop := runRegistry(t)
	defer stop()

	// Ten connections race to create the same session's hub. A WaitGroup waits for all the
	// goroutines to finish; each writes only its own slot of hubs, so they share nothing.
	const n = 10
	hubs := make([]*Hub, n)
	var wg sync.WaitGroup
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			hubs[i] = r.Create(liveSession{ID: "s1"})
		}()
	}
	wg.Wait()

	for i, h := range hubs {
		if h == nil || h != hubs[0] {
			t.Fatalf("hub %d = %p, want all equal to %p", i, h, hubs[0])
		}
	}
	if fake.count() != 1 {
		t.Errorf("hubs started = %d, want 1", fake.count())
	}
}

func TestRegistryRemove(t *testing.T) {
	r, _, stop := runRegistry(t)
	defer stop()

	h := r.Create(liveSession{ID: "s1"})

	r.Remove("s1", &Hub{}) // a different hub: ignored
	if r.Get("s1") != h {
		t.Fatal("Remove with a different hub should leave the entry alone")
	}

	r.Remove("s1", h)
	if r.Get("s1") != nil {
		t.Error("Get after Remove should return nil")
	}
}

func TestRegistryCallsAfterStopDoNotBlock(t *testing.T) {
	r, _, stop := runRegistry(t)
	stop()

	finished := make(chan struct{})
	go func() {
		if r.Get("s1") != nil || r.Create(liveSession{ID: "s1"}) != nil {
			t.Error("calls after stop should return nil")
		}
		r.Remove("s1", nil)
		close(finished)
	}()
	select {
	case <-finished:
	case <-time.After(time.Second):
		t.Fatal("a registry call blocked after the registry stopped")
	}
}

func TestRegistryShutdownWaitsForHubs(t *testing.T) {
	running := &Hub{done: make(chan struct{})} // a hub that has not exited yet
	r := newRegistry(func(ctx context.Context, s liveSession) *Hub { return running })
	ctx, cancel := context.WithCancel(context.Background())
	go r.Run(ctx)
	r.Create(liveSession{ID: "s1"})

	cancel()
	select {
	case <-r.Done():
		t.Fatal("Done closed while a hub was still running")
	case <-time.After(50 * time.Millisecond):
	}

	r.Remove("s1", running) // a hub ending during shutdown must not block on the registry
	close(running.done)
	select {
	case <-r.Done():
	case <-time.After(time.Second):
		t.Fatal("Done not closed after the last hub exited")
	}
}

func TestRegistryPassesItsContextToHubs(t *testing.T) {
	var got context.Context
	r := newRegistry(func(ctx context.Context, s liveSession) *Hub {
		got = ctx // written on the registry goroutine, read below only after Run has returned
		return exitedHub(s)
	})
	ctx, cancel := context.WithCancel(context.Background())
	go r.Run(ctx)

	r.Create(liveSession{ID: "s1"})
	cancel()
	<-r.Done()

	if got != ctx {
		t.Error("startHub should receive the registry's context, so hubs stop on shutdown")
	}
}
