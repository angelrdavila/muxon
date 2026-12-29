package app

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/PLACEHOLDER/muxon/harness/internal/config"
	"github.com/PLACEHOLDER/muxon/harness/internal/director"
	"github.com/PLACEHOLDER/muxon/harness/internal/provider"
	"github.com/PLACEHOLDER/muxon/harness/internal/provider/scripted"
	"github.com/PLACEHOLDER/muxon/harness/internal/testutil"
)

func testSession(t *testing.T) *Session {
	t.Helper()
	s := NewSession(SessionOptions{Workspace: testutil.CopyFixture(t, "go-failing-test"), Version: "test"})
	t.Cleanup(s.Close)
	return s
}

func goal(t *testing.T, text string, p provider.Provider) Goal {
	t.Helper()
	manifest, err := config.LoadEmbeddedManifest()
	if err != nil {
		t.Fatal(err)
	}
	return Goal{Text: text, Trusted: true, Provider: p, Manifest: manifest, Permission: "edit"}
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
	s := testSession(t)
	events := watch(t, s)
	if err := s.Send(goal(t, "fix the failing test", scripted.New(scripted.FixtureFix()))); err != nil {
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

func TestCancelMidRun(t *testing.T) {
	s := testSession(t)
	events := watch(t, s)
	stuck := blockingProvider{asked: make(chan struct{}, 1)}
	if err := s.Send(goal(t, "wait", stuck)); err != nil {
		t.Fatal(err)
	}
	<-stuck.asked
	if err := s.Send(goal(t, "another", stuck)); !errors.Is(err, ErrBusy) {
		t.Errorf("Send() while running = %v, want ErrBusy", err)
	}
	s.Cancel()
	if done := finished(t, events); done.Outcome.State != director.StateCancelled {
		t.Errorf("outcome = %+v, want cancelled", done.Outcome)
	}
	if err := s.Send(goal(t, "again", scripted.New([]provider.Response{{Text: "Sure."}}))); err != nil {
		t.Fatalf("Send() after a cancelled goal = %v", err)
	}
	if done := finished(t, events); done.Outcome.State != director.StateDone {
		t.Errorf("second outcome = %+v", done.Outcome)
	}
}

func TestQuestionWaitsForItsAnswer(t *testing.T) {
	s := testSession(t)
	events := watch(t, s)
	ask := toolCall(t, "ask_user", map[string]any{"question": "Which file?", "choices": []string{"a", "b"}})
	if err := s.Send(goal(t, "help", scripted.New([]provider.Response{ask, {Text: "Thanks."}}))); err != nil {
		t.Fatal(err)
	}
	seen := until(t, events, isKind[QuestionAsked])
	question := seen[len(seen)-1].(QuestionAsked)
	if question.Text != "Which file?" || !reflect.DeepEqual(question.Choices, []string{"a", "b"}) {
		t.Errorf("question = %+v", question)
	}
	if err := s.Answer("not a question", "a"); !errors.Is(err, ErrNoQuestion) {
		t.Errorf("Answer() to an unknown question = %v, want ErrNoQuestion", err)
	}
	if err := s.Answer(question.ID, "b"); err != nil {
		t.Fatal(err)
	}
	if err := s.Answer(question.ID, "a"); !errors.Is(err, ErrNoQuestion) {
		t.Errorf("second Answer() = %v, want ErrNoQuestion", err)
	}
	if done := finished(t, events); done.Outcome.State != director.StateDone {
		t.Errorf("outcome = %+v", done.Outcome)
	}
}

func TestCancelClosesTheQuestion(t *testing.T) {
	s := testSession(t)
	events := watch(t, s)
	ask := toolCall(t, "ask_user", map[string]any{"question": "Really?"})
	if err := s.Send(goal(t, "help", scripted.New([]provider.Response{ask}))); err != nil {
		t.Fatal(err)
	}
	seen := until(t, events, isKind[QuestionAsked])
	question := seen[len(seen)-1].(QuestionAsked)
	s.Cancel()
	until(t, events, func(ev Event) bool { return ev == Event(QuestionClosed{ID: question.ID}) })
	finished(t, events)
	if err := s.Answer(question.ID, "yes"); !errors.Is(err, ErrNoQuestion) {
		t.Errorf("Answer() after cancel = %v, want ErrNoQuestion", err)
	}
}

func TestLateSubscriberSeesTheSameEvents(t *testing.T) {
	s := testSession(t)
	early := watch(t, s)
	ask := toolCall(t, "ask_user", map[string]any{"question": "Go on?"})
	if err := s.Send(goal(t, "help", scripted.New([]provider.Response{ask, {Text: "Done."}}))); err != nil {
		t.Fatal(err)
	}
	seen := until(t, early, isKind[QuestionAsked])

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
	s := testSession(t)
	release := make(chan struct{})
	_, stop := s.Subscribe(func(Event) { <-release })
	defer stop()
	defer close(release)
	events := watch(t, s)
	if err := s.Send(goal(t, "hello", scripted.New([]provider.Response{{Text: "Hi."}}))); err != nil {
		t.Fatal(err)
	}
	finished(t, events)
}

func TestTwoSessionsAtOnce(t *testing.T) {
	var wg sync.WaitGroup
	for _, s := range []*Session{testSession(t), testSession(t)} {
		events := watch(t, s)
		if err := s.Send(goal(t, "fix the failing test", scripted.New(scripted.FixtureFix()))); err != nil {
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
	s := testSession(t)
	events := watch(t, s)
	stuck := blockingProvider{asked: make(chan struct{}, 1)}
	if err := s.Send(goal(t, "wait", stuck)); err != nil {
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
	if err := s.Send(goal(t, "more", stuck)); !errors.Is(err, ErrClosed) {
		t.Errorf("Send() after Close = %v, want ErrClosed", err)
	}
}
