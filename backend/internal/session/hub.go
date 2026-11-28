package session

import (
	"context"

	"quiz/internal/question"
)

// liveSession is everything a hub needs to run a session, loaded from Postgres by the connection
// goroutine before the hub is created, so neither the registry nor the hub reads the database
// to get started (docs/concurrency.md → Goroutines).
type liveSession struct {
	ID         string
	RoomCode   string
	QuizTitle  string
	HostUserID string              // the session's owner; only this user may connect as host
	Questions  []question.Question // the session_questions snapshot, ordered by position; ID is session_questions.id
}

const inboundBufferSize = 256 // messages from all of a session's connections waiting for the hub

// Hub runs one live session. Everything below the channels is owned by the hub goroutine (run):
// no other goroutine reads or writes it, so none of it needs a lock (docs/concurrency.md).
type Hub struct {
	session liveSession

	// Other goroutines talk to the hub only through these channels.
	register   chan registration
	unregister chan *client
	inbound    chan inboundMessage
	done       chan struct{} // closed when run returns; every send to the hub also selects on it

	// ---- hub goroutine only ----
	phase string
	host  *client // the attached host connection, nil while the host is away

	participants []*participant           // in join order, for the host's player list
	byPrivateID  map[string]*participant  // rejoin lookup
	clients      map[*client]*participant // attached player connections → who they speak for
}

// participant is one player in the session. conn is nil while they are disconnected; their name
// and score are kept either way.
type participant struct {
	publicID    string
	privateID   string
	displayName string
	score       int
	conn        *client
}

// Kinds of registration.
const (
	regHost   = "host"
	regJoin   = "join"
	regRejoin = "rejoin"
)

// registration is what the connection goroutine sends once it has checked a connection's
// identity message. The hub replies only through client.send (docs/concurrency.md → Channels).
//
// Once a registration has been delivered, the hub owns the client and is responsible for closing
// client.send exactly once, whether it accepts the connection or rejects it.
type registration struct {
	kind   string
	client *client

	// regJoin: all three, from the participant row the connection goroutine has just inserted.
	// regRejoin: privateID only, the player's claim, which the hub checks against its memory.
	publicID    string
	privateID   string
	displayName string
}

func newHub(s liveSession) *Hub {
	return &Hub{
		session:     s,
		register:    make(chan registration),
		unregister:  make(chan *client),
		inbound:     make(chan inboundMessage, inboundBufferSize),
		done:        make(chan struct{}),
		phase:       phaseLobby,
		byPrivateID: make(map[string]*participant),
		clients:     make(map[*client]*participant),
	}
}

// startHub creates a hub and starts its goroutine. The registry calls it (see NewRegistry).
func startHub(ctx context.Context, s liveSession) *Hub {
	h := newHub(s)
	go h.run(ctx)
	return h
}

// Register hands a checked connection to the hub. It returns false if the hub has already
// exited; the caller then still owns the client, and should tell it the session has ended.
func (h *Hub) Register(reg registration) bool {
	select {
	case h.register <- reg:
		return true
	case <-h.done:
		return false
	}
}

// link is what readPump needs to talk to this hub.
func (h *Hub) link() hubLink {
	return hubLink{inbound: h.inbound, unregister: h.unregister, done: h.done}
}

// run is the hub goroutine: one event at a time, so each case may change the hub's state freely.
func (h *Hub) run(ctx context.Context) {
	defer close(h.done)

	for {
		select {
		case reg := <-h.register:
			h.handleRegister(reg)

		case c := <-h.unregister:
			h.disconnect(c)

		case msg := <-h.inbound:
			h.handleInbound(msg)

		case <-ctx.Done():
			h.closeAll()
			return
		}
	}
}

// ---- registration -------------------------------------------------------------------------

func (h *Hub) handleRegister(reg registration) {
	switch reg.kind {
	case regHost:
		h.attachHost(reg.client)
	case regJoin:
		h.join(reg)
	case regRejoin:
		h.rejoin(reg)
	}
}

func (h *Hub) attachHost(c *client) {
	wasAway := h.host == nil
	if !wasAway {
		// The host opened a second tab (or reloaded before the old socket closed): the new
		// connection wins, so two tabs can never both press Next.
		h.replace(h.host)
	}

	h.host = c
	// Others are told first, then the new connection gets its messages. If sending to the new
	// connection fails, it is dropped, and the "left" news then arrives after the "arrived"
	// news, in the right order. The same ordering is used for join and rejoin.
	if wasAway {
		h.broadcastPlayers(encode(typeHostStatus, hostStatusData{Connected: true}))
	}
	h.sendTo(c, h.hostSnapshot())
}

func (h *Hub) join(reg registration) {
	if h.phase == phaseEnded {
		h.reject(reg.client, codeSessionEnded, "Session has ended")
		return
	}

	p := &participant{
		publicID:    reg.publicID,
		privateID:   reg.privateID,
		displayName: reg.displayName,
		conn:        reg.client,
	}
	h.participants = append(h.participants, p)
	h.byPrivateID[p.privateID] = p
	h.clients[reg.client] = p

	h.sendToHost(encode(typePlayerJoined, playerJoinedData{
		PublicID: p.publicID, DisplayName: p.displayName,
	}))
	// The only message that ever carries private_id, and only to this player.
	h.sendTo(reg.client, encode(typeSessionJoined, joinedData{
		PrivateID: p.privateID, PublicID: p.publicID, DisplayName: p.displayName,
	}))
	h.sendTo(reg.client, h.playerSnapshot(p))
}

func (h *Hub) rejoin(reg registration) {
	p := h.byPrivateID[reg.privateID]
	if p == nil {
		h.reject(reg.client, codeSessionNotFound, "Not a participant in this session")
		return
	}

	wasAway := p.conn == nil
	if !wasAway {
		h.replace(p.conn) // second tab or fast reload: the new connection wins
	}

	p.conn = reg.client
	h.clients[reg.client] = p
	if wasAway {
		// If an old connection was replaced instead, the host saw no change, so is told nothing.
		h.sendToHost(encode(typePlayerReturned, playerRefData{PublicID: p.publicID}))
	}
	h.sendTo(reg.client, h.playerSnapshot(p))
}

// reject refuses a registration: an error, then the connection is closed.
func (h *Hub) reject(c *client, code, message string) {
	trySend(c, encodeError(code, message))
	close(c.send)
}

// replace closes a connection that a newer one for the same host or player is taking over. No
// one else is told: the person is still connected, just through the new socket.
func (h *Hub) replace(old *client) {
	trySend(old, encode(typeSessionReplaced, nil))
	h.release(old)
}

// release forgets a connection and closes its send channel, which makes its writePump send a
// close frame and exit. Called exactly once per accepted connection, so send is never closed
// twice: afterwards the client is in neither h.host nor h.clients, so every later path ignores it.
func (h *Hub) release(c *client) {
	delete(h.clients, c)
	close(c.send)
}

// ---- disconnects --------------------------------------------------------------------------

// disconnect handles a connection that has gone away: its readPump unregistered it, or the hub
// found its send buffer full.
//
// Reconnect race (docs/concurrency.md): a fast reload can register the new connection before the
// old one's unregister arrives. By then the old connection was already replaced and released, so
// it matches neither the host nor any attached player, and nothing happens.
func (h *Hub) disconnect(c *client) {
	if c == h.host {
		h.host = nil
		h.release(c)
		h.broadcastPlayers(encode(typeHostStatus, hostStatusData{Connected: false}))
		return
	}

	p := h.clients[c]
	if p == nil || p.conn != c {
		return // already released: replaced, rejected, or dropped earlier
	}
	p.conn = nil
	h.release(c)
	h.sendToHost(encode(typePlayerLeft, playerRefData{PublicID: p.publicID}))
}

// closeAll closes every attached connection. Used when the server shuts down.
func (h *Hub) closeAll() {
	if h.host != nil {
		h.release(h.host)
		h.host = nil
	}
	for c, p := range h.clients { // deleting the current key while ranging over a map is allowed
		p.conn = nil
		h.release(c)
	}
}

// ---- inbound messages ---------------------------------------------------------------------

func (h *Hub) handleInbound(msg inboundMessage) {
	c := msg.client
	// A replaced or dropped connection's readPump may still deliver a message or two before it
	// notices the socket is closed. They come from a connection that no longer speaks for anyone.
	if c != h.host && h.clients[c] == nil {
		return
	}

	if msg.bad {
		h.sendTo(c, encodeError(codeBadMessage, "Message must be a JSON object with a type"))
		return
	}

	// Host commands and answers are handled in the next step. Until then, and for any type that
	// is not valid for this sender, the reply is bad_message.
	h.sendTo(c, encodeError(codeBadMessage, "Unknown message type: "+msg.msgType))
}

// ---- sending ------------------------------------------------------------------------------

// sendTo queues msg for c without waiting. If c's buffer is full the client is too slow to keep
// up, so it is disconnected rather than allowed to stall the session.
//
// The attached check matters: an earlier send in the same event may already have dropped c and
// closed its send channel, and sending on a closed channel panics.
func (h *Hub) sendTo(c *client, msg []byte) {
	if c != h.host && h.clients[c] == nil {
		return // no longer attached
	}
	if !trySend(c, msg) {
		h.disconnect(c)
	}
}

func (h *Hub) sendToHost(msg []byte) {
	if h.host != nil {
		h.sendTo(h.host, msg)
	}
}

// broadcastPlayers sends the same bytes to every connected player. The bytes are never modified
// afterwards, so sharing one []byte between all the send channels is safe.
func (h *Hub) broadcastPlayers(msg []byte) {
	for _, p := range h.participants {
		if p.conn != nil {
			h.sendTo(p.conn, msg)
		}
	}
}

// ---- snapshots ----------------------------------------------------------------------------
// Built entirely from the hub's memory (docs/flows/disconnect-reconnect.md → State snapshot).
// Question, counts, result and leaderboard fields are filled in once the question flow exists.

func (h *Hub) hostSnapshot() []byte {
	players := make([]snapshotPlayer, 0, len(h.participants)) // non-nil, so it encodes as []
	for _, p := range h.participants {
		players = append(players, snapshotPlayer{
			PublicID: p.publicID, DisplayName: p.displayName, Connected: p.conn != nil,
		})
	}
	return encode(typeSessionSnapshot, hostSnapshot{
		Role:    "host",
		Session: snapshotSession{ID: h.session.ID, RoomCode: h.session.RoomCode, QuizTitle: h.session.QuizTitle},
		Phase:   h.phase,
		Total:   len(h.session.Questions),
		Players: players,
	})
}

func (h *Hub) playerSnapshot(p *participant) []byte {
	return encode(typeSessionSnapshot, playerSnapshot{
		Role:          "player",
		You:           snapshotYou{PublicID: p.publicID, DisplayName: p.displayName, Score: p.score},
		Session:       snapshotSession{RoomCode: h.session.RoomCode, QuizTitle: h.session.QuizTitle},
		Phase:         h.phase,
		Total:         len(h.session.Questions),
		HostConnected: h.host != nil,
	})
}
