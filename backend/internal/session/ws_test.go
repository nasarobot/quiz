package session

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"quiz/internal/auth"
)

// These cover the identity checks that refuse a connection before any database work, so the
// handler runs with no pool and no registry. The paths that need Postgres (session lookups,
// participant insert, hub creation) are covered by the end-to-end run against Supabase.
func dialTestWS(t *testing.T) *websocket.Conn {
	t.Helper()
	h := NewWSHandler(nil, nil, auth.NewTokens(strings.Repeat("s", 32)))
	srv := httptest.NewServer(http.HandlerFunc(h.Connect))
	t.Cleanup(srv.Close)

	conn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(srv.URL, "http"), nil)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	t.Cleanup(func() { conn.Close() })
	return conn
}

// expectRefused reads the error the server sends, then checks that it closes the connection.
func expectRefused(t *testing.T, conn *websocket.Conn, wantCode string) {
	t.Helper()
	conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	_, raw, err := conn.ReadMessage()
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	var msg struct {
		Type string    `json:"type"`
		Data errorData `json:"data"`
	}
	if err := json.Unmarshal(raw, &msg); err != nil || msg.Type != typeError || msg.Data.Code != wantCode {
		t.Fatalf("got %s, want error %s", raw, wantCode)
	}
	if _, _, err := conn.ReadMessage(); !websocket.IsCloseError(err, websocket.CloseNormalClosure) {
		t.Errorf("after the error: %v, want a normal close", err)
	}
}

func TestIdentityRefusedBeforeDatabase(t *testing.T) {
	cases := []struct {
		name  string
		first string
		code  string
	}{
		{"not json", `hello`, codeBadMessage},
		{"not an identity message", `{"type":"host:start"}`, codeBadMessage},
		{"host without token", `{"type":"host:auth","data":{"session_id":"x"}}`, codeBadMessage},
		{"bad token", `{"type":"host:auth","data":{"token":"nope","session_id":"0b8a6f1e-1111-2222-3333-444455556666"}}`, codeUnauthorized},
		{"empty display name", `{"type":"player:join","data":{"room_code":"K7QX2M","display_name":"   "}}`, codeBadMessage},
		{"display name too long", `{"type":"player:join","data":{"room_code":"K7QX2M","display_name":"` + strings.Repeat("é", 31) + `"}}`, codeBadMessage},
		{"room code wrong length", `{"type":"player:join","data":{"room_code":"K7Q","display_name":"Sam"}}`, codeSessionNotFound},
		{"rejoin without private_id", `{"type":"player:rejoin","data":{"room_code":"K7QX2M"}}`, codeBadMessage},
		// No live session (code too short), and the ended-session fallback is skipped because
		// the private_id is not a UUID, so this never reaches the database.
		{"rejoin with unknown code and malformed private_id", `{"type":"player:rejoin","data":{"room_code":"K7Q","private_id":"nope"}}`, codeSessionNotFound},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			conn := dialTestWS(t)
			if err := conn.WriteMessage(websocket.TextMessage, []byte(tc.first)); err != nil {
				t.Fatal(err)
			}
			expectRefused(t, conn, tc.code)
		})
	}
}

func TestHostWithValidTokenButBadSessionID(t *testing.T) {
	tokens := auth.NewTokens(strings.Repeat("s", 32))
	token, err := tokens.Issue("0b8a6f1e-1111-2222-3333-444455556666")
	if err != nil {
		t.Fatal(err)
	}
	h := NewWSHandler(nil, nil, tokens)
	srv := httptest.NewServer(http.HandlerFunc(h.Connect))
	defer srv.Close()
	conn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(srv.URL, "http"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()

	conn.WriteMessage(websocket.TextMessage, []byte(`{"type":"host:auth","data":{"token":"`+token+`","session_id":"not-a-uuid"}}`))
	expectRefused(t, conn, codeSessionNotFound)
}
