package app

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/angelrdavila/muxon/harness/internal/config"
	"github.com/angelrdavila/muxon/harness/internal/director"
	"github.com/angelrdavila/muxon/harness/internal/provider"
	"github.com/angelrdavila/muxon/harness/internal/provider/scripted"
	"github.com/angelrdavila/muxon/harness/internal/testutil"
	"github.com/angelrdavila/muxon/harness/internal/tools"
)

func testSession(t *testing.T) *Session {
	t.Helper()
	s := NewSession(SessionOptions{Workspace: testutil.CopyFixture(t, "go-failing-test"), Version: "test", Trusted: true})
	t.Cleanup(s.Close)
	return s
}

// reopen closes a session and returns it as a restart of muxon finds it.
func reopen(t *testing.T, s *Session) *Session {
	t.Helper()
	s.Close()
	id, past, err := LoadPast(s.Workspace(), s.ID())
	if err != nil {
		t.Fatal(err)
	}
	next := NewSession(SessionOptions{Workspace: s.Workspace(), ID: id, Past: &past, Version: "test", Trusted: true})
	t.Cleanup(next.Close)
	return next
}

// send starts a goal that p answers.
func send(t *testing.T, s *Session, text string, p provider.Provider) error {
	t.Helper()
	connect(t, s, p)
	return s.Send(text)
}

func connect(t *testing.T, s *Session, p provider.Provider) {
	t.Helper()
	manifest, err := config.LoadEmbeddedManifest()
	if err != nil {
		t.Fatal(err)
	}
	s.SetConnection(Connection{Provider: p, Manifest: manifest})
}

func toolCall(t *testing.T, name string, args any) provider.Response {
	t.Helper()
	raw, err := json.Marshal(args)
	if err != nil {
		t.Fatal(err)
	}
	return provider.Response{ToolCalls: []provider.ToolCall{{ID: name, Name: name, Arguments: raw}}, FinishReason: "tool_calls"}
}

// watch returns a channel with every event of s from now on.
func watch(t *testing.T, s *Session) <-chan Event {
	t.Helper()
	events := make(chan Event, 1000)
	_, stop := s.Subscribe(func(ev Event) { events <- ev })
	t.Cleanup(stop)
	return events
}

// until returns the events up to and including the first one that match accepts.
func until(t *testing.T, events <-chan Event, match func(Event) bool) []Event {
	t.Helper()
	timeout := time.After(time.Minute)
	var seen []Event
	for {
		select {
		case ev := <-events:
			seen = append(seen, ev)
			if done, ok := ev.(GoalFinished); ok && done.Error != "" {
				t.Logf("a goal ended as %s, %s: %s", done.Outcome.State, done.Outcome.Reason, done.Error)
			}
			if match(ev) {
				return seen
			}
		case <-timeout:
			t.Fatalf("timed out after %d events: %#v", len(seen), seen)
		}
	}
}

func isKind[T Event](ev Event) bool {
	_, ok := ev.(T)
	return ok
}

func finished(t *testing.T, events <-chan Event) GoalFinished {
	t.Helper()
	seen := until(t, events, isKind[GoalFinished])
	return seen[len(seen)-1].(GoalFinished)
}

func TestGoalRunsToDone(t *testing.T) {
	t.Parallel()
	s := testSession(t)
	events := watch(t, s)
	if err := send(t, s, "fix the failing test", scripted.New(scripted.FixtureFix())); err != nil {
		t.Fatal(err)
	}
	seen := until(t, events, isKind[GoalFinished])
	if want := (GoalStarted{Text: "fix the failing test"}); seen[0] != Event(want) {
		t.Errorf("first event = %#v, want %#v", seen[0], want)
	}
	var tools int
	for _, ev := range seen {
		if isKind[ToolActivity](ev) {
			tools++
		}
	}
	done := seen[len(seen)-1].(GoalFinished)
	if done.Outcome.State != director.StateDone || done.Outcome.Reason != "verified" || done.Error != "" || tools == 0 {
		t.Errorf("outcome = %+v, error %q, %d tool events", done.Outcome, done.Error, tools)
	}
	if s.Running() {
		t.Error("still running after GoalFinished")
	}
}

// blockingProvider waits for the context to end and reports when it was asked.
type blockingProvider struct {
	provider.Provider
	asked chan struct{}
}

func (p blockingProvider) Complete(ctx context.Context, _ provider.Request) (provider.Response, error) {
	p.asked <- struct{}{}
	<-ctx.Done()
	return provider.Response{}, ctx.Err()
}

func TestGoalTellsItsModel(t *testing.T) {
	t.Parallel()
	s := testSession(t)
	events := watch(t, s)
	manifest, err := config.LoadEmbeddedManifest()
	if err != nil {
		t.Fatal(err)
	}
	stuck := blockingProvider{asked: make(chan struct{}, 1)}
	s.SetConnection(Connection{ProviderID: "zorp", Provider: stuck, Manifest: manifest, Model: "org/one"})
	if err := s.Send("wait"); err != nil {
		t.Fatal(err)
	}
	<-stuck.asked
	s.SetConnection(Connection{ProviderID: "lan", Provider: stuck, Manifest: manifest, Model: "org/two"})
	s.Cancel()
	seen := until(t, events, isKind[GoalFinished])
	if want := (GoalStarted{Text: "wait", ProviderID: "zorp", Model: "org/one"}); seen[0] != Event(want) {
		t.Errorf("first event = %#v, want %#v", seen[0], want)
	}
}

func TestCancelMidRun(t *testing.T) {
	t.Parallel()
	s := testSession(t)
	events := watch(t, s)
	stuck := blockingProvider{asked: make(chan struct{}, 1)}
	if err := send(t, s, "wait", stuck); err != nil {
		t.Fatal(err)
	}
	<-stuck.asked
	if err := send(t, s, "another", stuck); !errors.Is(err, ErrBusy) {
		t.Errorf("Send() while running = %v, want ErrBusy", err)
	}
	s.Cancel()
	if done := finished(t, events); done.Outcome.State != director.StateCancelled {
		t.Errorf("outcome = %+v, want cancelled", done.Outcome)
	}
	if err := send(t, s, "again", scripted.New([]provider.Response{{Text: "Sure."}})); err != nil {
		t.Fatalf("Send() after a cancelled goal = %v", err)
	}
	if done := finished(t, events); done.Outcome.State != director.StateDone {
		t.Errorf("second outcome = %+v", done.Outcome)
	}
}

func TestQuestionWaitsForItsAnswer(t *testing.T) {
	t.Parallel()
	s := testSession(t)
	events := watch(t, s)
	ask := toolCall(t, "ask_user", map[string]any{"question": "Which file?", "choices": []string{"a", "b"}})
	if err := send(t, s, "help", scripted.New([]provider.Response{ask, {Text: "Thanks."}})); err != nil {
		t.Fatal(err)
	}
	seen := until(t, events, isKind[QuestionAsked])
	question := seen[len(seen)-1].(QuestionAsked)
	if question.Text != "Which file?" || !reflect.DeepEqual(question.Choices, []string{"a", "b"}) {
		t.Errorf("question = %+v", question)
	}
	if err := s.Answer("not a question", "a"); !errors.Is(err, ErrRequestClosed) {
		t.Errorf("Answer() to an unknown question = %v, want ErrRequestClosed", err)
	}
	if err := s.Answer(question.ID, "b"); err != nil {
		t.Fatal(err)
	}
	if err := s.Answer(question.ID, "a"); !errors.Is(err, ErrRequestClosed) {
		t.Errorf("second Answer() = %v, want ErrRequestClosed", err)
	}
	if done := finished(t, events); done.Outcome.State != director.StateDone {
		t.Errorf("outcome = %+v", done.Outcome)
	}
}

func TestCancelClosesTheQuestion(t *testing.T) {
	t.Parallel()
	s := testSession(t)
	events := watch(t, s)
	ask := toolCall(t, "ask_user", map[string]any{"question": "Really?"})
	if err := send(t, s, "help", scripted.New([]provider.Response{ask})); err != nil {
		t.Fatal(err)
	}
	seen := until(t, events, isKind[QuestionAsked])
	question := seen[len(seen)-1].(QuestionAsked)
	s.Cancel()
	until(t, events, func(ev Event) bool { return ev == Event(RequestClosed{ID: question.ID}) })
	finished(t, events)
	if err := s.Answer(question.ID, "yes"); !errors.Is(err, ErrRequestClosed) {
		t.Errorf("Answer() after cancel = %v, want ErrRequestClosed", err)
	}
}

func TestLateSubscriberSeesTheSameEvents(t *testing.T) {
	t.Parallel()
	s := testSession(t)
	early := watch(t, s)
	ask := toolCall(t, "ask_user", map[string]any{"question": "Go on?"})
	if err := send(t, s, "help", scripted.New([]provider.Response{ask, {Text: "Done."}})); err != nil {
		t.Fatal(err)
	}
	seen := slices.DeleteFunc(until(t, early, isKind[QuestionAsked]), isKind[AssistantDelta])

	late := make(chan Event, 1000)
	snapshot, stop := s.Subscribe(func(ev Event) { late <- ev })
	defer stop()
	if !snapshot.Running || !reflect.DeepEqual(snapshot.Events, seen) {
		t.Errorf("snapshot running %t with %d events, want the %d seen so far", snapshot.Running, len(snapshot.Events), len(seen))
	}
	if err := s.Answer(seen[len(seen)-1].(QuestionAsked).ID, "yes"); err != nil {
		t.Fatal(err)
	}
	if a, b := until(t, early, isKind[GoalFinished]), until(t, late, isKind[GoalFinished]); !reflect.DeepEqual(a, b) {
		t.Errorf("late subscriber saw %d later events, the first one %d", len(b), len(a))
	}
}

func TestSlowSubscriberDoesNotHoldUpTheGoal(t *testing.T) {
	t.Parallel()
	s := testSession(t)
	release := make(chan struct{})
	_, stop := s.Subscribe(func(Event) { <-release })
	defer stop()
	defer close(release)
	events := watch(t, s)
	if err := send(t, s, "hello", scripted.New([]provider.Response{{Text: "Hi."}})); err != nil {
		t.Fatal(err)
	}
	finished(t, events)
}

func TestTwoSessionsAtOnce(t *testing.T) {
	t.Parallel()
	var wg sync.WaitGroup
	for _, s := range []*Session{testSession(t), testSession(t)} {
		events := watch(t, s)
		if err := send(t, s, "fix the failing test", scripted.New(scripted.FixtureFix())); err != nil {
			t.Fatal(err)
		}
		wg.Go(func() {
			for ev := range events {
				if done, ok := ev.(GoalFinished); ok {
					if done.Outcome.State != director.StateDone {
						t.Errorf("session %s: %+v", s.ID(), done.Outcome)
					}
					return
				}
			}
		})
	}
	wg.Wait()
}

func TestCloseEndsTheGoalAndTheSubscription(t *testing.T) {
	t.Parallel()
	s := testSession(t)
	events := watch(t, s)
	stuck := blockingProvider{asked: make(chan struct{}, 1)}
	if err := send(t, s, "wait", stuck); err != nil {
		t.Fatal(err)
	}
	<-stuck.asked
	s.Close()
	if s.Running() {
		t.Error("running after Close")
	}
	if done := finished(t, events); done.Outcome.State != director.StateCancelled {
		t.Errorf("outcome = %+v, want cancelled", done.Outcome)
	}
	if err := send(t, s, "more", stuck); !errors.Is(err, ErrClosed) {
		t.Errorf("Send() after Close = %v, want ErrClosed", err)
	}
}

func TestCommandWaitsForADecision(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name   string
		answer tools.Answer
		ran    bool
	}{
		{"allowed", tools.Answer{Decision: tools.AllowOnce}, true},
		{"denied", tools.Answer{Comment: "not now"}, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			s := testSession(t)
			events := watch(t, s)
			run := toolCall(t, "shell", map[string]any{"argv": []string{"go", "version"}})
			if err := send(t, s, "which go?", scripted.New([]provider.Response{run, {Text: "Go."}})); err != nil {
				t.Fatal(err)
			}
			seen := until(t, events, isKind[CommandAsked])
			req := seen[len(seen)-1].(CommandAsked)
			if !reflect.DeepEqual(req.Argv, []string{"go", "version"}) || req.Dir != "." || req.WebContent {
				t.Errorf("request = %+v", req)
			}
			if err := s.Answer(req.ID, "yes"); !errors.Is(err, ErrRequestClosed) {
				t.Errorf("a text answer to a command = %v, want ErrRequestClosed", err)
			}
			if err := s.Decide(req.ID, tt.answer); err != nil {
				t.Fatal(err)
			}
			for _, ev := range until(t, events, isKind[GoalFinished]) {
				if act, ok := ev.(ToolActivity); ok && act.Done && act.OK != tt.ran {
					t.Errorf("command ok = %t, want %t: %s", act.OK, tt.ran, act.Output)
				}
			}
		})
	}
}

func TestSiteIsAskedAboutOncePerSession(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "hello") }))
	defer server.Close()
	for _, tt := range []struct {
		name     string
		decision tools.Decision
		asked    []bool
		auto     bool
	}{
		{"once", tools.AllowOnce, []bool{true, true}, false},
		{"session", tools.AllowSession, []bool{true, false}, false},
		{"auto mode", tools.AllowAll, []bool{true, false}, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			s := testSession(t)
			events := watch(t, s)
			for goal, want := range tt.asked {
				call := toolCall(t, "fetch", map[string]any{"url": server.URL + "/a"})
				if err := send(t, s, "read it", scripted.New([]provider.Response{call, {Text: "It says hello."}})); err != nil {
					t.Fatal(err)
				}
				if want {
					seen := until(t, events, isKind[SiteAsked])
					req := seen[len(seen)-1].(SiteAsked)
					if req.Address.String() != server.URL+"/a" || req.WebContent || !req.MayAllowAll {
						t.Errorf("request = %+v", req)
					}
					if err := s.Answer(req.ID, "yes"); !errors.Is(err, ErrRequestClosed) {
						t.Errorf("a text answer about a site = %v, want ErrRequestClosed", err)
					}
					if err := s.Decide(req.ID, tools.Answer{Decision: tt.decision}); err != nil {
						t.Fatal(err)
					}
				}
				for _, ev := range until(t, events, isKind[GoalFinished]) {
					if act, ok := ev.(ToolActivity); ok && act.Done && !act.OK {
						t.Errorf("goal %d: %s", goal, act.Output)
					}
					if isKind[SiteAsked](ev) {
						t.Errorf("goal %d asked again", goal)
					}
				}
			}
			if s.Auto() != tt.auto {
				t.Errorf("Auto() = %t, want %t", s.Auto(), tt.auto)
			}
		})
	}
}

func TestToolIDsAreUniqueAcrossGoals(t *testing.T) {
	t.Parallel()
	s := testSession(t)
	events := watch(t, s)
	started := map[string]bool{}
	for range 2 {
		read := toolCall(t, "read", map[string]any{"path": "sum.go"})
		if err := send(t, s, "look", scripted.New([]provider.Response{read, {Text: "Seen."}})); err != nil {
			t.Fatal(err)
		}
		for _, ev := range until(t, events, isKind[GoalFinished]) {
			if act, ok := ev.(ToolActivity); ok && !act.Done {
				if started[act.ID] {
					t.Errorf("ID %q is used twice", act.ID)
				}
				started[act.ID] = true
			}
		}
	}
	if len(started) != 2 {
		t.Errorf("%d calls started, want 2", len(started))
	}
}

type halfReply struct{ blockingProvider }

func (p halfReply) Complete(ctx context.Context, req provider.Request) (provider.Response, error) {
	req.OnDelta(provider.Delta{Reasoning: "Hm."})
	req.OnDelta(provider.Delta{Text: "Half a "})
	req.OnDelta(provider.Delta{Text: "reply"})
	return p.blockingProvider.Complete(ctx, req)
}

func TestReplyShowsWhileItIsWritten(t *testing.T) {
	t.Parallel()
	s := testSession(t)
	events := watch(t, s)
	p := halfReply{blockingProvider{asked: make(chan struct{}, 1)}}
	if err := send(t, s, "hello", p); err != nil {
		t.Fatal(err)
	}
	<-p.asked
	snapshot, stop := s.Subscribe(func(Event) {})
	stop()
	if want := (provider.Delta{Text: "Half a reply", Reasoning: "Hm."}); snapshot.Reply != want {
		t.Errorf("reply so far = %+v, want %+v", snapshot.Reply, want)
	}
	s.Cancel()
	var reply provider.Delta
	pieces := 0
	for ev := range events {
		if d, ok := ev.(AssistantDelta); ok {
			reply = Join(reply, d.Delta)
			pieces++
		}
		if _, ok := ev.(GoalFinished); ok {
			break
		}
	}
	if pieces != 4 || reply != (provider.Delta{}) {
		t.Errorf("after the goal: %d pieces, %+v left, want 4 and nothing", pieces, reply)
	}
	snapshot, stop = s.Subscribe(func(Event) {})
	stop()
	for _, ev := range snapshot.Events {
		if _, ok := ev.(AssistantDelta); ok {
			t.Error("a snapshot keeps single pieces")
		}
	}
}
