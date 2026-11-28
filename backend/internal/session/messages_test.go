package session

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestEncodeOmitsMissingData(t *testing.T) {
	if got := string(encode(typeSessionReplaced, nil)); got != `{"type":"session:replaced"}` {
		t.Errorf("got %s", got)
	}
}

func TestEncodeShapes(t *testing.T) {
	zero := 0
	tests := []struct {
		name string
		got  []byte
		want string
	}{
		{"joined",
			encode(typeSessionJoined, joinedData{PrivateID: "priv", PublicID: "pub", DisplayName: "Sam"}),
			`{"type":"session:joined","data":{"private_id":"priv","public_id":"pub","display_name":"Sam"}}`},
		{"error",
			encodeError(codeInvalidState, "Question is not open"),
			`{"type":"error","data":{"code":"invalid_state","message":"Question is not open"}}`},
		{"open for players has no correct_index",
			encode(typeQuestionOpen, openData{Position: 2, Total: 10, Text: "Q", Options: []string{"a", "b"}, RemainingMs: 20000}),
			`{"type":"question:open","data":{"position":2,"total":10,"text":"Q","options":["a","b"],"remaining_ms":20000}}`},
		{"open for host keeps correct_index 0",
			encode(typeQuestionOpen, openData{Position: 2, Total: 10, Text: "Q", Options: []string{"a", "b"}, CorrectIndex: &zero, RemainingMs: 20000}),
			`{"type":"question:open","data":{"position":2,"total":10,"text":"Q","options":["a","b"],"correct_index":0,"remaining_ms":20000}}`},
		{"result without an answer sends null",
			encode(typeQuestionResult, resultData{Position: 3, Score: 900, Rank: 2}),
			`{"type":"question:result","data":{"position":3,"selected_index":null,"is_correct":false,"points_gained":0,"score":900,"rank":2}}`},
		{"reveal",
			encode(typeQuestionReveal, revealData{Position: 1, CorrectIndex: 1, Counts: []int{0, 2},
				Leaderboard: []LeaderboardEntry{{PublicID: "p", DisplayName: "Sam", Score: 1000, Rank: 1}}}),
			`{"type":"question:reveal","data":{"position":1,"correct_index":1,"counts":[0,2],"leaderboard":[{"public_id":"p","display_name":"Sam","score":1000,"rank":1}]}}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if string(tt.got) != tt.want {
				t.Errorf("got  %s\nwant %s", tt.got, tt.want)
			}
		})
	}
}

func TestSnapshotsOmitIrrelevantFields(t *testing.T) {
	host := string(encode(typeSessionSnapshot, hostSnapshot{
		Role: "host", Session: snapshotSession{ID: "s", RoomCode: "K7QX2M", QuizTitle: "T"},
		Phase: phaseLobby, Total: 3, Players: []snapshotPlayer{},
	}))
	want := `{"type":"session:snapshot","data":{"role":"host","session":{"id":"s","room_code":"K7QX2M","quiz_title":"T"},"phase":"lobby","total":3,"players":[]}}`
	if host != want {
		t.Errorf("host lobby snapshot:\ngot  %s\nwant %s", host, want)
	}

	// A player's preview snapshot: question has only its position, and the session ID (host
	// only) is not sent.
	player := string(encode(typeSessionSnapshot, playerSnapshot{
		Role: "player", You: snapshotYou{PublicID: "p", DisplayName: "Sam"},
		Session: snapshotSession{RoomCode: "K7QX2M", QuizTitle: "T"},
		Phase:   phasePreview, Total: 3, HostConnected: true,
		Question: &snapshotQuestion{Position: 2},
	}))
	want = `{"type":"session:snapshot","data":{"role":"player","you":{"public_id":"p","display_name":"Sam","score":0},"session":{"room_code":"K7QX2M","quiz_title":"T"},"phase":"preview","total":3,"host_connected":true,"question":{"position":2}}}`
	if player != want {
		t.Errorf("player preview snapshot:\ngot  %s\nwant %s", player, want)
	}
}

// private_id must appear only in session:joined (docs/identity.md → Rules). No other payload
// type even has a field for it; this guards against one being added by mistake.
func TestOnlyJoinedCarriesPrivateID(t *testing.T) {
	payloads := map[string]any{
		"player:joined": playerJoinedData{}, "player:left": playerRefData{},
		"host:status": hostStatusData{}, "question:preview": previewData{},
		"question:get_ready": getReadyData{}, "question:open": openData{},
		"answer:accepted": answerAcceptedData{}, "answer:counts": answerCountsData{},
		"question:reveal": revealData{Leaderboard: []LeaderboardEntry{{}}},
		"question:result": resultData{}, "session:ended": endedData{Leaderboard: []LeaderboardEntry{{}}},
		"error": errorData{},
		"host snapshot": hostSnapshot{Players: []snapshotPlayer{{}}, Question: &snapshotQuestion{},
			Leaderboard: []LeaderboardEntry{{}}},
		"player snapshot": playerSnapshot{Question: &snapshotQuestion{}, Result: &resultData{},
			Leaderboard: []LeaderboardEntry{{}}},
	}
	for name, p := range payloads {
		if b := encode("x", p); strings.Contains(string(b), "private_id") {
			t.Errorf("%s contains private_id: %s", name, b)
		}
	}
}

func TestDecodeAnswerTellsMissingFromZero(t *testing.T) {
	var a playerAnswerData
	if err := json.Unmarshal([]byte(`{"position":1}`), &a); err != nil {
		t.Fatal(err)
	}
	if a.SelectedIndex != nil {
		t.Errorf("missing selected_index decoded as %d, want nil", *a.SelectedIndex)
	}

	if err := json.Unmarshal([]byte(`{"position":1,"selected_index":0}`), &a); err != nil {
		t.Fatal(err)
	}
	if a.SelectedIndex == nil || *a.SelectedIndex != 0 {
		t.Error("selected_index 0 should decode as a pointer to 0")
	}
}
