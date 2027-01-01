package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/angelrdavila/muxon/harness/internal/claims"
	"github.com/angelrdavila/muxon/harness/internal/director"
	"github.com/angelrdavila/muxon/harness/internal/provider"
	"github.com/angelrdavila/muxon/harness/internal/provider/scripted"
)

type panickingProvider struct{ provider.Provider }

func (panickingProvider) Complete(context.Context, provider.Request) (provider.Response, error) {
	panic("zorp broke")
}

// busy makes s run until it is cancelled.
func busy(t *testing.T, s *Session, goal string) {
	t.Helper()
	stuck := blockingProvider{asked: make(chan struct{}, 1)}
	if err := send(t, s, goal, stuck); err != nil {
		t.Fatal(err)
	}
	<-stuck.asked
}

func TestOneGoalInAFolder(t *testing.T) {
	t.Setenv("MUXON_HOME", t.TempDir())
	first := emptySession(t, SessionOptions{Trusted: true})
	busy(t, first, "Paint it blue")
	inside := filepath.Join(first.Workspace(), "part")
	if err := os.Mkdir(inside, 0o750); err != nil {
		t.Fatal(err)
	}
	for _, folder := range []string{first.Workspace(), inside} {
		second := emptySession(t, SessionOptions{Workspace: folder, Trusted: true})
		events := watch(t, second)
		err := send(t, second, "Paint it red", scripted.New([]provider.Response{{Text: "Red."}}))
		if _, ok := errors.AsType[*claims.BusyError](err); !ok || !strings.Contains(err.Error(), "Paint it blue") {
			t.Errorf("Send() in %s = %v, want a BusyError that names the other session", folder, err)
		}
		if second.Running() || len(events) != 0 {
			t.Error("a refused goal left something behind")
		}
		if _, err := second.Undo(); err == nil || !strings.Contains(err.Error(), "Paint it blue") {
			t.Errorf("Undo() = %v, want a BusyError", err)
		}
		first.Cancel()
		first.mu.Lock()
		ended := first.finished
		first.mu.Unlock()
		<-ended
		if err := second.Send("Paint it red"); err != nil {
			t.Errorf("after the other goal, Send() = %v", err)
		}
		finished(t, events)
		busy(t, first, "Paint it blue")
	}
}

func TestShareAFolder(t *testing.T) {
	t.Setenv("MUXON_HOME", t.TempDir())
	first := emptySession(t, SessionOptions{Trusted: true})
	busy(t, first, "Paint it blue")
	second := emptySession(t, SessionOptions{Workspace: first.Workspace(), Trusted: true, ShareFolder: true})
	events := watch(t, second)
	if err := send(t, second, "Hello", scripted.New([]provider.Response{{Text: "Hi."}})); err != nil {
		t.Fatal(err)
	}
	seen := until(t, events, isKind[FolderShared])
	if warning := seen[len(seen)-1].(FolderShared).Describe(); !strings.Contains(warning, "Paint it blue") {
		t.Errorf("the warning is %q", warning)
	}
	finished(t, events)

	shared, release := WorkIn(first.Workspace(), "headless", "Hello")
	if shared == nil || !strings.Contains(shared.Describe(), "Paint it blue") {
		t.Errorf("WorkIn() = %v", shared)
	}
	release()
	shared, release = WorkIn(t.TempDir(), "headless", "Hello")
	defer release()
	if shared != nil {
		t.Errorf("WorkIn() of a free folder = %v", shared)
	}
}

func TestLimitOfGoals(t *testing.T) {
	t.Setenv("MUXON_HOME", t.TempDir())
	goals := NewGoals(2)
	next := func() *Session { return emptySession(t, SessionOptions{Trusted: true, Goals: goals}) }
	first, second, third := next(), next(), next()
	busy(t, first, "one")
	busy(t, second, "two")
	hello := scripted.New([]provider.Response{{Text: "Hi."}})
	err := send(t, third, "three", hello)
	if tooMany, ok := errors.AsType[*TooManyGoalsError](err); !ok || tooMany.Most != 2 || third.Running() {
		t.Fatalf("Send() = %v, want a TooManyGoalsError", err)
	}
	events := watch(t, first)
	first.Cancel()
	finished(t, events)
	events = watch(t, third)
	if err := third.Send("three"); err != nil {
		t.Fatalf("after one ended, Send() = %v", err)
	}
	finished(t, events)
	busy(t, next(), "four")
	if err := send(t, next(), "five", hello); err == nil {
		t.Error("a goal that ended still leaves its place taken twice")
	}
}

func TestOpenASessionOnce(t *testing.T) {
	setupProviders(t, "")
	folder := t.TempDir()
	saved := noted(t, folder, "")
	if _, _, err := Open(OpenOptions{Workspace: folder, ID: saved.ID()}); !errors.Is(err, claims.ErrOpen) {
		t.Errorf("Open() of a session that is open = %v, want %v", err, claims.ErrOpen)
	}
	saved.Close()
	for range 2 {
		s, _, err := Open(OpenOptions{Workspace: folder, ID: saved.ID()})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := ClaimSession(folder, saved.ID()); !errors.Is(err, claims.ErrOpen) {
			t.Errorf("ClaimSession() = %v, want %v", err, claims.ErrOpen)
		}
		s.Close()
	}
	for range 2 {
		if _, _, err := Open(OpenOptions{Workspace: folder, ID: "gone"}); err == nil || errors.Is(err, claims.ErrOpen) {
			t.Errorf("Open() of a session that is not there = %v", err)
		}
	}
}

func TestSixSessionsAtOnce(t *testing.T) {
	t.Setenv("MUXON_HOME", t.TempDir())
	goals := NewGoals(6)
	var sessions []*Session
	var events []<-chan Event
	for range 6 {
		s := emptySession(t, SessionOptions{Trusted: true, Goals: goals})
		sessions, events = append(sessions, s), append(events, watch(t, s))
	}
	const panics, cancelled = 1, 4
	stuck := blockingProvider{asked: make(chan struct{}, 1)}
	for i, s := range sessions {
		var p provider.Provider
		switch i {
		case panics:
			p = panickingProvider{}
		case cancelled:
			p = stuck
		default:
			write := toolCall(t, "write", map[string]string{"path": "notes.zz", "content": fmt.Sprint(i)})
			p = scripted.New([]provider.Response{write, {Text: "Done."}, {Text: "Nothing to check."}})
		}
		if err := send(t, s, "goal "+fmt.Sprint(i), p); err != nil {
			t.Fatal(err)
		}
	}
	<-stuck.asked
	sessions[cancelled].Cancel()
	for i, s := range sessions {
		var end GoalFinished
		for ev := range events[i] {
			if q, ok := ev.(QuestionAsked); ok {
				if !s.Live() {
					t.Errorf("session %d asks, but Live() = false", i)
				}
				if err := s.Answer(q.ID, q.Choices[len(q.Choices)-1]); err != nil {
					t.Error(err)
				}
			}
			if done, ok := ev.(GoalFinished); ok {
				end = done
				break
			}
		}
		if s.Live() {
			t.Errorf("session %d has ended, but Live() = true", i)
		}
		switch i {
		case panics:
			if end.Outcome.State != director.StateFailed || !strings.Contains(end.Error, "zorp broke") {
				t.Errorf("the panic ended with %+v", end)
			}
			after := watch(t, s)
			if err := send(t, s, "again", scripted.New([]provider.Response{{Text: "Hi."}})); err != nil {
				t.Errorf("after a panic, Send() = %v", err)
			}
			finished(t, after)
		case cancelled:
			if end.Outcome.State != director.StateCancelled {
				t.Errorf("the cancelled goal ended with %+v", end)
			}
		default:
			if got, err := os.ReadFile(filepath.Join(s.Workspace(), "notes.zz")); err != nil || string(got) != fmt.Sprint(i) {
				t.Errorf("session %d wrote %q, %v; it ended with %+v", i, got, err, end)
			}
		}
	}
}
