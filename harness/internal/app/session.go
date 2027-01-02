// Package app holds what every muxon interface needs: sessions, the goals they run
// and the events that show them. It has no terminal or window code.
package app

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"runtime/debug"
	"slices"
	"sync"
	"time"

	"github.com/angelrdavila/muxon/harness/internal/browser"
	"github.com/angelrdavila/muxon/harness/internal/claims"
	"github.com/angelrdavila/muxon/harness/internal/clipboard"
	"github.com/angelrdavila/muxon/harness/internal/contextengine"
	"github.com/angelrdavila/muxon/harness/internal/director"
	"github.com/angelrdavila/muxon/harness/internal/observability"
	"github.com/angelrdavila/muxon/harness/internal/preview"
	"github.com/angelrdavila/muxon/harness/internal/process"
	"github.com/angelrdavila/muxon/harness/internal/provider"
	"github.com/angelrdavila/muxon/harness/internal/security"
	"github.com/angelrdavila/muxon/harness/internal/session"
	"github.com/angelrdavila/muxon/harness/internal/skills"
	"github.com/angelrdavila/muxon/harness/internal/tools"
	"github.com/angelrdavila/muxon/harness/internal/verifier"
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
	// Goals limits how many goals run at once in the sessions that share it. Nil means that
	// this session does not count.
	Goals *Goals
	// ShareFolder lets goals start while another session works in the folder, with a
	// [FolderShared] event. Without it, [Session.Send] returns a [claims.BusyError].
	ShareFolder bool
	// Claim is from [ClaimSession]. [Session.Close] releases it. A session without one makes
	// its own when its first goal starts.
	Claim *claims.Held
	// Worktree is set when Workspace is the folder of one, from [NewWorktree],
	// [FindSession] or [WorktreeOf].
	Worktree *Worktree
	// NoProject is set for a chat without a project, when Workspace is its folder, from
	// [NewChatFolder], [NewIncognitoFolder] or [FindSession].
	NoProject *ChatFolder
	// Clipboard reads what [Session.Paste] pastes. Nil means [clipboard.Read].
	Clipboard func(context.Context) (clipboard.Content, error)
}

// Session is one conversation in one folder. It runs one goal at a time and is safe
// for concurrent use.
type Session struct {
	opt       SessionOptions
	approvals *tools.Approvals
	// processes and browser stay until the session is closed, not only for one goal.
	processes *process.Set
	browser   *browser.Browser
	vision    *director.Vision
	windows   *director.Windows
	protocols *director.Protocols

	// changes lets one comparison run at a time, because they share a git index.
	changes sync.Mutex

	mu          sync.Mutex
	closed      bool
	events      []Event
	reply       provider.Delta
	subscribers map[*subscriber]struct{}

	conn    Connection
	trusted bool
	history []provider.Message
	// shortened is what compaction took out of history.
	shortened contextengine.Shortened
	// chat is where history is stored, or empty.
	chat             string
	outcome          director.Outcome
	verifyCommand    string
	affectedCommand  string
	affectedDeclined bool
	escalate         string
	stayOnModel      bool
	// skipped are the problems with skills and the design file that the user knows about.
	skipped map[string]bool
	pages   pages

	goals int
	// keepFolder is set by [Session.KeepFolder].
	keepFolder bool
	// left is why something of an incognito chat could not be deleted.
	left error
	// claim keeps other programs from opening this session.
	claim *claims.Held
	// pasted is the number of the last picture from the clipboard.
	pasted int
	// reserved keeps goals from starting while undo or clear runs, and while one waits for the
	// folder.
	reserved bool
	// preparing is closed when the last goal that was sent needs the folder no more to start.
	preparing chan struct{}
	cancel    context.CancelFunc
	finished  chan struct{}
	// webContent is set once content from the web has entered the running goal.
	webContent bool
	requests   int
	questions  map[string]request[string]
	decisions  map[string]request[tools.Answer]
}

// NewSession returns a session that has not run anything yet.
func NewSession(opt SessionOptions) *Session {
	if opt.ID == "" {
		opt.ID = session.NewID()
	}
	opt.Permission = cmp.Or(opt.Permission, PermissionEdit)
	opt.MaxPermission = cmp.Or(opt.MaxPermission, PermissionFull)
	if opt.Clipboard == nil {
		opt.Clipboard = clipboard.Read
	}
	if opt.Connection.ProviderID == "" {
		opt.Connection.ProviderID = WorkerProvider(opt.Connection.Manifest)
	}
	s := &Session{
		opt:         opt,
		approvals:   newApprovals(opt),
		processes:   process.NewSet(),
		browser:     browser.New(browser.Options{}),
		vision:      director.NewVision(),
		windows:     director.NewWindows(),
		protocols:   director.NewProtocols(),
		conn:        opt.Connection,
		claim:       opt.Claim,
		trusted:     security.WorkspaceTrusted(opt.Workspace, opt.Trusted) || opt.Worktree.trustedNow() || opt.NoProject != nil,
		subscribers: map[*subscriber]struct{}{},
		questions:   map[string]request[string]{},
		decisions:   map[string]request[tools.Answer]{},
		skipped:     map[string]bool{},
		pages:       pages{server: preview.New(opt.Workspace, nil)},
	}
	s.conn.incognito = s.Incognito()
	s.claimWorktree()
	s.events = s.opening()
	if opt.Past != nil {
		s.restore(*opt.Past)
	}
	return s
}

// opening returns the events that a conversation begins with.
func (s *Session) opening() []Event {
	if s.opt.Worktree == nil {
		return nil
	}
	return []Event{WorktreeOpened{Worktree: s.opt.Worktree}}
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

// Live reports whether [Session.Close] would end something: a goal, a background process or
// the browser.
func (s *Session) Live() bool {
	return s.Running() || len(s.LiveProcesses()) > 0 || s.browser.Running()
}

// Send starts a goal and returns at once. Events show its progress, and
// [GoalFinished] its end.
func (s *Session) Send(text string) error { return s.SendWith(text) }

// SendWith is Send for a goal that starts with skills loaded. Without any, it starts with those
// of the last goal if that one did not get to its end. It starts nothing if there is no skill
// with one of the names, or if there are more than [skills.MaxLoaded].
func (s *Session) SendWith(text string, skills ...string) error {
	return s.start(context.Background(), nil, func(trusted bool, last director.Outcome) (string, []string, error) {
		if len(skills) == 0 {
			skills = s.unfinishedSkills(trusted, last)
		}
		return text, skills, nil
	})
}

// SendPictures is Send for a goal with pictures. Every way to send a goal also adds the
// pictures whose whole path is in text. [GoalPictures] says which ones the goal has.
func (s *Session) SendPictures(text string, pictures []Attachment) error {
	return s.SendPicturesContext(context.Background(), text, pictures)
}

// SendPicturesContext is SendPictures for a caller that may give up before the goal starts, which
// takes long when the folder is on a drive that does not answer. If ctx ends first, no goal starts.
// It has no effect on a goal that runs.
func (s *Session) SendPicturesContext(ctx context.Context, text string, pictures []Attachment) error {
	return s.start(ctx, pictures, func(trusted bool, last director.Outcome) (string, []string, error) {
		return text, s.unfinishedSkills(trusted, last), nil
	})
}

// unfinishedSkills returns the skills of the last goal if it did not get to its end, because what
// the user writes next is most likely about the same work. Those that are gone are left out.
func (s *Session) unfinishedSkills(trusted bool, last director.Outcome) []string {
	if last.State == director.StateDone {
		return nil
	}
	var names []string
	for _, name := range last.Skills {
		if slices.Contains(names, name) {
			continue
		}
		if more := append(slices.Clip(names), name); skills.Check(s.opt.Workspace, trusted, more) == nil {
			names = more
		}
	}
	return names
}

// Ready returns why no goal can start now, or nil. [ErrUntrusted] means that only the trust of
// the user is missing.
func (s *Session) Ready() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.readyLocked()
}

// readyLocked is [Session.Ready] for a caller that holds s.mu.
func (s *Session) readyLocked() error {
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
	return nil
}

// projectTrustedLocked reports whether the skills and settings in the workspace count. In a chat
// without a project they never do, because only the model can have written them.
func (s *Session) projectTrustedLocked() bool { return s.trusted && s.opt.NoProject == nil }

// launchLocked starts a goal for which everything is there.
func (s *Session) launchLocked(goal prepared, pictures []Attachment) {
	if s.claim == nil {
		s.claim = goal.claim
	}
	text, loaded, folder, shared := goal.text, goal.skills, goal.folder, goal.shared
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
		NoProject:         s.opt.NoProject != nil,
		MuxonVersion:      s.opt.Version,
		Provider:          s.conn.Provider,
		Manifest:          s.conn.Manifest,
		SessionID:         s.opt.ID,
		ForceEscalate:     force,
		DisableEscalation: s.stayOnModel && !force,
		VerifyCmd:         s.verifyCommand,
		AffectedCommand:   s.affectedCommand,
		AffectedDeclined:  s.affectedDeclined,
		Permission:        s.Permission(),
		Approvals:         s.approvals,
		Processes:         s.processes,
		Browser:           s.browser,
		Vision:            s.vision,
		Windows:           s.windows,
		Protocols:         s.protocols,
		Interactive:       true,
		RegisterAllTools:  true,
		History:           append([]provider.Message(nil), s.history...),
		Shortened:         s.shortened,
		ChatID:            s.chat,
		Skills:            slices.Clone(loaded),
		OnEvent:           s.onEvent,
		OnAssistant:       func(text string) { s.emit(AssistantText{Text: text}) },
		OnDelta:           func(d provider.Delta) { s.emit(AssistantDelta{d}) },
		OnTool:            s.onTool(s.goals),
		OnCheckStart:      func(command []string) { s.emit(CheckStarted{Command: command, At: time.Now()}) },
		OnCheck:           func(res verifier.Result) { s.emit(CheckFinished{res}) },
		OnWebContent:      s.onWebContent,
		AskUser:           s.askUser,
		AskCommand:        s.askCommand,
		AskSite:           s.askSite,
		ShowPreview:       s.showPreview,
		KeepShown:         s.keepShown,
		TakeTurn:          s.takeTurn,
	}
	s.emitLocked(GoalStarted{Text: text, ProviderID: s.conn.ProviderID, Model: s.conn.Model})
	if shared != nil {
		s.emitLocked(*shared)
	}
	go s.run(ctx, cfg, slices.Clone(pictures), folder, s.finished)
}

// onEvent passes on the events of the engine. Every goal reads the skills, the design file and
// the secrets again, but the user is told only once in a session what is wrong with one.
func (s *Session) onEvent(ev observability.Event) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if ev.Type == "skill.skipped" || ev.Type == "design.skipped" || ev.Type == "secrets.skipped" {
		if s.skipped[ev.Error] {
			return
		}
		s.skipped[ev.Error] = true
	}
	s.emitLocked(EngineEvent{ev})
}

func (s *Session) onTool(goal int) func(director.ToolActivity) {
	return func(act director.ToolActivity) {
		act.ID = fmt.Sprintf("%d.%s", goal, act.ID)
		s.emit(ToolActivity{act})
	}
}

// runGoal is [director.Run] with pictures, but a panic only ends this goal and not the
// program, which may have other sessions at work.
func (s *Session) runGoal(ctx context.Context, cfg director.Config, pictures []Attachment) (out director.Outcome, err error) {
	defer func() {
		if cause := recover(); cause != nil {
			slog.Error("a goal ended with a panic", "session", cfg.SessionID, "panic", cause, "stack", string(debug.Stack()))
			out = director.Outcome{State: director.StateFailed, Reason: "internal_error", ExitCode: 1}
			err = fmt.Errorf("muxon made a mistake and had to end this goal: %v", cause)
		}
	}()
	if note := s.setUpWorktree(ctx); note != nil {
		cfg.History = append(cfg.History, *note)
	}
	cfg.Pictures = s.takePictures(cfg.Goal, pictures)
	s.syncMockups(ctx)
	defer s.syncMockups(context.WithoutCancel(ctx))
	s.mu.Lock()
	shown := pages{server: s.pages.server, mockup: s.pages.mockup}
	s.mu.Unlock()
	cfg.Mockup = shown.currentMockup()
	return director.Run(ctx, cfg)
}

func (s *Session) run(ctx context.Context, cfg director.Config, pictures []Attachment, folder *claims.Held, finished chan<- struct{}) {
	defer close(finished)
	out, err := s.runGoal(ctx, cfg, pictures)
	folder.Release()
	s.opt.Goals.end()
	done := GoalFinished{Outcome: out}
	if err != nil {
		done.Error = err.Error()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cancel()
	s.cancel = nil
	s.webContent = false
	s.outcome = out
	if out.Changed {
		s.pages.projectChanged(s.goals)
	}
	if len(out.History) > 0 {
		s.history, s.shortened = out.History, out.Shortened
	}
	if out.ChatID != "" {
		s.chat = out.ChatID
	}
	if out.VerifyCommand != "" {
		s.verifyCommand = out.VerifyCommand
	}
	if out.AffectedCommand != "" {
		s.affectedCommand = out.AffectedCommand
	}
	s.affectedDeclined = s.affectedDeclined || out.AffectedDeclined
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

// Close cancels the running goal, waits for it to end, stops the processes and the browser
// and ends every subscription after its last event. The addresses of its pages end too. An
// incognito chat is deleted with its files: [Session.Closing] says whether to ask first.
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
	var stopping sync.WaitGroup
	stopping.Go(s.processes.Close)
	stopping.Go(func() {
		if err := s.browser.Close(); err != nil {
			slog.Warn("could not end the browser", "err", err)
		}
	})
	stopping.Go(func() {
		if err := errors.Join(s.pages.server.Close(), s.pages.others.Close()); err != nil {
			slog.Warn("could not stop the preview server", "err", err)
		}
	})
	stopping.Wait()
	s.discardFolder()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.claim.Release()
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
	if d, ok := ev.(AssistantDelta); ok {
		s.reply = Join(s.reply, d.Delta)
	} else {
		s.events = append(s.events, ev)
	}
	for sub := range s.subscribers {
		sub.push(ev)
	}
}
