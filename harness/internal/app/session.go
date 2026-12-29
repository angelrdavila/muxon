// Package app holds what every muxon interface needs: sessions, the goals they run
// and the events that show them. It has no terminal or window code.
package app

import (
	"context"
	"errors"
	"strconv"
	"sync"

	"github.com/PLACEHOLDER/muxon/harness/internal/config"
	"github.com/PLACEHOLDER/muxon/harness/internal/director"
	"github.com/PLACEHOLDER/muxon/harness/internal/observability"
	"github.com/PLACEHOLDER/muxon/harness/internal/provider"
	"github.com/PLACEHOLDER/muxon/harness/internal/session"
	"github.com/PLACEHOLDER/muxon/harness/internal/tools"
)

var (
	// ErrBusy is returned by [Session.Send] while a goal is running.
	ErrBusy = errors.New("a goal is still running")
	// ErrClosed is returned by [Session.Send] after [Session.Close].
	ErrClosed = errors.New("the session is closed")
	// ErrNoQuestion is returned by [Session.Answer] when nothing waits for that answer.
	ErrNoQuestion = errors.New("this question is no longer open")
)

// SessionOptions says where a session works.
type SessionOptions struct {
	Workspace string
	// ID continues that session. Empty starts a new one.
	ID string
	// Version is the muxon version written to the trace.
	Version string
}

// Goal is one request to the model and the settings it runs with.
type Goal struct {
	Text              string
	Trusted           bool
	Provider          provider.Provider
	Manifest          *config.Manifest
	Permission        string
	Approvals         *tools.CommandApprovals
	VerifyCommand     string
	ForceEscalate     bool
	DisableEscalation bool
	History           []provider.Message
}

// Session is one conversation in one folder. It runs one goal at a time and is safe
// for concurrent use.
type Session struct {
	opt SessionOptions

	mu             sync.Mutex
	closed         bool
	events         []Event
	subscribers    map[*subscriber]struct{}
	cancel         context.CancelFunc
	finished       chan struct{}
	questions      map[string]chan string
	questionsAsked int
}

// NewSession returns a session that has not run anything yet.
func NewSession(opt SessionOptions) *Session {
	if opt.ID == "" {
		opt.ID = session.NewID()
	}
	return &Session{opt: opt, subscribers: map[*subscriber]struct{}{}, questions: map[string]chan string{}}
}

// ID identifies the session on disk and in the history.
func (s *Session) ID() string { return s.opt.ID }

// Workspace is the folder the session works in.
func (s *Session) Workspace() string { return s.opt.Workspace }

// Subscribe returns what happened so far and calls fn with every later event, in
// order and one at a time. The returned function ends the subscription. A call to
// fn that has already started may still be running when it returns.
func (s *Session) Subscribe(fn func(Event)) (Snapshot, func()) {
	sub := newSubscriber()
	s.mu.Lock()
	defer s.mu.Unlock()
	snapshot := Snapshot{Events: append([]Event(nil), s.events...), Running: s.cancel != nil}
	if s.closed {
		return snapshot, func() {}
	}
	s.subscribers[sub] = struct{}{}
	go sub.deliver(fn)
	return snapshot, func() {
		s.mu.Lock()
		delete(s.subscribers, sub)
		s.mu.Unlock()
		sub.stop()
	}
}

// Running reports whether a goal is running.
func (s *Session) Running() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cancel != nil
}

// Send starts a goal and returns at once. Events show its progress, and
// [GoalFinished] its end.
func (s *Session) Send(goal Goal) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch {
	case s.closed:
		return ErrClosed
	case s.cancel != nil:
		return ErrBusy
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.cancel = cancel
	s.finished = make(chan struct{})
	s.emitLocked(GoalStarted{Text: goal.Text})
	go s.run(ctx, goal, s.finished)
	return nil
}

func (s *Session) run(ctx context.Context, goal Goal, finished chan<- struct{}) {
	defer close(finished)
	out, err := director.Run(ctx, director.Config{
		Goal:              goal.Text,
		Workspace:         s.opt.Workspace,
		Trusted:           goal.Trusted,
		MuxonVersion:      s.opt.Version,
		Provider:          goal.Provider,
		Manifest:          goal.Manifest,
		SessionID:         s.opt.ID,
		ForceEscalate:     goal.ForceEscalate,
		DisableEscalation: goal.DisableEscalation,
		VerifyCmd:         goal.VerifyCommand,
		Permission:        goal.Permission,
		Approvals:         goal.Approvals,
		Interactive:       true,
		RegisterAllTools:  true,
		History:           append([]provider.Message(nil), goal.History...),
		OnEvent:           func(ev observability.Event) { s.emit(EngineEvent{ev}) },
		OnAssistant:       func(text string) { s.emit(AssistantText{Text: text}) },
		OnTool:            func(act director.ToolActivity) { s.emit(ToolActivity{act}) },
		AskUser:           s.ask,
	})
	done := GoalFinished{Outcome: out}
	if err != nil {
		done.Error = err.Error()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cancel()
	s.cancel = nil
	s.emitLocked(done)
}

func (s *Session) ask(ctx context.Context, text string, choices []string) (string, error) {
	reply := make(chan string, 1)
	s.mu.Lock()
	s.questionsAsked++
	id := strconv.Itoa(s.questionsAsked)
	s.questions[id] = reply
	s.emitLocked(QuestionAsked{ID: id, Text: text, Choices: append([]string(nil), choices...)})
	s.mu.Unlock()
	select {
	case answer := <-reply:
		return answer, nil
	case <-ctx.Done():
		s.mu.Lock()
		defer s.mu.Unlock()
		if _, open := s.questions[id]; open {
			delete(s.questions, id)
			s.emitLocked(QuestionClosed{ID: id})
		}
		return "", ctx.Err()
	}
}

// Answer replies to the open question with that ID.
func (s *Session) Answer(id, answer string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	reply, open := s.questions[id]
	if !open {
		return ErrNoQuestion
	}
	delete(s.questions, id)
	reply <- answer
	s.emitLocked(QuestionClosed{ID: id})
	return nil
}

// Cancel stops the running goal, if there is one. The goal has ended when
// [GoalFinished] arrives.
func (s *Session) Cancel() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cancel != nil {
		s.cancel()
	}
}

// Close cancels the running goal, waits for it to end and ends every subscription
// after its last event.
func (s *Session) Close() {
	s.mu.Lock()
	s.closed = true
	if s.cancel != nil {
		s.cancel()
	}
	finished := s.finished
	s.mu.Unlock()
	if finished != nil {
		<-finished
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for sub := range s.subscribers {
		sub.drain()
		delete(s.subscribers, sub)
	}
}

func (s *Session) emit(ev Event) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.emitLocked(ev)
}

func (s *Session) emitLocked(ev Event) {
	s.events = append(s.events, ev)
	for sub := range s.subscribers {
		sub.push(ev)
	}
}
