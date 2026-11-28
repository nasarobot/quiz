package quiz

import (
	"strings"
	"testing"

	"quiz/internal/question"
)

func goodQuestion() question.Input {
	return question.Input{Text: "Capital of Japan?", Options: []string{"Osaka", "Tokyo"}, CorrectIndex: 1}
}

func TestNormalizeTrimsAndNormalizesQuestions(t *testing.T) {
	in := Input{Title: "  World Capitals ", Questions: []question.Input{
		{Text: " Q1 ", Options: []string{" a ", "b"}},
	}}
	in.normalize()

	if in.Title != "World Capitals" {
		t.Errorf("Title = %q", in.Title)
	}
	q := in.Questions[0]
	if q.Text != "Q1" || q.Options[0] != "a" {
		t.Errorf("question was not normalized in place: %+v", q)
	}
	if q.TimeLimitSeconds == nil || *q.TimeLimitSeconds != question.DefaultTimeLimit {
		t.Errorf("default time limit not applied: %v", q.TimeLimitSeconds)
	}
}

func TestCheck(t *testing.T) {
	many := make([]question.Input, maxQuestions+1)
	for i := range many {
		many[i] = goodQuestion()
	}
	exactlyMax := many[:maxQuestions]

	bad := goodQuestion()
	bad.Options = []string{"only one"}

	tests := []struct {
		name string
		in   Input
		want []string // expected error keys; none means valid
	}{
		{"valid", Input{Title: "Capitals", Questions: []question.Input{goodQuestion()}}, nil},
		{"no questions (draft)", Input{Title: "Draft"}, nil},
		{"100 questions", Input{Title: "Big", Questions: exactlyMax}, nil},
		{"empty title", Input{Title: ""}, []string{"title"}},
		{"title too long", Input{Title: strings.Repeat("x", maxTitleChars+1)}, []string{"title"}},
		{"101 questions", Input{Title: "Too big", Questions: many}, []string{"questions"}},
		{
			"errors from several places",
			Input{Title: "", Questions: []question.Input{goodQuestion(), bad}},
			[]string{"title", "questions[1].options"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Copy the questions so normalize (which changes elements in place) doesn't touch
			// the slices shared between cases.
			tt.in.Questions = append([]question.Input(nil), tt.in.Questions...)
			tt.in.normalize()
			got := tt.in.check()

			if len(got) != len(tt.want) {
				t.Fatalf("got %v, want errors for %v", got, tt.want)
			}
			for _, k := range tt.want {
				if _, ok := got[k]; !ok {
					t.Errorf("missing key %q in %v", k, got)
				}
			}
		})
	}
}
