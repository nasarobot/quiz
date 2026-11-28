package session

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

// pumpHarness runs the server side of one real WebSocket connection the way production will:
// the HTTP handler upgrades, starts writePump, then becomes readPump. The test plays the
// browser through `peer`, and plays the hub through the link channels.
type pumpHarness struct {
	peer       *websocket.Conn // the test's end of the connection
	client     *client         // the server's end
	inbound    chan inboundMessage
	unregister chan *client
	done       chan struct{} // the fake hub's done channel; close it to simulate the hub exiting
	exited     chan struct{} // closed when readPump returns
}

func startPumps(t *testing.T) *pumpHarness {
	t.Helper()
	h := &pumpHarness{
		inbound:    make(chan inboundMessage),
		unregister: make(chan *client, 1),
		done:       make(chan struct{}),
		exited:     make(chan struct{}),
	}
	clients := make(chan *client, 1)

	upgrader := websocket.Upgrader{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		configureConn(conn)
		c := newClient(conn)
		clients <- c
		go writePump(c)
		readPump(c, hubLink{inbound: h.inbound, unregister: h.unregister, done: h.done})
		close(h.exited)
	}))
	t.Cleanup(srv.Close)

	url := "ws" + strings.TrimPrefix(srv.URL, "http")
	peer, _, err := websocket.DefaultDialer.Dial(url, nil)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	t.Cleanup(func() { peer.Close() })
	h.peer = peer
	h.client = <-clients
	return h
}

// wait receives from ch or fails the test after a second.
func wait[T any](t *testing.T, ch <-chan T, what string) T {
	t.Helper()
	select {
	case v := <-ch:
		return v
	case <-time.After(time.Second):
		t.Fatalf("timed out waiting for %s", what)
		var zero T
		return zero
	}
}

func (h *pumpHarness) write(t *testing.T, frameType int, s string) {
	t.Helper()
	if err := h.peer.WriteMessage(frameType, []byte(s)); err != nil {
		t.Fatalf("peer write: %v", err)
	}
}

func TestReadPumpForwardsMessages(t *testing.T) {
	h := startPumps(t)

	before := time.Now()
	h.write(t, websocket.TextMessage, `{"type":"player:answer","data":{"position":2,"selected_index":1}}`)
	msg := wait(t, h.inbound, "inbound message")
	after := time.Now()

	if msg.bad || msg.msgType != typePlayerAnswer {
		t.Fatalf("msg = %+v, want a good player:answer", msg)
	}
	if msg.client != h.client {
		t.Error("message not tagged with the sending client")
	}
	if string(msg.data) != `{"position":2,"selected_index":1}` {
		t.Errorf("data = %s", msg.data)
	}
	if msg.receivedAt.Before(before) || msg.receivedAt.After(after) {
		t.Errorf("receivedAt %v not between %v and %v", msg.receivedAt, before, after)
	}
}

func TestReadPumpFlagsBadMessagesAndKeepsConnection(t *testing.T) {
	h := startPumps(t)

	bad := []struct {
		name      string
		frameType int
		body      string
	}{
		{"not json", websocket.TextMessage, `hello`},
		{"no type", websocket.TextMessage, `{"data":{}}`},
		{"binary frame", websocket.BinaryMessage, `{"type":"host:start"}`},
	}
	for _, b := range bad {
		h.write(t, b.frameType, b.body)
		if msg := wait(t, h.inbound, b.name); !msg.bad {
			t.Errorf("%s: bad = false, want true", b.name)
		}
	}

	// The connection is still usable afterwards.
	h.write(t, websocket.TextMessage, `{"type":"host:start"}`)
	if msg := wait(t, h.inbound, "good message"); msg.bad || msg.msgType != typeHostStart {
		t.Errorf("msg = %+v, want host:start", msg)
	}
}

func TestOversizedMessageClosesConnection(t *testing.T) {
	h := startPumps(t)

	h.write(t, websocket.TextMessage, `{"type":"x","data":"`+strings.Repeat("a", maxMessageSize)+`"}`)

	if c := wait(t, h.unregister, "unregister"); c != h.client {
		t.Error("unregistered a different client")
	}
	h.peer.SetReadDeadline(time.Now().Add(time.Second))
	_, _, err := h.peer.ReadMessage()
	if !websocket.IsCloseError(err, websocket.CloseMessageTooBig) {
		t.Errorf("peer read err = %v, want close 1009 (message too big)", err)
	}
}

func TestReadPumpUnregistersWhenPeerCloses(t *testing.T) {
	h := startPumps(t)

	h.peer.Close()

	if c := wait(t, h.unregister, "unregister"); c != h.client {
		t.Error("unregistered a different client")
	}
	wait(t, h.exited, "readPump exit")
}

func TestReadPumpExitsWhenHubIsDone(t *testing.T) {
	h := startPumps(t)

	// Simulate a hub that has exited: nobody reads inbound (unbuffered), and unregister's one
	// buffer slot is already taken, so both sends could only finish by noticing done.
	h.unregister <- nil
	close(h.done)
	h.write(t, websocket.TextMessage, `{"type":"host:start"}`)

	wait(t, h.exited, "readPump exit")
}

func TestWritePumpSendsInOrderThenCloses(t *testing.T) {
	h := startPumps(t)

	h.client.send <- encode(typeHostStatus, hostStatusData{Connected: false})
	h.client.send <- encode(typeSessionReplaced, nil)
	close(h.client.send) // the owner says: this client is finished

	h.peer.SetReadDeadline(time.Now().Add(time.Second))
	for _, want := range []string{
		`{"type":"host:status","data":{"connected":false}}`,
		`{"type":"session:replaced"}`,
	} {
		_, got, err := h.peer.ReadMessage()
		if err != nil {
			t.Fatalf("read: %v", err)
		}
		if string(got) != want {
			t.Errorf("got %s, want %s", got, want)
		}
	}

	_, _, err := h.peer.ReadMessage()
	var closeErr *websocket.CloseError
	if !errors.As(err, &closeErr) || closeErr.Code != websocket.CloseNormalClosure {
		t.Errorf("err = %v, want a normal close frame (1000)", err)
	}
}

func TestTrySendDropsWhenBufferFull(t *testing.T) {
	c := &client{send: make(chan []byte, 2)}

	if !trySend(c, []byte("a")) || !trySend(c, []byte("b")) {
		t.Fatal("sends into a buffer with room should succeed")
	}
	if trySend(c, []byte("c")) {
		t.Error("send into a full buffer should fail, not block")
	}
}
