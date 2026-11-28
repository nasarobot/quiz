package session

import "sort"

// Scoring constants (docs/scoring.md). A correct answer earns MaxPoints when given instantly,
// falling linearly to MaxPoints − SpeedRange (500) at the very end of the time limit.
const (
	MaxPoints  = 1000
	SpeedRange = 500
)

// points returns what an answer is worth. elapsedMs is answered_at − started_at, both server
// times; limitMs is the question's time limit. Answers after the limit are rejected before this
// is called, so elapsedMs <= limitMs.
//
// Integer arithmetic only: Go's integer division rounds down, so the result is the same on every
// machine. Largest intermediate value is 500 × 120000 = 60,000,000, far below int64's limit.
func points(correct bool, elapsedMs, limitMs int64) int {
	if !correct {
		return 0
	}
	if elapsedMs < 0 {
		elapsedMs = 0 // can't happen with one server clock, but never pay more than MaxPoints
	}
	return int(MaxPoints - (SpeedRange*elapsedMs)/limitMs)
}

// scoreEntry is one participant's current total, the input to rank.
type scoreEntry struct {
	PublicID    string
	DisplayName string
	Score       int
}

// rank sorts participants by score, highest first, and gives each a rank. Tied scores share a
// rank and the next rank is skipped (standard competition ranking: 1, 2, 2, 4). There is no
// secondary ordering within a tie (docs/scoring.md → Ranking).
//
// The input slice is not modified; a new slice is returned.
func rank(entries []scoreEntry) []LeaderboardEntry {
	board := make([]LeaderboardEntry, len(entries))
	for i, e := range entries {
		board[i] = LeaderboardEntry{PublicID: e.PublicID, DisplayName: e.DisplayName, Score: e.Score}
	}

	sort.Slice(board, func(i, j int) bool { return board[i].Score > board[j].Score })

	for i := range board {
		if i > 0 && board[i].Score == board[i-1].Score {
			board[i].Rank = board[i-1].Rank // tie: same rank as the one above
		} else {
			board[i].Rank = i + 1 // position in the list, so ranks after a tie are skipped
		}
	}
	return board
}

// topN returns the first n entries of a ranked leaderboard (all of it if shorter). It returns a
// sub-slice of board, not a copy, so callers must treat the result as read-only.
func topN(board []LeaderboardEntry, n int) []LeaderboardEntry {
	if len(board) <= n {
		return board
	}
	return board[:n]
}
