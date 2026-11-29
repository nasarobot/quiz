package session

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gorilla/websocket"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"quiz/internal/auth"
	"quiz/internal/db"
	"quiz/internal/httpx"
	"quiz/internal/question"
)

const (
	maxDisplayNameChars = 30
	connectDBTimeout    = 10 * time.Second // the connection goroutine's database work, retries included
)

// WSHandler serves GET /ws. Each request's goroutine is the connection goroutine of
// docs/concurrency.md: it checks the identity message, does that identity's database work, finds
// or creates the hub, starts writePump, registers with the hub, and then becomes readPump.
type WSHandler struct {
	pool     *pgxpool.Pool
	registry *Registry
	tokens   *auth.Tokens

	// The default Upgrader checks that the Origin header matches the Host, which is true because
	// the browser reaches the backend through a same-origin proxy (docs/architecture.md).
	upgrader websocket.Upgrader
}

func NewWSHandler(pool *pgxpool.Pool, registry *Registry, tokens *auth.Tokens) *WSHandler {
	return &WSHandler{pool: pool, registry: registry, tokens: tokens}
}

// connError is a reason to refuse a connection: an `error` message with this code, then close.
// It implements the error interface, so the identity steps can return it like any other error.
type connError struct {
	code    string
	message string
}

func (e *connError) Error() string { return e.code + ": " + e.message }

func refuse(code, message string) error { return &connError{code: code, message: message} }

// sessionRow is the part of a sessions row the connection goroutine needs.
type sessionRow struct {
	id        string
	userID    string
	roomCode  string
	quizTitle string
	status    string
}

func (h *WSHandler) Connect(w http.ResponseWriter, r *http.Request) {
	conn, err := h.upgrader.Upgrade(w, r, nil)
	if err != nil {
		return // Upgrade has already written an HTTP error response
	}
	configureConn(conn)

	hub, reg, err := h.identify(conn)
	if err != nil {
		var ce *connError
		if !errors.As(err, &ce) {
			log.Printf("ws: %v", err) // a database failure, not the client's fault
			ce = &connError{code: codeServerError, message: "Something went wrong, try again"}
		}
		closeWithError(conn, ce.code, ce.message)
		return
	}

	// From here on writePump is the only writer to conn.
	c := newClient(conn)
	reg.client = c
	go writePump(c)

	if !hub.Register(reg) {
		// The hub ended between finding it and registering. The hub never saw this client, so
		// this goroutine still owns it and closes send itself.
		// writePump sends the error, then the close frame, then closes the socket.
		c.send <- encodeError(codeSessionEnded, "Session has ended")
		close(c.send)
		return
	}
	readPump(c, hub.link())
}

// identify reads the first message and resolves it to a hub and a registration (without the
// client, which is attached by Connect).
func (h *WSHandler) identify(conn *websocket.Conn) (*Hub, registration, error) {
	env, err := readIdentity(conn)
	if err != nil {
		return nil, registration{}, err
	}

	ctx, cancel := context.WithTimeout(context.Background(), connectDBTimeout)
	defer cancel()

	switch env.Type {
	case typeHostAuth:
		return h.identifyHost(ctx, env.Data)
	case typePlayerJoin:
		return h.identifyJoin(ctx, env.Data)
	case typePlayerRejoin:
		return h.identifyRejoin(ctx, env.Data)
	}
	return nil, registration{}, refuse(codeBadMessage, "First message must be host:auth, player:join or player:rejoin")
}

// readIdentity waits up to identityTimeout for the first message.
func readIdentity(conn *websocket.Conn) (envelope, error) {
	conn.SetReadDeadline(time.Now().Add(identityTimeout))
	frameType, raw, err := conn.ReadMessage()
	if err != nil {
		// errors.As finds a net.Error inside err; Timeout() tells a missed deadline apart from
		// the client closing the socket or sending too much.
		var netErr interface{ Timeout() bool }
		if errors.As(err, &netErr) && netErr.Timeout() {
			return envelope{}, refuse(codeIdentityTimeout, "No identity message received")
		}
		return envelope{}, refuse(codeBadMessage, "Could not read the first message")
	}

	var env envelope
	if frameType != websocket.TextMessage || json.Unmarshal(raw, &env) != nil {
		return envelope{}, refuse(codeBadMessage, "Message must be a JSON object with a type")
	}
	return env, nil
}

func (h *WSHandler) identifyHost(ctx context.Context, raw json.RawMessage) (*Hub, registration, error) {
	var data hostAuthData
	if json.Unmarshal(raw, &data) != nil || data.Token == "" || data.SessionID == "" {
		return nil, registration{}, refuse(codeBadMessage, "host:auth needs token and session_id")
	}

	userID, err := h.tokens.Verify(data.Token)
	if err != nil {
		return nil, registration{}, refuse(codeUnauthorized, "Invalid or expired token")
	}
	if !httpx.IsUUID(data.SessionID) {
		return nil, registration{}, refuse(codeSessionNotFound, "No such session")
	}

	s, err := h.loadSession(ctx, "where id = $1", data.SessionID)
	if err != nil {
		return nil, registration{}, err
	}
	if s.userID != userID {
		return nil, registration{}, refuse(codeUnauthorized, "Not your session")
	}

	hub, err := h.findHub(ctx, s)
	if err != nil {
		return nil, registration{}, err
	}
	return hub, registration{kind: regHost}, nil
}

func (h *WSHandler) identifyJoin(ctx context.Context, raw json.RawMessage) (*Hub, registration, error) {
	var data playerJoinData
	if json.Unmarshal(raw, &data) != nil {
		return nil, registration{}, refuse(codeBadMessage, "player:join needs room_code and display_name")
	}
	name := strings.TrimSpace(data.DisplayName)
	if n := utf8.RuneCountInString(name); n < 1 || n > maxDisplayNameChars {
		return nil, registration{}, refuse(codeBadMessage, "Display name must be 1–30 characters")
	}

	s, err := h.loadSessionByRoomCode(ctx, data.RoomCode)
	if err != nil {
		return nil, registration{}, err
	}
	hub, err := h.findHub(ctx, s)
	if err != nil {
		return nil, registration{}, err
	}

	// The participant row is written here, before registering, so a join never makes the hub
	// wait on the database (docs/architecture.md → Database write paths).
	reg := registration{kind: regJoin, displayName: name}
	err = db.WithRetry(ctx, func(ctx context.Context) error {
		return h.pool.QueryRow(ctx, `
			insert into participants (session_id, display_name) values ($1, $2)
			returning public_id, private_id`, s.id, name).Scan(&reg.publicID, &reg.privateID)
	})
	if err != nil {
		return nil, registration{}, err
	}
	return hub, reg, nil
}

func (h *WSHandler) identifyRejoin(ctx context.Context, raw json.RawMessage) (*Hub, registration, error) {
	var data playerRejoinData
	if json.Unmarshal(raw, &data) != nil || data.PrivateID == "" {
		return nil, registration{}, refuse(codeBadMessage, "player:rejoin needs room_code and private_id")
	}

	// 1. The live session using this room code, as for a join. If there is one, the hub checks
	//    the private_id against its own memory: a seat from an older game with the same code is
	//    unknown there (session_not_found), so the client clears it and joins the new game.
	s, err := h.loadSessionByRoomCode(ctx, data.RoomCode)
	if err != nil {
		var ce *connError
		if errors.As(err, &ce) && ce.code == codeSessionNotFound {
			// 2. No live session has this code. If this seat belonged to a session with this
			//    code, that game has ended (and the code is not reused yet): say so, instead of
			//    a bare "not found" that the client would read as a stale seat.
			return nil, registration{}, h.rejoinEndedOrNotFound(ctx, data.PrivateID, data.RoomCode, err)
		}
		return nil, registration{}, err
	}
	hub, err := h.findHub(ctx, s)
	if err != nil {
		return nil, registration{}, err
	}
	return hub, registration{kind: regRejoin, privateID: data.PrivateID}, nil
}

// rejoinEndedOrNotFound is the fallback for a rejoin whose room code no live session uses. It
// returns session_ended if the private_id was a participant of a session with that code (which
// must have ended), otherwise notFound unchanged. Only reached on this rare path, so a normal
// rejoin costs no extra query.
func (h *WSHandler) rejoinEndedOrNotFound(ctx context.Context, privateID, roomCode string, notFound error) error {
	if !httpx.IsUUID(privateID) {
		return notFound // not a UUID: cannot be anyone's seat (and would fail the uuid cast)
	}
	var wasHere bool
	err := db.WithRetry(ctx, func(ctx context.Context) error {
		return h.pool.QueryRow(ctx, `
			select exists (
				select 1 from participants p
				join sessions s on s.id = p.session_id
				where p.private_id = $1 and s.room_code = $2
			)`, privateID, normalizeRoomCode(roomCode)).Scan(&wasHere)
	})
	if err != nil {
		return err
	}
	if wasHere {
		return refuse(codeSessionEnded, "Session has ended")
	}
	return notFound
}

// loadSessionByRoomCode finds the session currently using a room code. Room codes are unique
// only among sessions that have not ended, so an ended session is never found this way.
func (h *WSHandler) loadSessionByRoomCode(ctx context.Context, roomCode string) (sessionRow, error) {
	code := normalizeRoomCode(roomCode)
	if len(code) != roomCodeLength {
		return sessionRow{}, refuse(codeSessionNotFound, "No session with that room code")
	}
	return h.loadSession(ctx, "where room_code = $1 and status <> 'ended'", code)
}

// normalizeRoomCode trims and upper-cases, so "k7qx2m " finds K7QX2M.
func normalizeRoomCode(roomCode string) string {
	return strings.ToUpper(strings.TrimSpace(roomCode))
}

// loadSession reads one session. where is one of the fixed clauses above, never user input.
func (h *WSHandler) loadSession(ctx context.Context, where string, arg string) (sessionRow, error) {
	var s sessionRow
	err := db.WithRetry(ctx, func(ctx context.Context) error {
		return h.pool.QueryRow(ctx, `
			select id, user_id, room_code, quiz_title, status from sessions `+where, arg).
			Scan(&s.id, &s.userID, &s.roomCode, &s.quizTitle, &s.status)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return sessionRow{}, refuse(codeSessionNotFound, "No such session")
	}
	return s, err
}

// findHub returns the session's hub, creating it if this is the session's first connection
// (docs/architecture.md → Lifecycle of a live session).
func (h *WSHandler) findHub(ctx context.Context, s sessionRow) (*Hub, error) {
	if s.status == StatusEnded {
		return nil, refuse(codeSessionEnded, "Session has ended")
	}
	if hub := h.registry.Get(s.id); hub != nil {
		return hub, nil
	}

	if s.status == StatusActive {
		// Active but no hub: the server restarted mid-session. Its live state is gone, so the
		// session is ended instead of resumed.
		err := db.WithRetry(ctx, func(ctx context.Context) error {
			_, err := h.pool.Exec(ctx, `
				update sessions set status = 'ended', ended_at = now()
				where id = $1 and status = 'active'`, s.id)
			return err
		})
		if err != nil {
			return nil, err
		}
		return nil, refuse(codeSessionEnded, "Session has ended")
	}

	// Waiting: load the questions outside the registry, then ask it to create the hub. If another
	// connection created it meanwhile, Create returns that one and these questions are dropped.
	questions, err := loadLiveQuestions(ctx, h.pool, s.id)
	if err != nil {
		return nil, err
	}
	hub := h.registry.Create(liveSession{
		ID: s.id, RoomCode: s.roomCode, QuizTitle: s.quizTitle, HostUserID: s.userID, Questions: questions,
	})
	if hub == nil {
		return nil, refuse(codeSessionEnded, "Server is shutting down")
	}
	return hub, nil
}

// loadLiveQuestions reads a session's question copies in order: what the hub runs.
func loadLiveQuestions(ctx context.Context, pool *pgxpool.Pool, sessionID string) ([]question.Question, error) {
	var questions []question.Question
	err := db.WithRetry(ctx, func(ctx context.Context) error {
		questions = nil // start again from empty if this is a retry
		rows, err := pool.Query(ctx, `
			select id, position, text, options, correct_index, time_limit_seconds
			from session_questions where session_id = $1 order by position`, sessionID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var q question.Question
			if err := rows.Scan(&q.ID, &q.Position, &q.Text, &q.Options, &q.CorrectIndex, &q.TimeLimitSeconds); err != nil {
				return err
			}
			questions = append(questions, q)
		}
		return rows.Err()
	})
	return questions, err
}

// closeWithError refuses a connection before writePump has started, so this goroutine is still
// the only writer and may write to the socket directly.
func closeWithError(conn *websocket.Conn, code, message string) {
	conn.SetWriteDeadline(time.Now().Add(writeWait))
	conn.WriteMessage(websocket.TextMessage, encodeError(code, message))
	conn.WriteMessage(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseNormalClosure, ""))
	conn.Close()
}
