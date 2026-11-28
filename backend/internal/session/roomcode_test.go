package session

import (
	"regexp"
	"testing"
)

// The same rule as the CHECK constraint on sessions.room_code (docs/schema.md).
var roomCodePattern = regexp.MustCompile(`^[A-HJ-NP-Z2-9]{6}$`)

func TestNewRoomCodeMatchesSchema(t *testing.T) {
	seen := map[rune]bool{}
	for i := 0; i < 2000; i++ {
		code, err := newRoomCode()
		if err != nil {
			t.Fatal(err)
		}
		if !roomCodePattern.MatchString(code) {
			t.Fatalf("code %q does not match %s", code, roomCodePattern)
		}
		for _, c := range code {
			seen[c] = true
		}
	}
	// 12,000 random characters from 32: every character should have appeared.
	if len(seen) != len(roomCodeAlphabet) {
		t.Errorf("saw %d distinct characters, want %d", len(seen), len(roomCodeAlphabet))
	}
}

func TestRoomCodeAlphabet(t *testing.T) {
	if len(roomCodeAlphabet) != 32 {
		t.Fatalf("alphabet has %d characters; it must be 32 so %% stays unbiased", len(roomCodeAlphabet))
	}
	if !regexp.MustCompile(`^[A-HJ-NP-Z2-9]+$`).MatchString(roomCodeAlphabet) {
		t.Error("alphabet contains a character the schema rejects")
	}
}
