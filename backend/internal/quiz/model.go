package quiz

import (
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"quiz/internal/question"
	"quiz/internal/validate"
)

// Limits from docs/rest-api.md → Quiz input.
const (
	maxTitleChars = 200
	maxQuestions  = 100
)

// Quiz is the full quiz object returned by GET, POST and PUT.
type Quiz struct {
	ID        string              `json:"id"`
	Title     string              `json:"title"`
	Questions []question.Question `json:"questions"`
	CreatedAt time.Time           `json:"created_at"`
	UpdatedAt time.Time           `json:"updated_at"`
}

// Summary is one row of GET /api/quizzes.
type Summary struct {
	ID            string `json:"id"`
	Title         string `json:"title"`
	QuestionCount int    `json:"question_count"`
	SessionCount  int    `json:"session_count"`

	// A pointer so a quiz that was never played encodes as null instead of 0001-01-01.
	LastPlayedAt *time.Time `json:"last_played_at"`
	UpdatedAt    time.Time  `json:"updated_at"`
}

// Input is the body of POST and PUT: the whole quiz, saved at once.
type Input struct {
	Title     string           `json:"title"`
	Questions []question.Input `json:"questions"`
}

// normalize trims the title and normalizes every question (see question.Input.Normalize).
func (in *Input) normalize() {
	in.Title = strings.TrimSpace(in.Title)
	// Index the slice instead of `for _, q := range`: q would be a copy, and Normalize would
	// change the copy, not the element in the slice.
	for i := range in.Questions {
		in.Questions[i].Normalize()
	}
}

// check returns every problem with the (normalized) input; empty means valid.
func (in *Input) check() validate.Errors {
	fields := validate.Errors{}

	if n := utf8.RuneCountInString(in.Title); n < 1 || n > maxTitleChars {
		fields["title"] = fmt.Sprintf("must be 1 to %d characters", maxTitleChars)
	}

	// An empty list is fine while drafting; a session can't be started from it (checked there).
	if len(in.Questions) > maxQuestions {
		fields["questions"] = fmt.Sprintf("must have at most %d items", maxQuestions)
		return fields // don't list errors for 100+ questions on top of that
	}
	for i := range in.Questions {
		in.Questions[i].Validate(fmt.Sprintf("questions[%d]", i), fields)
	}
	return fields
}
