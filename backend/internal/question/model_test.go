package question

import (
	"strings"
	"testing"
)

func intPtr(n int) *int { return &n }

// valid returns a fresh valid input; each test case changes one thing.
func valid() Input {
	return Input{
		Text:             "Capital of Japan?",
		Options:          []string{"Osaka", "Tokyo", "Kyoto", "Nagoya"},
		CorrectIndex:     1,
		TimeLimitSeconds: intPtr(20),
	}
}

func TestNormalize(t *testing.T) {
	in := Input{Text: "  Capital?  ", Options: []string{" Tokyo ", "Osaka\n"}}
	in.Normalize()

	if in.Text != "Capital?" {
		t.Errorf("Text = %q", in.Text)
	}
	if in.Options[0] != "Tokyo" || in.Options[1] != "Osaka" {
		t.Errorf("Options = %q", in.Options)
	}
	if in.TimeLimitSeconds == nil || *in.TimeLimitSeconds != DefaultTimeLimit {
		t.Errorf("TimeLimitSeconds = %v, want default %d", in.TimeLimitSeconds, DefaultTimeLimit)
	}

	// An explicit value is kept, even an invalid one (Validate rejects it).
	in = Input{TimeLimitSeconds: intPtr(0)}
	in.Normalize()
	if *in.TimeLimitSeconds != 0 {
		t.Errorf("explicit 0 was replaced by %d", *in.TimeLimitSeconds)
	}
}

func TestValidate(t *testing.T) {
	tests := []struct {
		name   string
		change func(in *Input)
		want   []string // expected keys (without the "questions[3]." prefix); none means valid
	}{
		{"valid", func(in *Input) {}, nil},
		{"two options (true/false)", func(in *Input) { in.Options = []string{"True", "False"}; in.CorrectIndex = 0 }, nil},
		{"text at limit", func(in *Input) { in.Text = strings.Repeat("あ", MaxTextChars) }, nil},
		{"limits at bounds", func(in *Input) { in.TimeLimitSeconds = intPtr(MaxTimeLimit) }, nil},
		{"empty text", func(in *Input) { in.Text = "" }, []string{"text"}},
		{"text too long", func(in *Input) { in.Text = strings.Repeat("x", MaxTextChars+1) }, []string{"text"}},
		{"one option", func(in *Input) { in.Options = []string{"Tokyo"}; in.CorrectIndex = 0 }, []string{"options"}},
		{"five options", func(in *Input) { in.Options = []string{"a", "b", "c", "d", "e"} }, []string{"options"}},
		{"no options", func(in *Input) { in.Options = nil }, []string{"options"}},
		{"empty option", func(in *Input) { in.Options[2] = "" }, []string{"options[2]"}},
		{"option too long", func(in *Input) { in.Options[0] = strings.Repeat("x", MaxOptionChars+1) }, []string{"options[0]"}},
		{"correct index too high", func(in *Input) { in.CorrectIndex = 4 }, []string{"correct_index"}},
		{"correct index negative", func(in *Input) { in.CorrectIndex = -1 }, []string{"correct_index"}},
		{"time limit too short", func(in *Input) { in.TimeLimitSeconds = intPtr(MinTimeLimit - 1) }, []string{"time_limit_seconds"}},
		{"time limit too long", func(in *Input) { in.TimeLimitSeconds = intPtr(MaxTimeLimit + 1) }, []string{"time_limit_seconds"}},
		{"time limit missing", func(in *Input) { in.TimeLimitSeconds = nil }, []string{"time_limit_seconds"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			in := valid()
			tt.change(&in)
			fields := map[string]string{}
			in.Validate("questions[3]", fields)

			if len(fields) != len(tt.want) {
				t.Fatalf("got %v, want errors for %v", fields, tt.want)
			}
			for _, k := range tt.want {
				if _, ok := fields["questions[3]."+k]; !ok {
					t.Errorf("missing key questions[3].%s in %v", k, fields)
				}
			}
		})
	}
}
