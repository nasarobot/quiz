package session

import (
	"encoding/json"
	"time"

	"github.com/gorilla/websocket"
)

// Connection limits (docs/ws-protocol.md → Keep-alive and limits).
const (
	writeWait       = 10 * time.Second // max time to write one message to the socket
	pongWait        = 20 * time.Second // no pong (or any message) for this long → connection is dead
	pingPeriod      = 10 * time.Second // how often writePump pings; must be less than pongWait
	maxMessageSize  = 4096             // bytes; a larger incoming message closes the connection
	identityTimeout = 5 * time.Second  // time allowed for the first (identity) message
	sendBufferSize  = 64               // messages queued for one client before the hub drops it
)

// client is one WebSocket connection: the host or one player.
//
// Who may touch what (docs/concurrency.md):
//   - conn: read only by readPump, written only by writePump. gorilla/websocket allows one
//     reader and one writer at a time, and this split guarantees exactly that.
//   - send: the hub sends on it; writePump drains it. Closed by the client's owner exactly once:
//     the hub after accepting the client, otherwise the connection goroutine.
//   - isHost, publicID: set by the connection goroutine before the client is registered and
//     never changed afterwards, so any goroutine may read them without a lock.
type client struct {
	conn *websocket.Conn
	send chan []byte

	isHost   bool
	publicID string // players only: the participant this connection speaks for
}

func newClient(conn *websocket.Conn) *client {
	return &client{
		conn: conn,
		send: make(chan []byte, sendBufferSize),
	}
}

// inboundMessage is what readPump forwards to the hub. The sender is the client pointer, never
// an ID taken from the message itself (docs/identity.md → The connection is the identity).
type inboundMessage struct {
	client     *client
	msgType    string          // envelope "type"; empty when bad is true
	data       json.RawMessage // envelope "data", decoded later by the hub per message type
	receivedAt time.Time       // server time on receipt; used to time answers
	bad        bool            // not valid JSON, no type, or not a text frame → hub replies bad_message
}

// hubLink is the part of a hub that readPump needs: where to send messages and how to tell that
// the hub has exited. Passing just these channels (instead of the whole hub) keeps readPump
// independent of the hub, so it can be tested on its own.
//
// The arrows in the types restrict direction: readPump can only send on inbound and unregister,
// and only receive on done.
type hubLink struct {
	inbound    chan<- inboundMessage
	unregister chan<- *client
	done       <-chan struct{} // closed when the hub exits
}

// configureConn applies the incoming size limit. Called once, right after the upgrade, so the
// identity message is limited too.
func configureConn(conn *websocket.Conn) {
	conn.SetReadLimit(maxMessageSize)
}

// readPump reads messages from the socket and forwards them to the hub until the connection
// closes. It runs on the connection goroutine (the HTTP handler goroutine), after the client
// has been registered with the hub.
//
// When it returns it tells the hub the client has gone (unregister) and closes the socket.
func readPump(c *client, link hubLink) {
	defer func() {
		// Each send to the hub also listens on done: if the hub has already exited, nothing
		// would ever receive, and a plain send would block this goroutine forever.
		select {
		case link.unregister <- c:
		case <-link.done:
		}
		c.conn.Close() // also makes writePump's next write fail, so it exits too
	}()

	// The read deadline is how a silently dropped connection is detected. Each pong pushes the
	// deadline forward; if pongs stop arriving, ReadMessage returns a timeout error.
	// The pong handler is called from inside ReadMessage, i.e. on this same goroutine.
	c.conn.SetReadDeadline(time.Now().Add(pongWait))
	c.conn.SetPongHandler(func(string) error {
		return c.conn.SetReadDeadline(time.Now().Add(pongWait))
	})

	for {
		frameType, raw, err := c.conn.ReadMessage()
		if err != nil {
			// The socket closed, timed out, or the message was over maxMessageSize (gorilla
			// then closes the connection itself). In every case this connection is finished.
			return
		}

		msg := inboundMessage{client: c, receivedAt: time.Now()}
		var env envelope
		if frameType != websocket.TextMessage || json.Unmarshal(raw, &env) != nil || env.Type == "" {
			msg.bad = true
		} else {
			msg.msgType = env.Type
			msg.data = env.Data
		}

		select {
		case link.inbound <- msg:
		case <-link.done:
			return
		}
	}
}

// writePump sends everything queued on c.send to the socket, and pings every pingPeriod. It is
// the only goroutine that writes to the connection, including pings and the close frame.
//
// When c.send is closed it sends a close frame and exits. If a write fails it exits early; the
// hub notices when the client's send buffer fills, or when readPump unregisters.
func writePump(c *client) {
	ticker := time.NewTicker(pingPeriod)
	defer func() {
		ticker.Stop()
		c.conn.Close() // makes readPump's ReadMessage return an error, so it exits too
	}()

	for {
		select {
		// The two-value receive: ok is false once the channel is closed and empty, which is
		// how the owner tells writePump to finish.
		case msg, ok := <-c.send:
			c.conn.SetWriteDeadline(time.Now().Add(writeWait))
			if !ok {
				c.conn.WriteMessage(websocket.CloseMessage,
					websocket.FormatCloseMessage(websocket.CloseNormalClosure, ""))
				return
			}
			if err := c.conn.WriteMessage(websocket.TextMessage, msg); err != nil {
				return
			}

		case <-ticker.C:
			c.conn.SetWriteDeadline(time.Now().Add(writeWait))
			if err := c.conn.WriteMessage(websocket.PingMessage, nil); err != nil {
				return
			}
		}
	}
}

// trySend queues msg for c without ever waiting. It returns false if c's buffer is full, which
// means the client is too slow to keep up; the hub then drops it instead of stalling the whole
// session (docs/concurrency.md → Pitfalls).
//
// A select with a default case never blocks: if the send cannot happen right now, default runs.
func trySend(c *client, msg []byte) bool {
	select {
	case c.send <- msg:
		return true
	default:
		return false
	}
}
