package session

import (
	"context"
	"encoding/json"
	"log"
	"time"

	"quiz/internal/dbwriter"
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

const (
	inboundBufferSize = 256              // messages from all of a session's connections waiting for the hub
	leaderboardSize   = 10               // entries shown at each reveal
	dbTimeout         = 10 * time.Second // max time for one hub database write, retries included
)

// hubTiming holds the hub's durations. Production uses defaultTiming; tests shrink them so a
// 20-second question takes milliseconds.
type hubTiming struct {
	second         time.Duration // length of one "second" of a question's time limit
	hostTimeout    time.Duration // host away this long → session ends
	countsInterval time.Duration // answer:counts to the host at most this often
}

var defaultTiming = hubTiming{
	second:         time.Second,
	hostTimeout:    10 * time.Minute,
	countsInterval: 250 * time.Millisecond,
}

// hubDeps are the hub's links to the rest of the server.
type hubDeps struct {
	store        store                          // status and score writes
	submitAnswer func(dbwriter.Answer)          // the shared DB writer (dbwriter.Writer.Submit)
	remove       func(sessionID string, h *Hub) // the registry's Remove, called as the hub exits
}

// Hub runs one live session. Everything below the channels is owned by the hub goroutine (run):
// no other goroutine reads or writes it, so none of it needs a lock (docs/concurrency.md).
type Hub struct {
	session liveSession
	deps    hubDeps
	timing  hubTiming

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

	// The current question. current is an index into session.Questions, -1 before the start.
	// answers and counts belong to it and are cleared when the next question's preview starts.
	current       int
	openedAt      time.Time                 // server time of publish; the start point for scoring
	answers       map[string]acceptedAnswer // public_id → that participant's answer
	counts        []int                     // one per option
	countsChanged bool                      // since the last answer:counts

	// Ranked once per reveal (and at the end), then reused until the next one.
	leaderboard []LeaderboardEntry
	rankByID    map[string]int // public_id → rank, from the same ranking

	// Timers. A nil timer means "not running"; see timerC.
	questionTimer *time.Timer
	hostTimer     *time.Timer
	countsTicker  *time.Ticker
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

// acceptedAnswer is one participant's answer to the current question.
type acceptedAnswer struct {
	selectedIndex int
	correct       bool
	points        int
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

func newHub(s liveSession, deps hubDeps, timing hubTiming) *Hub {
	return &Hub{
		session:     s,
		deps:        deps,
		timing:      timing,
		register:    make(chan registration),
		unregister:  make(chan *client),
		inbound:     make(chan inboundMessage, inboundBufferSize),
		done:        make(chan struct{}),
		phase:       phaseLobby,
		byPrivateID: make(map[string]*participant),
		clients:     make(map[*client]*participant),
		current:     -1,
	}
}

// startHub creates a hub and starts its goroutine. Only the registry calls it (see NewRegistry).
func startHub(ctx context.Context, s liveSession, deps hubDeps) *Hub {
	h := newHub(s, deps, defaultTiming)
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

// timerC returns a timer's channel, or nil if the timer is not running.
//
// Receiving from a nil channel blocks forever, so in a select a nil channel's case can never be
// chosen. That is the standard Go way to switch a select case off.
func timerC(t *time.Timer) <-chan time.Time {
	if t == nil {
		return nil
	}
	return t.C
}

func tickerC(t *time.Ticker) <-chan time.Time {
	if t == nil {
		return nil
	}
	return t.C
}

// run is the hub goroutine: one event at a time, so each case may change the hub's state freely.
func (h *Hub) run(ctx context.Context) {
	defer close(h.done)

	// A hub can be created by a player arriving before the host. Start the host timeout right
	// away, so a session whose host never connects still ends.
	h.startHostTimer()

	for {
		select {
		case reg := <-h.register:
			h.handleRegister(reg)

		case c := <-h.unregister:
			h.disconnect(c)

		case msg := <-h.inbound:
			h.handleInbound(msg)

		case <-tickerC(h.countsTicker):
			h.sendCounts()

		case <-timerC(h.questionTimer):
			h.questionTimer = nil     // a timer fires once; it is finished now
			h.drainInbound()          // answers that arrived in time but are still queued
			if h.phase == phaseOpen { // a drained host:end may have ended the session already
				h.reveal()
			}

		case <-timerC(h.hostTimer):
			h.hostTimer = nil
			h.end()

		case <-ctx.Done():
			// Server shutdown. The session is not ended in the database: on the next start, a
			// connection to it finds an active session with no hub and ends it then
			// (docs/architecture.md → Lifecycle).
			h.stopTimers()
			h.closeAll()
			return
		}

		if h.phase == phaseEnded {
			h.deps.remove(h.session.ID, h)
			return
		}
	}
}

// drainInbound handles the messages already waiting on inbound, without waiting for more.
//
// When the question timer and queued answers are both ready, select picks one at random, so the
// timer may win over an answer that readPump received in time. Handling what is queued first lets
// those answers count; each is still checked against its own receivedAt, so late ones are
// rejected. len(ch) is the number of buffered values right now; taking exactly that many cannot
// block.
func (h *Hub) drainInbound() {
	for n := len(h.inbound); n > 0; n-- {
		h.handleInbound(<-h.inbound)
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
	h.stopHostTimer()
	// Others are told first, then the new connection gets its messages. If sending to the new
	// connection fails, it is dropped, and the "left" news then arrives after the "arrived"
	// news, in the right order. The same ordering is used for join and rejoin.
	if wasAway {
		h.broadcastPlayers(encode(typeHostStatus, hostStatusData{Connected: true}))
	}
	h.sendTo(c, h.hostSnapshot())
}

func (h *Hub) join(reg registration) {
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
		if h.phase != phaseEnded {
			h.startHostTimer()
			h.broadcastPlayers(encode(typeHostStatus, hostStatusData{Connected: false}))
		}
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

// closeAll closes every attached connection: at the end of the session, or on server shutdown.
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

	if c == h.host {
		h.handleHostCommand(msg.msgType)
	} else {
		h.handlePlayerMessage(h.clients[c], msg)
	}
}

// handleHostCommand applies one host command, if the current phase allows it
// (docs/ws-protocol.md → Client → server).
// The phase each host command needs. host:end is allowed in every phase (the hub exits once
// ended, so it never sees a command in phaseEnded). Read-only after startup, so safe to share.
var commandPhase = map[string]string{
	typeHostStart:      phaseLobby,
	typeHostPublish:    phasePreview,
	typeHostInvalidate: phasePreview,
	typeHostNext:       phaseReveal,
}

func (h *Hub) handleHostCommand(msgType string) {
	if msgType == typeHostEnd {
		h.end()
		return
	}
	need, known := commandPhase[msgType]
	if !known {
		h.sendToHost(encodeError(codeBadMessage, "Unknown message type: "+msgType))
		return
	}
	if h.phase != need {
		h.sendToHost(encodeError(codeInvalidState, msgType+" is only allowed in "+need))
		return
	}

	switch msgType {
	case typeHostStart:
		h.start()
	case typeHostPublish:
		h.publish()
	case typeHostInvalidate:
		h.invalidate()
	case typeHostNext:
		h.next()
	}
}

func (h *Hub) handlePlayerMessage(p *participant, msg inboundMessage) {
	if msg.msgType != typePlayerAnswer {
		h.sendTo(p.conn, encodeError(codeBadMessage, "Unknown message type: "+msg.msgType))
		return
	}
	if h.phase != phaseOpen {
		h.sendTo(p.conn, encodeError(codeInvalidState, "No question is open"))
		return
	}

	var data playerAnswerData
	if json.Unmarshal(msg.data, &data) != nil || data.Position == nil || data.SelectedIndex == nil {
		h.sendTo(p.conn, encodeError(codeBadMessage, "player:answer needs position and selected_index"))
		return
	}
	h.answer(p, *data.Position, *data.SelectedIndex, msg.receivedAt)
}

// ---- question flow ------------------------------------------------------------------------
// Each step tells the clients first and writes to the database after, so a slow write never
// delays what people see. Answers are stamped by readPump on receipt, so the hub being busy with
// a write does not change anyone's timing.

func (h *Hub) currentQuestion() question.Question {
	return h.session.Questions[h.current]
}

func (h *Hub) isLastQuestion() bool {
	return h.current == len(h.session.Questions)-1
}

// start: lobby → preview of the first question.
func (h *Hub) start() {
	if len(h.session.Questions) == 0 {
		h.end() // cannot happen (sessions need questions), but never index an empty slice
		return
	}
	h.current = 0
	h.preview()
	h.write("start session", func(ctx context.Context) error {
		return h.deps.store.startSession(ctx, h.session.ID, time.Now())
	})
}

// preview shows the current question to the host only; players just learn one is coming.
func (h *Hub) preview() {
	h.phase = phasePreview
	h.answers = nil // the previous question's answers and counts are no longer needed
	h.counts = nil

	q := h.currentQuestion()
	total := len(h.session.Questions)
	h.sendToHost(encode(typeQuestionPreview, previewData{
		Position: q.Position, Total: total, Text: q.Text, Options: q.Options,
		CorrectIndex: q.CorrectIndex, TimeLimitSeconds: q.TimeLimitSeconds,
	}))
	h.broadcastPlayers(encode(typeQuestionReady, getReadyData{Position: q.Position, Total: total}))
}

// publish: preview → open. The question timer starts now.
func (h *Hub) publish() {
	q := h.currentQuestion()
	limit := h.timeLimit(q)

	h.phase = phaseOpen
	h.openedAt = time.Now()
	h.answers = make(map[string]acceptedAnswer)
	h.counts = make([]int, len(q.Options))
	h.countsChanged = false
	h.questionTimer = time.NewTimer(limit)
	h.countsTicker = time.NewTicker(h.timing.countsInterval)

	open := openData{
		Position: q.Position, Total: len(h.session.Questions), Text: q.Text, Options: q.Options,
		RemainingMs: limit.Milliseconds(),
	}
	h.broadcastPlayers(encode(typeQuestionOpen, open)) // players' copy: no correct_index

	correct := q.CorrectIndex
	open.CorrectIndex = &correct
	h.sendToHost(encode(typeQuestionOpen, open))

	openedAt := h.openedAt
	h.write("publish question", func(ctx context.Context) error {
		return h.deps.store.publishQuestion(ctx, q.ID, openedAt)
	})
}

// answer records one player's answer to the open question, if it is acceptable
// (docs/states.md → Answer rules).
func (h *Hub) answer(p *participant, position, selected int, receivedAt time.Time) {
	q := h.currentQuestion()
	limit := h.timeLimit(q)
	elapsed := receivedAt.Sub(h.openedAt)

	reject := func(message string) {
		h.sendTo(p.conn, encodeError(codeAnswerRejected, message))
	}
	switch {
	case position != q.Position:
		reject("That question is not open")
		return
	case selected < 0 || selected >= len(q.Options):
		reject("No such option")
		return
	case elapsed > limit:
		reject("Time is up")
		return
	}
	if _, already := h.answers[p.publicID]; already {
		reject("Already answered")
		return
	}

	correct := selected == q.CorrectIndex
	pts := points(correct, elapsed.Milliseconds(), limit.Milliseconds())
	h.answers[p.publicID] = acceptedAnswer{selectedIndex: selected, correct: correct, points: pts}
	h.counts[selected]++
	h.countsChanged = true

	// A copy of the answer goes to the DB writer. Answer is a struct value, so the writer gets
	// its own copy and shares nothing with the hub.
	h.deps.submitAnswer(dbwriter.Answer{
		ParticipantID:     p.publicID,
		SessionQuestionID: q.ID,
		SelectedIndex:     selected,
		IsCorrect:         correct,
		Points:            pts,
		AnsweredAt:        receivedAt,
	})
	h.sendTo(p.conn, encode(typeAnswerAccepted, answerAcceptedData{Position: q.Position}))
}

// sendCounts runs on the counts ticker: answer:counts to the host, only if something changed.
func (h *Hub) sendCounts() {
	if !h.countsChanged {
		return
	}
	h.countsChanged = false
	// encode copies counts into the JSON bytes, so later answers cannot change what was sent.
	h.sendToHost(encode(typeAnswerCounts, answerCountsData{
		Position: h.currentQuestion().Position, Counts: h.counts,
	}))
}

// reveal: open → reveal, when the question timer fires.
func (h *Hub) reveal() {
	h.closeQuestion()
	h.phase = phaseReveal

	q := h.currentQuestion()
	// The same bytes for everyone (docs/concurrency.md → Serialize once).
	msg := encode(typeQuestionReveal, revealData{
		Position: q.Position, CorrectIndex: q.CorrectIndex, Counts: h.counts,
		Leaderboard: topN(h.leaderboard, leaderboardSize),
	})
	h.sendToHost(msg)
	for _, p := range h.participants {
		if p.conn != nil {
			h.sendTo(p.conn, msg)
			h.sendTo(p.conn, encode(typeQuestionResult, h.result(p)))
		}
	}
}

// closeQuestion ends the open question: timers off, points added to totals, leaderboard
// re-ranked, and the question and scores saved. Used by reveal, and by end when the host ends the
// session while a question is open (its answers still count).
func (h *Hub) closeQuestion() {
	h.stopQuestionTimers()

	for _, p := range h.participants {
		h.addPoints(p)
	}
	h.rerank()

	q := h.currentQuestion()
	scores := h.scoreEntries()
	h.write("complete question", func(ctx context.Context) error {
		return h.deps.store.completeQuestion(ctx, q.ID, time.Now(), scores)
	})
}

func (h *Hub) addPoints(p *participant) {
	if a, ok := h.answers[p.publicID]; ok {
		p.score += a.points
	}
}

// result is one player's outcome for the current question (question:result, and the snapshot in
// reveal). A player who did not answer gets selected_index null and 0 points.
func (h *Hub) result(p *participant) resultData {
	r := resultData{Position: h.currentQuestion().Position, Score: p.score, Rank: h.rankByID[p.publicID]}
	if a, ok := h.answers[p.publicID]; ok {
		selected := a.selectedIndex
		r.SelectedIndex = &selected
		r.IsCorrect = a.correct
		r.PointsGained = a.points
	}
	return r
}

// next: reveal → preview of the following question, or the end after the last one.
func (h *Hub) next() {
	if h.isLastQuestion() {
		h.end()
		return
	}
	h.current++
	h.preview()
}

// invalidate skips the question being previewed: it was never shown to players, so it has no
// answers. Then on to the next question, or the end if it was the last.
func (h *Hub) invalidate() {
	q := h.currentQuestion()
	h.write("invalidate question", func(ctx context.Context) error {
		return h.deps.store.invalidateQuestion(ctx, q.ID)
	})
	h.next()
}

// end finishes the session: everyone gets the full leaderboard, connections are closed, and
// run then removes the hub from the registry and exits.
func (h *Hub) end() {
	if h.phase == phaseOpen {
		h.closeQuestion() // answers so far still count
	} else {
		h.rerank() // late joiners since the last reveal must appear too
	}
	h.stopTimers()
	h.phase = phaseEnded

	msg := encode(typeSessionEnded, endedData{Leaderboard: h.leaderboard})
	h.sendToHost(msg)
	h.broadcastPlayers(msg)
	h.closeAll() // queued messages are still delivered: writePump sends them before the close frame

	h.write("end session", func(ctx context.Context) error {
		return h.deps.store.endSession(ctx, h.session.ID, time.Now())
	})
}

// ---- helpers ------------------------------------------------------------------------------

func (h *Hub) timeLimit(q question.Question) time.Duration {
	return time.Duration(q.TimeLimitSeconds) * h.timing.second
}

func (h *Hub) scoreEntries() []scoreEntry {
	entries := make([]scoreEntry, len(h.participants))
	for i, p := range h.participants {
		entries[i] = scoreEntry{PublicID: p.publicID, DisplayName: p.displayName, Score: p.score}
	}
	return entries
}

// rerank recomputes the leaderboard from the current totals.
func (h *Hub) rerank() {
	h.leaderboard = rank(h.scoreEntries())
	if h.leaderboard == nil {
		h.leaderboard = []LeaderboardEntry{} // encode as [] rather than null
	}
	h.rankByID = make(map[string]int, len(h.leaderboard))
	for _, e := range h.leaderboard {
		h.rankByID[e.PublicID] = e.Rank
	}
}

// write runs one store call synchronously, with a timeout. A failure is logged, not fatal: the
// live session runs from memory, and the scores are written again at the next question.
func (h *Hub) write(what string, fn func(ctx context.Context) error) {
	ctx, cancel := context.WithTimeout(context.Background(), dbTimeout)
	defer cancel()
	if err := fn(ctx); err != nil {
		log.Printf("session %s: %s: %v", h.session.ID, what, err)
	}
}

// Timers. Since Go 1.23, Stop guarantees the stopped timer's channel delivers nothing stale, so
// no draining is needed after Stop.

func (h *Hub) startHostTimer() {
	if h.host == nil && h.hostTimer == nil {
		h.hostTimer = time.NewTimer(h.timing.hostTimeout)
	}
}

func (h *Hub) stopHostTimer() {
	if h.hostTimer != nil {
		h.hostTimer.Stop()
		h.hostTimer = nil
	}
}

func (h *Hub) stopQuestionTimers() {
	if h.questionTimer != nil {
		h.questionTimer.Stop()
		h.questionTimer = nil
	}
	if h.countsTicker != nil {
		h.countsTicker.Stop()
		h.countsTicker = nil
	}
}

func (h *Hub) stopTimers() {
	h.stopQuestionTimers()
	h.stopHostTimer()
}

// ---- sending ------------------------------------------------------------------------------

// sendTo queues msg for c without waiting. If c's buffer is full the client is too slow to keep
// up, so it is disconnected rather than allowed to stall the session.
//
// The attached check matters: an earlier send in the same event may already have dropped c and
// closed its send channel, and sending on a closed channel panics.
func (h *Hub) sendTo(c *client, msg []byte) {
	if c == nil || (c != h.host && h.clients[c] == nil) {
		return // no longer attached
	}
	if !trySend(c, msg) {
		h.disconnect(c)
	}
}

func (h *Hub) sendToHost(msg []byte) {
	h.sendTo(h.host, msg)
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

// remainingMs is the time left on the open question, computed by the server.
func (h *Hub) remainingMs() *int64 {
	left := h.timeLimit(h.currentQuestion()) - time.Since(h.openedAt)
	ms := max(left.Milliseconds(), 0)
	return &ms
}

// boardForPhase is the leaderboard a snapshot shows: top 10 in reveal, everyone at the end.
func (h *Hub) boardForPhase() []LeaderboardEntry {
	switch h.phase {
	case phaseReveal:
		return topN(h.leaderboard, leaderboardSize)
	case phaseEnded:
		return h.leaderboard
	}
	return nil
}

func (h *Hub) hostSnapshot() []byte {
	players := make([]snapshotPlayer, 0, len(h.participants)) // non-nil, so it encodes as []
	for _, p := range h.participants {
		players = append(players, snapshotPlayer{
			PublicID: p.publicID, DisplayName: p.displayName, Connected: p.conn != nil,
		})
	}
	snap := hostSnapshot{
		Role:        "host",
		Session:     snapshotSession{ID: h.session.ID, RoomCode: h.session.RoomCode, QuizTitle: h.session.QuizTitle},
		Phase:       h.phase,
		Total:       len(h.session.Questions),
		Players:     players,
		Leaderboard: h.boardForPhase(),
	}

	switch h.phase {
	case phasePreview, phaseOpen, phaseReveal:
		q := h.currentQuestion()
		correct := q.CorrectIndex
		snap.Question = &snapshotQuestion{
			Position: q.Position, Text: q.Text, Options: q.Options,
			CorrectIndex: &correct, TimeLimitSeconds: q.TimeLimitSeconds,
		}
		if h.phase == phaseOpen {
			snap.Question.RemainingMs = h.remainingMs()
		}
		if h.phase != phasePreview {
			snap.Counts = h.counts
		}
	}
	return encode(typeSessionSnapshot, snap)
}

func (h *Hub) playerSnapshot(p *participant) []byte {
	snap := playerSnapshot{
		Role:          "player",
		You:           snapshotYou{PublicID: p.publicID, DisplayName: p.displayName, Score: p.score},
		Session:       snapshotSession{RoomCode: h.session.RoomCode, QuizTitle: h.session.QuizTitle},
		Phase:         h.phase,
		Total:         len(h.session.Questions),
		HostConnected: h.host != nil,
		Leaderboard:   h.boardForPhase(),
	}

	switch h.phase {
	case phasePreview:
		snap.Question = &snapshotQuestion{Position: h.currentQuestion().Position}

	case phaseOpen:
		q := h.currentQuestion()
		snap.Question = &snapshotQuestion{
			Position: q.Position, Text: q.Text, Options: q.Options, RemainingMs: h.remainingMs(),
		}
		if a, ok := h.answers[p.publicID]; ok {
			selected := a.selectedIndex
			snap.AnsweredIndex = &selected
		}

	case phaseReveal:
		q := h.currentQuestion()
		correct := q.CorrectIndex
		snap.Question = &snapshotQuestion{Position: q.Position, Text: q.Text, Options: q.Options}
		snap.CorrectIndex = &correct
		snap.Counts = h.counts
		// A player who joined during this reveal was not part of the ranking, so has no result.
		if _, ranked := h.rankByID[p.publicID]; ranked {
			result := h.result(p)
			snap.Result = &result
		}
	}
	return encode(typeSessionSnapshot, snap)
}
