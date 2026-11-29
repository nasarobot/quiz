package session

import (
	"encoding/json"
	"fmt"
)

// WebSocket message types, payloads and error codes (docs/ws-protocol.md). This file is the Go
// side of that contract: field names and JSON tags must match the doc exactly.

// Client → server message types.
const (
	typeHostAuth     = "host:auth"
	typePlayerJoin   = "player:join"
	typePlayerRejoin = "player:rejoin"

	typeHostStart      = "host:start"
	typeHostPublish    = "host:publish"
	typeHostInvalidate = "host:invalidate"
	typeHostNext       = "host:next"
	typeHostEnd        = "host:end"
	typePlayerAnswer   = "player:answer"
)

// Server → client message types.
const (
	typeSessionJoined   = "session:joined"
	typeSessionSnapshot = "session:snapshot"
	typePlayerJoined    = "player:joined"
	typePlayerLeft      = "player:left"
	typePlayerReturned  = "player:returned"
	typeHostStatus      = "host:status"
	typeQuestionPreview = "question:preview"
	typeQuestionReady   = "question:get_ready"
	typeQuestionOpen    = "question:open"
	typeAnswerAccepted  = "answer:accepted"
	typeAnswerCounts    = "answer:counts"
	typeQuestionReveal  = "question:reveal"
	typeQuestionResult  = "question:result"
	typeSessionEnded    = "session:ended"
	typeSessionReplaced = "session:replaced"
	typeError           = "error"
)

// Error codes sent in an `error` message.
const (
	codeBadMessage      = "bad_message"
	codeIdentityTimeout = "identity_timeout"
	codeUnauthorized    = "unauthorized"
	codeSessionNotFound = "session_not_found"
	codeSessionEnded    = "session_ended"
	codeInvalidState    = "invalid_state"
	codeAnswerRejected  = "answer_rejected"
	codeServerError     = "server_error"
)

// Hub phases (docs/states.md → Hub phase). Sent in snapshots as `phase`.
const (
	phaseLobby   = "lobby"
	phasePreview = "preview"
	phaseOpen    = "open"
	phaseReveal  = "reveal"
	phaseEnded   = "ended"
)

// envelope is the shape of every incoming message: { "type": "...", "data": {...} }.
//
// json.RawMessage keeps `data` as undecoded bytes. The type has to be read first to know which
// struct `data` should be decoded into, so decoding happens in two steps.
type envelope struct {
	Type string          `json:"type"`
	Data json.RawMessage `json:"data,omitempty"`
}

// outgoing is the shape of every message the server sends. `any` lets one struct carry every
// payload type; omitempty drops `data` when it is nil (messages with no payload).
type outgoing struct {
	Type string `json:"type"`
	Data any    `json:"data,omitempty"`
}

// encode turns a message into the JSON bytes put on a client's send channel.
//
// json.Marshal only fails for values JSON cannot represent (channels, functions, NaN floats).
// Every payload here is a plain struct of strings, numbers, bools and slices, so a failure means
// a programming mistake, not bad input. Panicking makes that mistake loud in tests instead of
// silently sending nothing. The tests in messages_test.go encode every payload type.
func encode(msgType string, data any) []byte {
	b, err := json.Marshal(outgoing{Type: msgType, Data: data})
	if err != nil {
		panic(fmt.Sprintf("encode %s: %v", msgType, err))
	}
	return b
}

// encodeError builds an `error` message.
func encodeError(code, message string) []byte {
	return encode(typeError, errorData{Code: code, Message: message})
}

// ---- Client → server payloads -------------------------------------------------------------

type hostAuthData struct {
	Token     string `json:"token"`
	SessionID string `json:"session_id"`
}

type playerJoinData struct {
	RoomCode    string `json:"room_code"`
	DisplayName string `json:"display_name"`
}

type playerRejoinData struct {
	RoomCode  string `json:"room_code"`
	PrivateID string `json:"private_id"`
}

// playerAnswerData uses pointers so a missing field can be told apart from 0: option 0 is a
// valid answer, so "selected_index absent" must not silently become "picked the first option".
type playerAnswerData struct {
	Position      *int `json:"position"`
	SelectedIndex *int `json:"selected_index"`
}

// ---- Server → client payloads -------------------------------------------------------------

// joinedData is the only payload that ever contains private_id, and it is sent only to the
// player who just joined (docs/identity.md → Rules).
type joinedData struct {
	PrivateID   string `json:"private_id"`
	PublicID    string `json:"public_id"`
	DisplayName string `json:"display_name"`
}

// playerJoinedData is sent to the host when a participant joins.
type playerJoinedData struct {
	PublicID    string `json:"public_id"`
	DisplayName string `json:"display_name"`
}

// playerRefData is sent to the host for player:left and player:returned.
type playerRefData struct {
	PublicID string `json:"public_id"`
}

type hostStatusData struct {
	Connected bool `json:"connected"`
}

// previewData is the host's view of the next question, including the correct answer.
type previewData struct {
	Position         int      `json:"position"`
	Total            int      `json:"total"`
	Text             string   `json:"text"`
	Options          []string `json:"options"`
	CorrectIndex     int      `json:"correct_index"`
	TimeLimitSeconds int      `json:"time_limit_seconds"`
}

// getReadyData is the players' view of the same moment: position only, no question text.
type getReadyData struct {
	Position int `json:"position"`
	Total    int `json:"total"`
}

// openData is question:open. CorrectIndex is set only in the host's copy; players' copy leaves
// it nil, and omitempty then leaves the field out of the JSON entirely.
type openData struct {
	Position     int      `json:"position"`
	Total        int      `json:"total"`
	Text         string   `json:"text"`
	Options      []string `json:"options"`
	CorrectIndex *int     `json:"correct_index,omitempty"`
	RemainingMs  int64    `json:"remaining_ms"`
}

type answerAcceptedData struct {
	Position int `json:"position"`
}

type answerCountsData struct {
	Position int   `json:"position"`
	Counts   []int `json:"counts"`
}

// revealData is identical for everyone, so the hub encodes it once (docs/concurrency.md →
// Passing data between goroutines).
type revealData struct {
	Position     int                `json:"position"`
	CorrectIndex int                `json:"correct_index"`
	Counts       []int              `json:"counts"`
	Leaderboard  []LeaderboardEntry `json:"leaderboard"`
}

// resultData is one player's own outcome. SelectedIndex is nil for a player who did not answer;
// it has no omitempty, so it is sent as null.
type resultData struct {
	Position      int  `json:"position"`
	SelectedIndex *int `json:"selected_index"`
	IsCorrect     bool `json:"is_correct"`
	PointsGained  int  `json:"points_gained"`
	Score         int  `json:"score"`
	Rank          int  `json:"rank"`
}

type endedData struct {
	Leaderboard []LeaderboardEntry `json:"leaderboard"`
}

type errorData struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// ---- session:snapshot ---------------------------------------------------------------------
// Fields not relevant to the current phase are left nil/zero and omitted (omitempty).
// Pointers are used where 0 is a real value that must still be sent (correct_index 0,
// remaining_ms 0, answered_index 0).

type snapshotSession struct {
	ID        string `json:"id,omitempty"` // host only
	RoomCode  string `json:"room_code"`
	QuizTitle string `json:"quiz_title"`
}

type snapshotQuestion struct {
	Position         int      `json:"position"`
	Text             string   `json:"text,omitempty"`
	Options          []string `json:"options,omitempty"`
	CorrectIndex     *int     `json:"correct_index,omitempty"`      // host only
	TimeLimitSeconds int      `json:"time_limit_seconds,omitempty"` // host only
	RemainingMs      *int64   `json:"remaining_ms,omitempty"`       // open only
}

type snapshotPlayer struct {
	PublicID    string `json:"public_id"`
	DisplayName string `json:"display_name"`
	Connected   bool   `json:"connected"`
}

type snapshotYou struct {
	PublicID    string `json:"public_id"`
	DisplayName string `json:"display_name"`
	Score       int    `json:"score"`
}

type hostSnapshot struct {
	Role        string             `json:"role"` // always "host"
	Session     snapshotSession    `json:"session"`
	Phase       string             `json:"phase"`
	Total       int                `json:"total"`
	Players     []snapshotPlayer   `json:"players"` // always sent; must be non-nil so it encodes as []
	Question    *snapshotQuestion  `json:"question,omitempty"`
	Counts      []int              `json:"counts,omitempty"`
	Leaderboard []LeaderboardEntry `json:"leaderboard,omitempty"`
}

type playerSnapshot struct {
	Role          string             `json:"role"` // always "player"
	You           snapshotYou        `json:"you"`
	Session       snapshotSession    `json:"session"`
	Phase         string             `json:"phase"`
	Total         int                `json:"total"`
	HostConnected bool               `json:"host_connected"`
	Question      *snapshotQuestion  `json:"question,omitempty"`
	AnsweredIndex *int               `json:"answered_index,omitempty"` // open: omitted until answered
	CorrectIndex  *int               `json:"correct_index,omitempty"`  // reveal only
	Counts        []int              `json:"counts,omitempty"`         // reveal only
	Result        *resultData        `json:"result,omitempty"`         // reveal only
	Leaderboard   []LeaderboardEntry `json:"leaderboard,omitempty"`
}
