// Package app holds what every muxon interface needs: sessions, the goals they run
// and the events that show them. It has no terminal or window code.
package app

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"

	"github.com/PLACEHOLDER/muxon/harness/internal/browser"
	"github.com/PLACEHOLDER/muxon/harness/internal/director"
	"github.com/PLACEHOLDER/muxon/harness/internal/observability"
	"github.com/PLACEHOLDER/muxon/harness/internal/process"
	"github.com/PLACEHOLDER/muxon/harness/internal/provider"
	"github.com/PLACEHOLDER/muxon/harness/internal/security"
	"github.com/PLACEHOLDER/muxon/harness/internal/session"
	"github.com/PLACEHOLDER/muxon/harness/internal/tools"
	"github.com/PLACEHOLDER/muxon/harness/internal/verifier"
)

var (
	// ErrBusy is returned while a goal is running.
	ErrBusy = errors.New("a goal is still running")
	// ErrClosed is returned after [Session.Close].
	ErrClosed = errors.New("the session is closed")
	// ErrNoProvider is returned by [Session.Send] before a provider is connected.
	ErrNoProvider = errors.New("no provider is connected")
	// ErrUntrusted is returned by [Session.Send] until the user trusts the workspace.
	ErrUntrusted = errors.New("the workspace is not trusted")
)

// SessionOptions says where a session works and what it starts with.
type SessionOptions struct {
	Workspace string
	// ID continues that session. Empty starts a new one.
	ID string
	// Past is the conversation to continue. See [LoadPast].
	Past *director.PastSession
	// Version is the muxon version written to the trace.
	Version    string
	Connection Connection
	// Trusted skips the question whether the user trusts the workspace.
	Trusted bool
	// Permission is the tier to start with. Empty means [PermissionEdit].
	Permission string
	// MaxPermission is the highest tier the user may switch to. Empty means
	// [PermissionFull].
	MaxPermission string
}

// Session is one conversation in one folder. It runs one goal at a time and is safe
// for concurrent use.
type Session struct {
	opt       SessionOptions
	approvals *tools.Approvals

	// browser stays until the session is closed, not only for one goal.
	browser *browser.Browser

	// changes lets one comparison run at a time, because they share a git index.
	changes sync.Mutex
	// stops waits for processes that are being stopped.
	stops sync.WaitGroup

	mu          sync.Mutex
	closed      bool
	events      []Event
	reply       provider.Delta
	subscribers map[*subscriber]struct{}

	// processes run until the session is closed or cleared, not only for one goal.
	processes *process.Manager

	conn    Connection
	trusted bool
	history []provider.Message
	// chat is where history is stored, or empty.
	chat          string
	outcome       director.Outcome
	verifyCommand string
	escalate      string
	stayOnModel   bool

	goals int
	// reserved keeps goals from starting while undo or clear runs.
	reserved  bool
	cancel    context.CancelFunc
	finished  chan struct{}
	requests  int
	questions map[string]chan string
	decisions map[string]chan tools.Answer
}

// NewSession returns a session that has not run anything yet.
func NewSession(opt SessionOptions) *Session {
	if opt.ID == "" {
		opt.ID = session.NewID()
	}
	opt.Permission = cmp.Or(opt.Permission, PermissionEdit)
	opt.MaxPermission = cmp.Or(opt.MaxPermission, PermissionFull)
	if opt.Connection.ProviderID == "" {
		opt.Connection.ProviderID = WorkerProvider(opt.Connection.Manifest)
	}
	s := &Session{
		opt:         opt,
		approvals:   newApprovals(opt),
		conn:        opt.Connection,
		trusted:     security.WorkspaceTrusted(opt.Workspace, opt.Trusted),
		subscribers: map[*subscriber]struct{}{},
		questions:   map[string]chan string{},
		decisions:   map[string]chan tools.Answer{},
	}
	s.processes = process.NewManager(s.processesChanged)
	s.browser = browser.New(browser.Options{})
	if opt.Past != nil {
		s.restore(*opt.Past)
	}
	return s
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
	snapshot := Snapshot{Events: append([]Event(nil), s.events...), Running: s.cancel != nil, Reply: s.reply}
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
func (s *Session) Send(text string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.sendLocked(text)
}

func (s *Session) sendLocked(text string) error {
	switch {
	case s.closed:
		return ErrClosed
	case s.busyLocked():
		return ErrBusy
	case s.conn.Provider == nil:
		return ErrNoProvider
	case !s.trusted:
		return ErrUntrusted
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.cancel = cancel
	s.finished = make(chan struct{})
	s.goals++
	force := s.escalate != ""
	s.escalate = ""
	cfg := director.Config{
		Goal:              text,
		Workspace:         s.opt.Workspace,
		Trusted:           true,
		MuxonVersion:      s.opt.Version,
		Provider:          s.conn.Provider,
		Manifest:          s.conn.Manifest,
		SessionID:         s.opt.ID,
		ForceEscalate:     force,
		DisableEscalation: s.stayOnModel && !force,
		VerifyCmd:         s.verifyCommand,
		Permission:        s.Permission(),
		Approvals:         s.approvals,
		Processes:         s.processes,
		Browser:           s.browser,
		Interactive:       true,
		RegisterAllTools:  true,
		History:           append([]provider.Message(nil), s.history...),
		ChatID:            s.chat,
		OnEvent:           func(ev observability.Event) { s.emit(EngineEvent{ev}) },
		OnAssistant:       func(text string) { s.emit(AssistantText{Text: text}) },
		OnDelta:           func(d provider.Delta) { s.emit(AssistantDelta{d}) },
		OnTool:            s.onTool(s.goals),
		OnCheck:           func(res verifier.Result) { s.emit(CheckFinished{res}) },
		AskUser:           s.askUser,
		AskCommand:        s.askCommand,
		AskSite:           s.askSite,
	}
	s.emitLocked(GoalStarted{Text: text, ProviderID: s.conn.ProviderID, Model: s.conn.Model})
	go s.run(ctx, cfg, s.finished)
	return nil
}

func (s *Session) onTool(goal int) func(director.ToolActivity) {
	return func(act director.ToolActivity) {
		act.ID = fmt.Sprintf("%d.%s", goal, act.ID)
		s.emit(ToolActivity{act})
	}
}

func (s *Session) run(ctx context.Context, cfg director.Config, finished chan<- struct{}) {
	defer close(finished)
	out, err := director.Run(ctx, cfg)
	done := GoalFinished{Outcome: out}
	if err != nil {
		done.Error = err.Error()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cancel()
	s.cancel = nil
	s.outcome = out
	if len(out.History) > 0 {
		s.history = out.History
	}
	if out.ChatID != "" {
		s.chat = out.ChatID
	}
	if out.VerifyCommand != "" {
		s.verifyCommand = out.VerifyCommand
	}
	s.emitLocked(done)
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

// Close cancels the running goal and waits for it to end. Then it stops the processes and
// the browser, which takes a few seconds at most, and ends every subscription after its
// last event.
func (s *Session) Close() {
	s.mu.Lock()
	s.closed = true
	if s.cancel != nil {
		s.cancel()
	}
	finished, processes := s.finished, s.processes
	s.mu.Unlock()
	if finished != nil {
		<-finished
	}
	var ending sync.WaitGroup
	ending.Go(func() {
		if err := s.browser.Close(); err != nil {
			slog.Warn("could not end the browser", "err", err)
		}
	})
	closeProcesses(processes)
	ending.Wait()
	s.stops.Wait()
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
	switch ev := ev.(type) {
	case AssistantDelta:
		s.reply = Join(s.reply, ev.Delta)
	case ProcessesChanged:
	default:
		s.events = append(s.events, ev)
	}
	for sub := range s.subscribers {
		sub.push(ev)
	}
}
