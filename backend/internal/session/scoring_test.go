package session

import (
	"testing"
)

func TestPoints(t *testing.T) {
	const limit = 20_000 // 20 s, the table in docs/scoring.md
	tests := []struct {
		name    string
		correct bool
		elapsed int64
		want    int
	}{
		{"instant", true, 0, 1000},
		{"5 s", true, 5_000, 875},
		{"10 s", true, 10_000, 750},
		{"15 s", true, 15_000, 625},
		{"at the limit", true, 20_000, 500},
		{"rounds down", true, 1, 1000},    // 500×1/20000 = 0.025 → 0
		{"rounds down 2", true, 39, 1000}, // 500×39/20000 = 0.975 → 0
		{"rounds down 3", true, 41, 999},  // 500×41/20000 = 1.025 → 1
		{"negative elapsed is clamped", true, -50, 1000},
		{"wrong answer", false, 0, 0},
		{"wrong answer late", false, 20_000, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := points(tt.correct, tt.elapsed, limit); got != tt.want {
				t.Errorf("points(%v, %d, %d) = %d, want %d", tt.correct, tt.elapsed, limit, got, tt.want)
			}
		})
	}
}

func TestPointsLongestLimit(t *testing.T) {
	// 120 s limit, answered at the last moment: the largest intermediate value.
	if got := points(true, 120_000, 120_000); got != 500 {
		t.Errorf("got %d, want 500", got)
	}
}

func TestRank(t *testing.T) {
	entries := []scoreEntry{
		{PublicID: "d", DisplayName: "Dee", Score: 500},
		{PublicID: "a", DisplayName: "Ann", Score: 1900},
		{PublicID: "b", DisplayName: "Bo", Score: 1500},
		{PublicID: "c", DisplayName: "Cy", Score: 1500},
		{PublicID: "e", DisplayName: "Eve", Score: 0},
		{PublicID: "f", DisplayName: "Fay", Score: 0},
	}
	board := rank(entries)

	// Ties may come in either order, so check score → rank rather than exact positions.
	wantRank := map[int]int{1900: 1, 1500: 2, 500: 4, 0: 5}
	if len(board) != len(entries) {
		t.Fatalf("len = %d, want %d", len(board), len(entries))
	}
	for i, e := range board {
		if e.Rank != wantRank[e.Score] {
			t.Errorf("%s (score %d) rank = %d, want %d", e.DisplayName, e.Score, e.Rank, wantRank[e.Score])
		}
		if i > 0 && board[i-1].Score < e.Score {
			t.Errorf("not sorted: %d before %d", board[i-1].Score, e.Score)
		}
	}

	// The input is left untouched.
	if entries[0].PublicID != "d" {
		t.Error("rank modified its input")
	}
}

func TestRankEdgeCases(t *testing.T) {
	if got := rank(nil); len(got) != 0 {
		t.Errorf("rank(nil) = %v, want empty", got)
	}

	allTied := rank([]scoreEntry{{PublicID: "a"}, {PublicID: "b"}, {PublicID: "c"}})
	for _, e := range allTied {
		if e.Rank != 1 {
			t.Errorf("all tied: %s rank = %d, want 1", e.PublicID, e.Rank)
		}
	}
}

func TestTopN(t *testing.T) {
	board := make([]LeaderboardEntry, 12)
	if got := topN(board, 10); len(got) != 10 {
		t.Errorf("len = %d, want 10", len(got))
	}
	if got := topN(board[:3], 10); len(got) != 3 {
		t.Errorf("short board: len = %d, want 3", len(got))
	}
}
