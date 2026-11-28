// Package session holds quiz sessions: the REST endpoints for creating them, listing them and
// reviewing results (this phase), and later the live hub that runs them over WebSocket.
package session

import (
	"time"

	"quiz/internal/question"
)

// Session statuses (docs/states.md).
const (
	StatusWaiting = "waiting"
	StatusActive  = "active"
	StatusEnded   = "ended"
)

// Session question statuses (docs/states.md).
const (
	QuestionPending     = "pending"
	QuestionActive      = "active"
	QuestionCompleted   = "completed"
	QuestionInvalidated = "invalidated"
)

// Created is the response to creating a session.
type Created struct {
	ID       string `json:"id"`
	RoomCode string `json:"room_code"`
	Status   string `json:"status"`
}

// Summary is one row of GET /api/sessions. The *time.Time fields are null until the session
// starts / ends.
type Summary struct {
	ID               string     `json:"id"`
	QuizTitle        string     `json:"quiz_title"`
	RoomCode         string     `json:"room_code"`
	Status           string     `json:"status"`
	ParticipantCount int        `json:"participant_count"`
	CreatedAt        time.Time  `json:"created_at"`
	StartedAt        *time.Time `json:"started_at"`
	EndedAt          *time.Time `json:"ended_at"`
}

// Detail is GET /api/sessions/{id}: the session, its questions with answer counts, and the
// full leaderboard.
type Detail struct {
	ID          string             `json:"id"`
	QuizID      *string            `json:"quiz_id"` // null once the quiz is deleted
	QuizTitle   string             `json:"quiz_title"`
	RoomCode    string             `json:"room_code"`
	Status      string             `json:"status"`
	CreatedAt   time.Time          `json:"created_at"`
	StartedAt   *time.Time         `json:"started_at"`
	EndedAt     *time.Time         `json:"ended_at"`
	Questions   []Question         `json:"questions"`
	Leaderboard []LeaderboardEntry `json:"leaderboard"`
}

// Question is a session's copy of a question, plus its status and answer counts.
//
// question.Question is embedded (a field with a type but no name). Its fields are promoted, so
// q.Text works directly, and encoding/json writes them at the same level as Status, giving one
// flat JSON object instead of a nested one.
type Question struct {
	question.Question
	Status       string `json:"status"`
	AnswerCount  int    `json:"answer_count"`
	CorrectCount int    `json:"correct_count"`
}

// LeaderboardEntry is one participant's result. It has public_id only: private_id must never
// appear in any response other than the join reply (docs/identity.md).
type LeaderboardEntry struct {
	PublicID    string `json:"public_id"`
	DisplayName string `json:"display_name"`
	Score       int    `json:"score"`
	Rank        int    `json:"rank"`
}
