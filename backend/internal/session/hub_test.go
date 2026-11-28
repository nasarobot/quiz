package session

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"quiz/internal/question"
)

// The hub never touches a client's socket, only its send channel, so these tests use clients
// with no connection and read what the hub queued for them straight from send.

func startTestHub(t *testing.T) *Hub {
	t.Helper()
	h := newHub(liveSession{
		ID: "s1", RoomCode: "K7QX2M", QuizTitle: "World Capitals", HostUserID: "u1",
		Questions: make([]question.Question, 3),
	})
	ctx, cancel := context.WithCancel(context.Background())
	go h.run(ctx)
	t.Cleanup(func() {
		cancel()
		<-h.done
	})
	return h
}

func testClient() *client {
	return &client{send: make(chan []byte, 16)}
}

// recv returns the next message queued for c, failing if none arrives or c was closed.
func recv(t *testing.T, c *client) envelope {
	t.Helper()
	select {
	case b, ok := <-c.send:
		if !ok {
			t.Fatal("send channel closed, expected a message")
		}
		var env envelope
		if err := json.Unmarshal(b, &env); err != nil {
			t.Fatalf("bad JSON from hub: %s", b)
		}
		return env
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for a message")
		return envelope{}
	}
}

// expect receives the next message, checks its type and decodes its data into out (if non-nil).
func expect(t *testing.T, c *client, msgType string, out any) {
	t.Helper()
	env := recv(t, c)
	if env.Type != msgType {
		t.Fatalf("got %s %s, want %s", env.Type, env.Data, msgType)
	}
	if out != nil {
		if err := json.Unmarshal(env.Data, out); err != nil {
			t.Fatalf("decode %s data %s: %v", msgType, env.Data, err)
		}
	}
}

// expectNothing checks that nothing is queued for c within a short wait.
func expectNothing(t *testing.T, c *client) {
	t.Helper()
	select {
	case b, ok := <-c.send:
		if ok {
			t.Fatalf("unexpected message: %s", b)
		}
		t.Fatal("unexpected close")
	case <-time.After(50 * time.Millisecond):
	}
}

// expectClosed checks that c's send channel is closed, with nothing else queued first.
func expectClosed(t *testing.T, c *client) {
	t.Helper()
	select {
	case b, ok := <-c.send:
		if ok {
			t.Fatalf("expected close, got message: %s", b)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for close")
	}
}

func register(t *testing.T, h *Hub, reg registration) {
	t.Helper()
	if !h.Register(reg) {
		t.Fatal("Register returned false on a running hub")
	}
}

func connectHost(t *testing.T, h *Hub) (*client, hostSnapshot) {
	t.Helper()
	c := testClient()
	register(t, h, registration{kind: regHost, client: c})
	var snap hostSnapshot
	expect(t, c, typeSessionSnapshot, &snap)
	return c, snap
}

// joinPlayer joins a new player called name, whose IDs are derived from it.
func joinPlayer(t *testing.T, h *Hub, name string) (*client, playerSnapshot) {
	t.Helper()
	c := testClient()
	register(t, h, registration{
		kind: regJoin, client: c,
		publicID: "pub-" + name, privateID: "priv-" + name, displayName: name,
	})
	var joined joinedData
	expect(t, c, typeSessionJoined, &joined)
	if joined.PrivateID != "priv-"+name || joined.PublicID != "pub-"+name {
		t.Fatalf("joined = %+v", joined)
	}
	var snap playerSnapshot
	expect(t, c, typeSessionSnapshot, &snap)
	return c, snap
}

func rejoinPlayer(t *testing.T, h *Hub, name string) *client {
	t.Helper()
	c := testClient()
	register(t, h, registration{kind: regRejoin, client: c, privateID: "priv-" + name})
	return c
}

func TestHostSnapshotInLobby(t *testing.T) {
	h := startTestHub(t)
	_, snap := connectHost(t, h)

	if snap.Role != "host" || snap.Phase != phaseLobby || snap.Total != 3 {
		t.Errorf("snapshot = %+v", snap)
	}
	if snap.Session.ID != "s1" || snap.Session.RoomCode != "K7QX2M" || snap.Session.QuizTitle != "World Capitals" {
		t.Errorf("session = %+v", snap.Session)
	}
	if snap.Players == nil || len(snap.Players) != 0 {
		t.Errorf("players = %v, want an empty list", snap.Players)
	}
}

func TestPlayerJoinsBeforeHost(t *testing.T) {
	h := startTestHub(t)

	player, snap := joinPlayer(t, h, "Sam")
	if snap.Role != "player" || snap.HostConnected || snap.You.DisplayName != "Sam" || snap.Phase != phaseLobby {
		t.Errorf("player snapshot = %+v", snap)
	}

	_, hostSnap := connectHost(t, h)
	if len(hostSnap.Players) != 1 || hostSnap.Players[0] != (snapshotPlayer{PublicID: "pub-Sam", DisplayName: "Sam", Connected: true}) {
		t.Errorf("host players = %+v", hostSnap.Players)
	}

	var status hostStatusData
	expect(t, player, typeHostStatus, &status)
	if !status.Connected {
		t.Error("player should be told the host connected")
	}
}

func TestHostIsToldAboutJoins(t *testing.T) {
	h := startTestHub(t)
	host, _ := connectHost(t, h)

	_, snap := joinPlayer(t, h, "Sam")
	if !snap.HostConnected {
		t.Error("player snapshot should say the host is connected")
	}

	var joined playerJoinedData
	expect(t, host, typePlayerJoined, &joined)
	if joined != (playerJoinedData{PublicID: "pub-Sam", DisplayName: "Sam"}) {
		t.Errorf("player:joined = %+v", joined)
	}
}

func TestPlayerLeavesAndReturns(t *testing.T) {
	h := startTestHub(t)
	host, _ := connectHost(t, h)
	player, _ := joinPlayer(t, h, "Sam")
	expect(t, host, typePlayerJoined, nil)

	h.unregister <- player // what readPump does when the socket closes
	expectClosed(t, player)
	var left playerRefData
	expect(t, host, typePlayerLeft, &left)
	if left.PublicID != "pub-Sam" {
		t.Errorf("player:left = %+v", left)
	}

	back := rejoinPlayer(t, h, "Sam")
	var snap playerSnapshot
	expect(t, back, typeSessionSnapshot, &snap)
	if snap.You.PublicID != "pub-Sam" || snap.You.DisplayName != "Sam" {
		t.Errorf("rejoin snapshot you = %+v", snap.You)
	}
	var returned playerRefData
	expect(t, host, typePlayerReturned, &returned)
	if returned.PublicID != "pub-Sam" {
		t.Errorf("player:returned = %+v", returned)
	}
}

func TestRejoinWithUnknownPrivateID(t *testing.T) {
	h := startTestHub(t)

	c := rejoinPlayer(t, h, "nobody")
	var e errorData
	expect(t, c, typeError, &e)
	if e.Code != codeSessionNotFound {
		t.Errorf("error = %+v", e)
	}
	expectClosed(t, c)
}

// Reconnect race: the new connection registers before the old one's unregister arrives.
func TestReconnectRace(t *testing.T) {
	h := startTestHub(t)
	host, _ := connectHost(t, h)
	oldConn, _ := joinPlayer(t, h, "Sam")
	expect(t, host, typePlayerJoined, nil)

	newConn := rejoinPlayer(t, h, "Sam")
	expect(t, newConn, typeSessionSnapshot, nil)
	expect(t, oldConn, typeSessionReplaced, nil)
	expectClosed(t, oldConn)

	h.unregister <- oldConn // arrives late
	expectNothing(t, host)  // no player:left, no player:returned: Sam never looked gone

	// A fresh host connection (replacing the first) shows Sam still connected.
	_, snap := connectHost(t, h)
	if len(snap.Players) != 1 || !snap.Players[0].Connected {
		t.Errorf("players = %+v, want Sam connected", snap.Players)
	}
	expect(t, host, typeSessionReplaced, nil)
	expectClosed(t, host)
	expectNothing(t, newConn) // the host was replaced, not away: players are not told anything
}

func TestHostDisconnectIsBroadcast(t *testing.T) {
	h := startTestHub(t)
	host, _ := connectHost(t, h)
	player, _ := joinPlayer(t, h, "Sam")
	expect(t, host, typePlayerJoined, nil)

	h.unregister <- host
	expectClosed(t, host)

	var status hostStatusData
	expect(t, player, typeHostStatus, &status)
	if status.Connected {
		t.Error("player should be told the host disconnected")
	}

	connectHost(t, h)
	expect(t, player, typeHostStatus, &status)
	if !status.Connected {
		t.Error("player should be told the host is back")
	}
}

func TestSlowClientIsDropped(t *testing.T) {
	h := startTestHub(t)
	host, _ := connectHost(t, h)

	// An unbuffered send channel with nobody reading is a client that is never ready, so the
	// hub's very first send to it fails and it is dropped.
	slow := &client{send: make(chan []byte)}
	register(t, h, registration{kind: regJoin, client: slow, publicID: "pub-Slow", privateID: "priv-Slow", displayName: "Slow"})

	// The host hears about the join, then the drop, so it ends up showing the player as gone.
	// (Read the host first: player:left is sent only after the drop, so reading slow's channel
	// afterwards cannot accidentally make room for a send.)
	expect(t, host, typePlayerJoined, nil)
	expect(t, host, typePlayerLeft, nil)
	expectClosed(t, slow) // and the hub did not panic sending to it after closing it
}

func TestBadAndStrayMessages(t *testing.T) {
	h := startTestHub(t)
	host, _ := connectHost(t, h)

	h.inbound <- inboundMessage{client: host, bad: true}
	var e errorData
	expect(t, host, typeError, &e)
	if e.Code != codeBadMessage {
		t.Errorf("error = %+v", e)
	}

	// A message from a connection the hub does not know (e.g. one already replaced) is ignored.
	stranger := testClient()
	h.inbound <- inboundMessage{client: stranger, msgType: typeHostStart}
	expectNothing(t, stranger)
}

func TestRegisterAfterHubStopped(t *testing.T) {
	h := newHub(liveSession{ID: "s1"})
	ctx, cancel := context.WithCancel(context.Background())
	go h.run(ctx)
	cancel()
	<-h.done

	if h.Register(registration{kind: regHost, client: testClient()}) {
		t.Error("Register should return false once the hub has exited")
	}
}

func TestShutdownClosesEveryConnection(t *testing.T) {
	h := newHub(liveSession{ID: "s1"})
	ctx, cancel := context.WithCancel(context.Background())
	go h.run(ctx)

	host, _ := connectHost(t, h)
	player, _ := joinPlayer(t, h, "Sam")
	expect(t, host, typePlayerJoined, nil)

	cancel()
	<-h.done
	expectClosed(t, host)
	expectClosed(t, player)
}

// Nothing the host receives may contain a player's private_id.
func TestHostNeverSeesPrivateID(t *testing.T) {
	h := startTestHub(t)
	host, _ := connectHost(t, h)
	player, _ := joinPlayer(t, h, "Sam")
	h.unregister <- player
	rejoinPlayer(t, h, "Sam")

	_, snap := connectHost(t, h) // replaces host; its snapshot lists Sam
	if b, _ := json.Marshal(snap); strings.Contains(string(b), "priv-") {
		t.Errorf("host snapshot leaks a private_id: %s", b)
	}
	for {
		b, ok := <-host.send
		if !ok {
			break // replaced and closed: everything it was sent has been checked
		}
		if strings.Contains(string(b), "priv-") {
			t.Errorf("host message leaks a private_id: %s", b)
		}
	}
}
