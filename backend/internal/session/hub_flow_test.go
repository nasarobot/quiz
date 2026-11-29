package session

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"quiz/internal/dbwriter"
	"quiz/internal/question"
)

// testTiming makes a question "second" 20 ms, so a 20 s question lasts 400 ms. The host timeout
// is long enough never to fire unless a test shortens it.
var testTiming = hubTiming{
	second:         20 * time.Millisecond,
	hostTimeout:    time.Hour,
	countsInterval: 10 * time.Millisecond,
}

// fakeDeps records what the hub asks of the rest of the server, each on its own channel, so the
// test goroutine can wait for it without sharing any variables with the hub goroutine.
type fakeDeps struct {
	calls   chan string // store calls, e.g. "publish q0"
	answers chan dbwriter.Answer
	removed chan *Hub
}

func newFakeDeps() *fakeDeps {
	return &fakeDeps{
		calls:   make(chan string, 100),
		answers: make(chan dbwriter.Answer, 100),
		removed: make(chan *Hub, 1),
	}
}

func (f *fakeDeps) deps() hubDeps {
	return hubDeps{
		store:        fakeStore{calls: f.calls},
		submitAnswer: func(a dbwriter.Answer) { f.answers <- a },
		remove:       func(_ string, h *Hub) { f.removed <- h },
	}
}

// expectCall waits for the next store call and checks it.
func (f *fakeDeps) expectCall(t *testing.T, want string) {
	t.Helper()
	if got := wait(t, f.calls, "store call "+want); got != want {
		t.Fatalf("store call = %q, want %q", got, want)
	}
}

type fakeStore struct{ calls chan string }

func (s fakeStore) startSession(_ context.Context, id string, _ time.Time) error {
	s.calls <- "start " + id
	return nil
}
func (s fakeStore) publishQuestion(_ context.Context, id string, _ time.Time) error {
	s.calls <- "publish " + id
	return nil
}
func (s fakeStore) completeQuestion(_ context.Context, id string, _ time.Time, scores []scoreEntry) error {
	parts := make([]string, len(scores))
	for i, e := range scores {
		parts[i] = fmt.Sprintf("%s=%d", e.PublicID, e.Score)
	}
	s.calls <- "complete " + id + " " + strings.Join(parts, ",")
	return nil
}
func (s fakeStore) invalidateQuestion(_ context.Context, id string) error {
	s.calls <- "invalidate " + id
	return nil
}
func (s fakeStore) endSession(_ context.Context, id string, _ time.Time) error {
	s.calls <- "end " + id
	return nil
}

// testQuestions returns n questions with IDs q0, q1, …, three options each, option 1 correct,
// and a 20 "second" limit.
func testQuestions(n int) []question.Question {
	qs := make([]question.Question, n)
	for i := range qs {
		qs[i] = question.Question{
			ID: fmt.Sprintf("q%d", i), Position: i, Text: fmt.Sprintf("Question %d", i),
			Options: []string{"a", "b", "c"}, CorrectIndex: 1, TimeLimitSeconds: 20,
		}
	}
	return qs
}

func startFlowHub(t *testing.T, qs []question.Question, timing hubTiming) (*Hub, *fakeDeps) {
	t.Helper()
	fake := newFakeDeps()
	h := newHub(liveSession{
		ID: "s1", RoomCode: "K7QX2M", QuizTitle: "World Capitals", HostUserID: "u1", Questions: qs,
	}, fake.deps(), timing)
	ctx, cancel := context.WithCancel(context.Background())
	go h.run(ctx)
	t.Cleanup(func() {
		cancel()
		<-h.done
	})
	return h, fake
}

// send delivers a message to the hub as readPump would.
func send(h *Hub, c *client, msgType, data string) {
	msg := inboundMessage{client: c, msgType: msgType, receivedAt: time.Now()}
	if data != "" {
		msg.data = []byte(data)
	}
	h.inbound <- msg
}

// expectSkippingCounts is expect, but ignores answer:counts messages, which the host receives
// whenever the counts ticker finds new answers.
func expectSkippingCounts(t *testing.T, c *client, msgType string, out any) {
	t.Helper()
	for {
		env := recv(t, c)
		if env.Type == typeAnswerCounts && msgType != typeAnswerCounts {
			continue
		}
		if env.Type != msgType {
			t.Fatalf("got %s %s, want %s", env.Type, env.Data, msgType)
		}
		if out != nil {
			if err := json.Unmarshal(env.Data, out); err != nil {
				t.Fatalf("decode %s: %v", msgType, err)
			}
		}
		return
	}
}

// flowSetup: a hub with two questions, the host, and players Ann and Bo, all past the lobby
// messages.
func flowSetup(t *testing.T) (h *Hub, fake *fakeDeps, host, ann, bo *client) {
	t.Helper()
	h, fake = startFlowHub(t, testQuestions(2), testTiming)
	host, _ = connectHost(t, h)
	ann, _ = joinPlayer(t, h, "Ann")
	bo, _ = joinPlayer(t, h, "Bo")
	expect(t, host, typePlayerJoined, nil)
	expect(t, host, typePlayerJoined, nil)
	return
}

func startAndPublish(t *testing.T, h *Hub, fake *fakeDeps, host *client, players ...*client) {
	t.Helper()
	send(h, host, typeHostStart, "")
	expect(t, host, typeQuestionPreview, nil)
	for _, p := range players {
		expect(t, p, typeQuestionReady, nil)
	}
	fake.expectCall(t, "start s1")

	send(h, host, typeHostPublish, "")
	expect(t, host, typeQuestionOpen, nil)
	for _, p := range players {
		expect(t, p, typeQuestionOpen, nil)
	}
	fake.expectCall(t, "publish q0")
}

func TestQuestionFlow(t *testing.T) {
	h, fake, host, ann, bo := flowSetup(t)

	// Start: the host previews question 0 with its answer; players only learn one is coming.
	send(h, host, typeHostStart, "")
	var preview previewData
	expect(t, host, typeQuestionPreview, &preview)
	if preview.Position != 0 || preview.Total != 2 || preview.CorrectIndex != 1 || preview.Text != "Question 0" {
		t.Errorf("preview = %+v", preview)
	}
	var ready getReadyData
	expect(t, ann, typeQuestionReady, &ready)
	if ready != (getReadyData{Position: 0, Total: 2}) {
		t.Errorf("get_ready = %+v", ready)
	}
	expect(t, bo, typeQuestionReady, nil)
	fake.expectCall(t, "start s1")

	// Publish: players get the question without the answer, the host with it.
	send(h, host, typeHostPublish, "")
	var hostOpen, playerOpen openData
	expect(t, host, typeQuestionOpen, &hostOpen)
	expect(t, ann, typeQuestionOpen, &playerOpen)
	expect(t, bo, typeQuestionOpen, nil)
	if hostOpen.CorrectIndex == nil || *hostOpen.CorrectIndex != 1 {
		t.Errorf("host open = %+v, want correct_index 1", hostOpen)
	}
	if playerOpen.CorrectIndex != nil || playerOpen.RemainingMs != 400 {
		t.Errorf("player open = %+v, want no correct_index and remaining_ms 400", playerOpen)
	}
	fake.expectCall(t, "publish q0")

	// Answers: Ann right, Bo wrong.
	send(h, ann, typePlayerAnswer, `{"position":0,"selected_index":1}`)
	send(h, bo, typePlayerAnswer, `{"position":0,"selected_index":2}`)
	expect(t, ann, typeAnswerAccepted, nil)
	expect(t, bo, typeAnswerAccepted, nil)

	annAnswer := wait(t, fake.answers, "Ann's answer")
	boAnswer := wait(t, fake.answers, "Bo's answer")
	if annAnswer.ParticipantID != "pub-Ann" || annAnswer.SessionQuestionID != "q0" || !annAnswer.IsCorrect ||
		annAnswer.Points <= 500 || annAnswer.Points > 1000 {
		t.Errorf("Ann's answer = %+v", annAnswer)
	}
	if boAnswer.IsCorrect || boAnswer.Points != 0 || boAnswer.SelectedIndex != 2 {
		t.Errorf("Bo's answer = %+v", boAnswer)
	}

	var counts answerCountsData
	expect(t, host, typeAnswerCounts, &counts)
	for counts.Counts[1]+counts.Counts[2] < 2 { // the ticker may have caught only the first answer
		expect(t, host, typeAnswerCounts, &counts)
	}
	if fmt.Sprint(counts.Counts) != "[0 1 1]" {
		t.Errorf("counts = %v, want [0 1 1]", counts.Counts)
	}

	// Timer expires: reveal for everyone, then each player's own result.
	var reveal revealData
	expectSkippingCounts(t, host, typeQuestionReveal, &reveal)
	if reveal.CorrectIndex != 1 || fmt.Sprint(reveal.Counts) != "[0 1 1]" || len(reveal.Leaderboard) != 2 ||
		reveal.Leaderboard[0].PublicID != "pub-Ann" || reveal.Leaderboard[0].Rank != 1 || reveal.Leaderboard[1].Rank != 2 {
		t.Errorf("reveal = %+v", reveal)
	}
	expect(t, ann, typeQuestionReveal, nil)
	var annResult, boResult resultData
	expect(t, ann, typeQuestionResult, &annResult)
	expect(t, bo, typeQuestionReveal, nil)
	expect(t, bo, typeQuestionResult, &boResult)
	if !annResult.IsCorrect || annResult.PointsGained != annAnswer.Points || annResult.Score != annAnswer.Points || annResult.Rank != 1 {
		t.Errorf("Ann's result = %+v", annResult)
	}
	if boResult.IsCorrect || boResult.SelectedIndex == nil || *boResult.SelectedIndex != 2 || boResult.Score != 0 || boResult.Rank != 2 {
		t.Errorf("Bo's result = %+v", boResult)
	}
	fake.expectCall(t, fmt.Sprintf("complete q0 pub-Ann=%d,pub-Bo=0", annAnswer.Points))

	// Next: the second question's preview.
	send(h, host, typeHostNext, "")
	expect(t, host, typeQuestionPreview, &preview)
	if preview.Position != 1 {
		t.Errorf("next preview position = %d, want 1", preview.Position)
	}
	expect(t, ann, typeQuestionReady, nil)
	expect(t, bo, typeQuestionReady, nil)

	// End: everyone gets the full leaderboard, then the connections close.
	send(h, host, typeHostEnd, "")
	var ended endedData
	expect(t, host, typeSessionEnded, &ended)
	if len(ended.Leaderboard) != 2 || ended.Leaderboard[0].Score != annAnswer.Points {
		t.Errorf("ended = %+v", ended)
	}
	for _, c := range []*client{host, ann, bo} {
		if c != host {
			expect(t, c, typeSessionEnded, nil)
		}
		expectClosed(t, c)
	}
	fake.expectCall(t, "end s1")
	if wait(t, fake.removed, "registry remove") != h {
		t.Error("hub removed itself under the wrong pointer")
	}
	<-h.done
	if h.Register(registration{kind: regJoin, client: testClient()}) {
		t.Error("Register should fail once the session has ended")
	}
}

func TestAnswerRules(t *testing.T) {
	h, fake, host, ann, bo := flowSetup(t)

	// Before any question is open.
	send(h, ann, typePlayerAnswer, `{"position":0,"selected_index":1}`)
	expectError(t, ann, codeInvalidState)

	startAndPublish(t, h, fake, host, ann, bo)

	cases := []struct {
		name string
		data string
		code string
	}{
		{"wrong position", `{"position":1,"selected_index":1}`, codeAnswerRejected},
		{"no such option", `{"position":0,"selected_index":3}`, codeAnswerRejected},
		{"negative option", `{"position":0,"selected_index":-1}`, codeAnswerRejected},
		{"missing selected_index", `{"position":0}`, codeBadMessage},
		{"not an object", `[1,2]`, codeBadMessage},
	}
	for _, tc := range cases {
		send(h, ann, typePlayerAnswer, tc.data)
		if e := expectError(t, ann, tc.code); e.Code != tc.code {
			t.Errorf("case %q", tc.name)
		}
	}

	// Too late: received after the time limit.
	h.inbound <- inboundMessage{client: bo, msgType: typePlayerAnswer,
		data: []byte(`{"position":0,"selected_index":1}`), receivedAt: time.Now().Add(time.Hour)}
	expectError(t, bo, codeAnswerRejected)

	// The first valid answer counts; a second one is rejected.
	send(h, ann, typePlayerAnswer, `{"position":0,"selected_index":1}`)
	expect(t, ann, typeAnswerAccepted, nil)
	send(h, ann, typePlayerAnswer, `{"position":0,"selected_index":0}`)
	expectError(t, ann, codeAnswerRejected)

	// Wrong sender for the message type.
	send(h, host, typePlayerAnswer, `{"position":0,"selected_index":1}`)
	expectSkippingCounts(t, host, typeError, nil)
	send(h, ann, typeHostNext, "")
	expectError(t, ann, codeBadMessage)

	if a := wait(t, fake.answers, "accepted answer"); a.SelectedIndex != 1 {
		t.Errorf("answer = %+v", a)
	}
	select {
	case a := <-fake.answers:
		t.Errorf("only one answer should reach the DB writer, also got %+v", a)
	default:
	}
}

func expectError(t *testing.T, c *client, code string) errorData {
	t.Helper()
	var e errorData
	expect(t, c, typeError, &e)
	if e.Code != code {
		t.Errorf("error = %+v, want code %s", e, code)
	}
	return e
}

func TestCommandsInWrongPhase(t *testing.T) {
	h, _, host, _, _ := flowSetup(t)

	for _, cmd := range []string{typeHostPublish, typeHostInvalidate, typeHostNext} {
		send(h, host, cmd, "")
		expectError(t, host, codeInvalidState)
	}
	send(h, host, "host:dance", "")
	expectError(t, host, codeBadMessage)
}

func TestInvalidateSkipsToNextThenEnds(t *testing.T) {
	h, fake, host, ann, _ := flowSetup(t)

	send(h, host, typeHostStart, "")
	expect(t, host, typeQuestionPreview, nil)
	expect(t, ann, typeQuestionReady, nil)
	fake.expectCall(t, "start s1")

	send(h, host, typeHostInvalidate, "")
	var preview previewData
	expect(t, host, typeQuestionPreview, &preview)
	if preview.Position != 1 {
		t.Errorf("after invalidate, preview position = %d, want 1", preview.Position)
	}
	fake.expectCall(t, "invalidate q0")

	// Invalidating the last question ends the session.
	send(h, host, typeHostInvalidate, "")
	fake.expectCall(t, "invalidate q1")
	expect(t, host, typeSessionEnded, nil)
	fake.expectCall(t, "end s1")
	wait(t, fake.removed, "registry remove")
}

func TestNextOnLastQuestionEnds(t *testing.T) {
	h, fake := startFlowHub(t, testQuestions(1), testTiming)
	host, _ := connectHost(t, h)

	send(h, host, typeHostStart, "")
	expect(t, host, typeQuestionPreview, nil)
	send(h, host, typeHostPublish, "")
	expect(t, host, typeQuestionOpen, nil)
	expect(t, host, typeQuestionReveal, nil) // nobody answers; the timer still ends the question

	send(h, host, typeHostNext, "")
	var ended endedData
	expect(t, host, typeSessionEnded, &ended)
	if ended.Leaderboard == nil {
		t.Error("leaderboard should be [] rather than null with no players")
	}
	fake.expectCall(t, "start s1")
	fake.expectCall(t, "publish q0")
	fake.expectCall(t, "complete q0 ")
	fake.expectCall(t, "end s1")
}

func TestEndDuringOpenQuestionKeepsAnswers(t *testing.T) {
	h, fake, host, ann, bo := flowSetup(t)
	startAndPublish(t, h, fake, host, ann, bo)

	send(h, ann, typePlayerAnswer, `{"position":0,"selected_index":1}`)
	expect(t, ann, typeAnswerAccepted, nil)
	a := wait(t, fake.answers, "answer")

	send(h, host, typeHostEnd, "")
	var ended endedData
	expectSkippingCounts(t, host, typeSessionEnded, &ended)
	if ended.Leaderboard[0].PublicID != "pub-Ann" || ended.Leaderboard[0].Score != a.Points {
		t.Errorf("ended = %+v", ended)
	}
	fake.expectCall(t, fmt.Sprintf("complete q0 pub-Ann=%d,pub-Bo=0", a.Points))
	fake.expectCall(t, "end s1")
}

func TestHostTimeoutEndsSession(t *testing.T) {
	timing := testTiming
	timing.hostTimeout = 30 * time.Millisecond
	h, fake := startFlowHub(t, testQuestions(1), timing)

	host, _ := connectHost(t, h)
	player, _ := joinPlayer(t, h, "Sam")
	expect(t, host, typePlayerJoined, nil)

	h.unregister <- host
	expectClosed(t, host)
	expect(t, player, typeHostStatus, nil)

	expect(t, player, typeSessionEnded, nil) // after the 30 ms timeout
	expectClosed(t, player)
	fake.expectCall(t, "end s1")
}

func TestHostReturningCancelsTimeout(t *testing.T) {
	timing := testTiming
	timing.hostTimeout = 50 * time.Millisecond
	h, fake := startFlowHub(t, testQuestions(1), timing)

	host, _ := connectHost(t, h)
	h.unregister <- host
	expectClosed(t, host)
	connectHost(t, h) // back within the timeout

	time.Sleep(100 * time.Millisecond)
	select {
	case call := <-fake.calls:
		t.Errorf("unexpected store call %q: the session should not have ended", call)
	default:
	}
}

func TestHubWithoutHostTimesOut(t *testing.T) {
	timing := testTiming
	timing.hostTimeout = 30 * time.Millisecond
	h, fake := startFlowHub(t, testQuestions(1), timing)

	player, _ := joinPlayer(t, h, "Sam") // a player created the hub; the host never comes
	expect(t, player, typeSessionEnded, nil)
	fake.expectCall(t, "end s1")
}

func TestSnapshotsMidQuestion(t *testing.T) {
	h, fake, host, ann, bo := flowSetup(t)
	startAndPublish(t, h, fake, host, ann, bo)

	send(h, ann, typePlayerAnswer, `{"position":0,"selected_index":1}`)
	expect(t, ann, typeAnswerAccepted, nil)

	// Ann reloads while the question is open.
	h.unregister <- ann
	expectClosed(t, ann)
	ann = rejoinPlayer(t, h, "Ann")
	var snap playerSnapshot
	expect(t, ann, typeSessionSnapshot, &snap)
	if snap.Phase != phaseOpen || snap.Question == nil || snap.Question.Text != "Question 0" ||
		snap.Question.RemainingMs == nil || *snap.Question.RemainingMs > 400 ||
		snap.AnsweredIndex == nil || *snap.AnsweredIndex != 1 || snap.CorrectIndex != nil {
		t.Errorf("open snapshot = %+v (question %+v)", snap, snap.Question)
	}

	// The host reloads too: it sees the question with its answer and the live counts.
	newHost, hostSnap := connectHost(t, h)
	if hostSnap.Question == nil || hostSnap.Question.CorrectIndex == nil || fmt.Sprint(hostSnap.Counts) != "[0 1 0]" {
		t.Errorf("host open snapshot = %+v", hostSnap)
	}

	// After the reveal, a reconnecting player gets the result and leaderboard.
	expectSkippingCounts(t, newHost, typeQuestionReveal, nil)
	expect(t, bo, typeQuestionReveal, nil)
	expect(t, bo, typeQuestionResult, nil)
	h.unregister <- bo
	expectClosed(t, bo)
	bo = rejoinPlayer(t, h, "Bo")
	snap = playerSnapshot{}
	expect(t, bo, typeSessionSnapshot, &snap)
	if snap.Phase != phaseReveal || snap.CorrectIndex == nil || *snap.CorrectIndex != 1 ||
		snap.Result == nil || snap.Result.SelectedIndex != nil || snap.Result.Rank != 2 || len(snap.Leaderboard) != 2 {
		t.Errorf("reveal snapshot = %+v (result %+v)", snap, snap.Result)
	}

	// Someone joining during the reveal sees it but has no result of their own.
	_, late := joinPlayer(t, h, "Cy")
	if late.Phase != phaseReveal || late.Result != nil {
		t.Errorf("late joiner snapshot = %+v", late)
	}
}
