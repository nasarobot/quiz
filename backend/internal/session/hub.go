package session

import "quiz/internal/question"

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

// Hub runs one live session in its own goroutine (docs/concurrency.md). Its channels, state and
// event loop are added in the next step; for now the registry only needs the type to exist.
type Hub struct {
	session liveSession
}
