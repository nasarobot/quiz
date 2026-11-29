package session

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"

	"quiz/internal/dbwriter"
)

// Registry keeps track of which live session has which hub. Its map is owned by the registry
// goroutine (Run) alone: other goroutines never touch it, they send a request on a channel and
// wait for the reply. That is the "request/response over channels" pattern, and it is why the map
// needs no mutex (docs/concurrency.md → Who owns what).
//
// The registry never touches the database: the connection goroutine loads the session before
// asking for a hub to be created, so a slow query never holds up other sessions' lookups.
type Registry struct {
	requests chan registryRequest
	done     chan struct{} // closed when Run stops taking requests (shutdown has begun)
	stopped  chan struct{} // closed after that, once every hub has exited

	// startHub creates a hub for a session and starts its goroutine. In production it is the
	// real hub constructor; tests pass a fake.
	startHub func(ctx context.Context, s liveSession) *Hub
}

// The kinds of request the registry handles.
const (
	opGet    = "get"
	opCreate = "create"
	opRemove = "remove"
)

// registryRequest is one message to the registry goroutine.
type registryRequest struct {
	op        string
	sessionID string
	session   liveSession // opCreate: the data to start the hub with
	hub       *Hub        // opRemove: the hub that is leaving
	reply     chan *Hub   // opGet, opCreate: where the answer goes; nil for opRemove
}

// NewRegistry returns the server's registry. Its hubs write statuses and scores through pool
// and send answers to submitAnswer (the DB writer). Start it with go r.Run(ctx).
func NewRegistry(pool *pgxpool.Pool, submitAnswer func(dbwriter.Answer)) *Registry {
	st := &pgStore{pool: pool}

	// The hubs need the registry's Remove, and the registry needs a way to start hubs, so the
	// closure refers to r, which is assigned on the next line. It only runs later, from Run,
	// by which time r is set.
	var r *Registry
	r = newRegistry(func(ctx context.Context, s liveSession) *Hub {
		return startHub(ctx, s, hubDeps{store: st, submitAnswer: submitAnswer, remove: r.Remove})
	})
	return r
}

// newRegistry returns a registry that starts hubs with startHub. Tests pass a fake.
func newRegistry(startHub func(ctx context.Context, s liveSession) *Hub) *Registry {
	return &Registry{
		requests: make(chan registryRequest), // unbuffered: each request is handed over directly
		done:     make(chan struct{}),
		stopped:  make(chan struct{}),
		startHub: startHub,
	}
}

// Run is the registry goroutine's loop. Hubs it starts are given ctx, so cancelling ctx stops
// the registry and tells every hub to stop too.
//
// On shutdown Run waits for every hub to exit before closing stopped. main waits on Done for
// that, and only then stops the DB writer, so no hub can submit an answer after the writer is
// gone.
func (r *Registry) Run(ctx context.Context) {
	hubs := make(map[string]*Hub) // session ID → hub; only this goroutine ever reads or writes it

	for {
		select {
		case req := <-r.requests:
			switch req.op {
			case opGet:
				req.reply <- hubs[req.sessionID] // a missing key gives the zero value, nil

			case opCreate:
				// If two connections race to create the same hub, the second finds the first's
				// hub here and gets that one; its own loaded data is simply discarded.
				h, ok := hubs[req.sessionID]
				if !ok {
					h = r.startHub(ctx, req.session)
					hubs[req.sessionID] = h
				}
				req.reply <- h

			case opRemove:
				// Only remove the entry if it is still this hub. A hub is removed when its
				// session ends, and an ended session never gets a new hub, so a mismatch should
				// not happen; the check just makes a stray remove harmless.
				if hubs[req.sessionID] == req.hub {
					delete(hubs, req.sessionID)
				}
			}

		case <-ctx.Done():
			// Stop taking requests first. A hub that ends right now calls Remove, which then
			// returns at once (it selects on done) instead of waiting for a reply that would
			// never come while this goroutine waits for that same hub below.
			close(r.done)
			for _, h := range hubs {
				<-h.done // closed when that hub's run returns
			}
			close(r.stopped)
			return
		}
	}
}

// Done is closed once the registry and every hub it started have stopped.
func (r *Registry) Done() <-chan struct{} {
	return r.stopped
}

// Get returns the hub for a session, or nil if it has none (or the registry has stopped).
func (r *Registry) Get(sessionID string) *Hub {
	return r.ask(registryRequest{op: opGet, sessionID: sessionID})
}

// Create returns the session's hub, starting one from s if there is none yet. It returns nil
// only if the registry has stopped (server shutting down).
func (r *Registry) Create(s liveSession) *Hub {
	return r.ask(registryRequest{op: opCreate, sessionID: s.ID, session: s})
}

// Remove forgets a session's hub. The hub calls it as it exits.
func (r *Registry) Remove(sessionID string, h *Hub) {
	select {
	case r.requests <- registryRequest{op: opRemove, sessionID: sessionID, hub: h}:
	case <-r.done: // registry already stopped: nothing left to remove from
	}
}

// ask sends a request and waits for the reply.
//
// The send also listens on done: once Run has returned nobody would receive the request, and
// without done the caller would wait forever.
//
// Waiting for the reply needs no such guard. Once Run has taken a get or create request it always
// replies, in the same loop iteration, and the reply channel has room for one value, so that send
// never waits either.
func (r *Registry) ask(req registryRequest) *Hub {
	req.reply = make(chan *Hub, 1)

	select {
	case r.requests <- req:
	case <-r.done:
		return nil
	}
	return <-req.reply
}
