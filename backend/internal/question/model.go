// Package question holds the question model and its validation rules (docs/rest-api.md → Quiz
// input). It has no endpoints or database code of its own: internal/quiz saves questions as part
// of a whole quiz, and later the session code copies them.
package question

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

// Limits from docs/rest-api.md → Quiz input. The database has the same checks (docs/schema.md),
// so these exist to return friendly 422 errors instead of a constraint failure.
const (
	MaxTextChars     = 500
	MinOptions       = 2
	MaxOptions       = 4
	MaxOptionChars   = 200
	MinTimeLimit     = 5
	MaxTimeLimit     = 120
	DefaultTimeLimit = 20
)

// Question is a stored question, as returned inside a quiz object.
type Question struct {
	ID               string   `json:"id"`
	Position         int      `json:"position"`
	Text             string   `json:"text"`
	Options          []string `json:"options"`
	CorrectIndex     int      `json:"correct_index"`
	TimeLimitSeconds int      `json:"time_limit_seconds"`
}

// Input is one question in a quiz save request. It has no ID or position: positions come from
// the order of the array, and question IDs are regenerated on every save.
type Input struct {
	Text         string   `json:"text"`
	Options      []string `json:"options"`
	CorrectIndex int      `json:"correct_index"`

	// A pointer so "omitted" (nil) can be told apart from an explicit 0. Omitted means
	// DefaultTimeLimit; 0 is out of range and rejected.
	TimeLimitSeconds *int `json:"time_limit_seconds"`
}

// Normalize trims the text and every option, and fills in the default time limit. Call it before
// Validate. The pointer receiver (*Input) lets the method change the caller's value; with a plain
// Input receiver it would only change a copy.
func (in *Input) Normalize() {
	in.Text = strings.TrimSpace(in.Text)
	for i, opt := range in.Options {
		in.Options[i] = strings.TrimSpace(opt)
	}
	if in.TimeLimitSeconds == nil {
		limit := DefaultTimeLimit
		in.TimeLimitSeconds = &limit
	}
}

// Validate adds an entry to fields for every rule the (normalized) input breaks. prefix is the
// question's place in the request, e.g. "questions[2]", so keys come out as
// "questions[2].options" (docs/rest-api.md → field error keys).
//
// It adds to a map the caller owns instead of returning its own, so the quiz can collect the
// errors of its title and all its questions into one response.
func (in *Input) Validate(prefix string, fields map[string]string) {
	key := func(field string) string { return prefix + "." + field }

	if n := utf8.RuneCountInString(in.Text); n < 1 || n > MaxTextChars {
		fields[key("text")] = fmt.Sprintf("must be 1 to %d characters", MaxTextChars)
	}

	optionsOK := len(in.Options) >= MinOptions && len(in.Options) <= MaxOptions
	if !optionsOK {
		fields[key("options")] = fmt.Sprintf("must have %d to %d items", MinOptions, MaxOptions)
	}
	for i, opt := range in.Options {
		if n := utf8.RuneCountInString(opt); n < 1 || n > MaxOptionChars {
			fields[key(fmt.Sprintf("options[%d]", i))] = fmt.Sprintf("must be 1 to %d characters", MaxOptionChars)
		}
	}

	// Only meaningful when the option count is valid; otherwise the options error says enough.
	if optionsOK && (in.CorrectIndex < 0 || in.CorrectIndex >= len(in.Options)) {
		fields[key("correct_index")] = fmt.Sprintf("must be 0 to %d", len(in.Options)-1)
	}

	if in.TimeLimitSeconds == nil {
		fields[key("time_limit_seconds")] = "required" // Normalize was not called
	} else if t := *in.TimeLimitSeconds; t < MinTimeLimit || t > MaxTimeLimit {
		fields[key("time_limit_seconds")] = fmt.Sprintf("must be %d to %d seconds", MinTimeLimit, MaxTimeLimit)
	}
}
