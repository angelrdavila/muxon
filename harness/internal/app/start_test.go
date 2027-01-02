package app

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/angelrdavila/muxon/harness/internal/director"
	"github.com/angelrdavila/muxon/harness/internal/provider"
	"github.com/angelrdavila/muxon/harness/internal/provider/scripted"
)

// away starts a goal whose folder does not answer until answer is closed. It returns what the start
// returned.
func away(ctx context.Context, s *Session, answer <-chan struct{}) <-chan error {
	asked, done := make(chan struct{}), make(chan error, 1)
	go func() {
		done <- s.start(ctx, nil, func(bool, director.Outcome) (string, []string, error) {
			close(asked)
			<-answer
			return "late", nil, nil
		})
	}()
	<-asked
	return done
}

func TestAGoalWaitsForItsFolder(t *testing.T) {
	t.Parallel()
	s := emptySession(t, SessionOptions{Trusted: true})
	model := scripted.New([]provider.Response{{Text: "Hi."}, {Text: "Hi."}})
	s.SetConnection(Connection{Provider: model})
	answer := make(chan struct{})
	ctx, cancel := context.WithCancel(t.Context())
	done := away(ctx, s, answer)
	if s.Running() || s.Title() != "" || !s.Trusted() || !errors.Is(s.Ready(), ErrBusy) {
		t.Errorf("while the folder does not answer: running %t, title %q, trusted %t, ready %v", s.Running(), s.Title(), s.Trusted(), s.Ready())
	}
	if err := s.Send("twice"); !errors.Is(err, ErrBusy) {
		t.Errorf("a second goal: %v", err)
	}
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Errorf("after cancelling: %v", err)
	}
	if err := s.Ready(); err != nil || s.Running() {
		t.Errorf("after cancelling the session runs: %t, and is not ready: %v", s.Running(), err)
	}
	ctx, cancel = context.WithTimeout(t.Context(), time.Millisecond)
	defer cancel()
	if err := s.SendPicturesContext(ctx, "too early", nil); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("a goal before the cancelled one is done: %v", err)
	}
	close(answer)
	events := watch(t, s)
	if err := send(t, s, "again", model); err != nil {
		t.Fatal(err)
	}
	finished(t, events)
	if got := s.Title(); got != "again" {
		t.Errorf("the session is called %q", got)
	}
}

func TestCloseWhileAGoalWaitsForItsFolder(t *testing.T) {
	t.Parallel()
	s := emptySession(t, SessionOptions{Trusted: true})
	s.SetConnection(Connection{Provider: scripted.New(nil)})
	answer := make(chan struct{})
	done := away(t.Context(), s, answer)
	s.Close()
	close(answer)
	if err := <-done; !errors.Is(err, ErrClosed) || s.Running() {
		t.Errorf("start() = %v; a goal runs: %t", err, s.Running())
	}
}
