package session

import (
	"crypto/rand"
	"fmt"
)

// roomCodeAlphabet is A–Z and 2–9 without the look-alikes I, O, 0 and 1 (docs/schema.md →
// sessions). It has exactly 32 characters, which matters below.
const roomCodeAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"

const roomCodeLength = 6

// newRoomCode returns a random 6-character room code, e.g. "K7QX2M".
//
// It uses crypto/rand (unpredictable) rather than math/rand, so codes of other sessions can't be
// guessed from one you've seen. Each random byte (0–255) is reduced with % 32; since 256 is a
// multiple of 32, every character is equally likely.
func newRoomCode() (string, error) {
	b := make([]byte, roomCodeLength)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("room code: %w", err)
	}
	for i := range b {
		b[i] = roomCodeAlphabet[int(b[i])%len(roomCodeAlphabet)]
	}
	return string(b), nil
}
