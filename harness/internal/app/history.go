package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/angelrdavila/muxon/harness/internal/contextengine"
	"github.com/angelrdavila/muxon/harness/internal/director"
	"github.com/angelrdavila/muxon/harness/internal/provider"
	"github.com/angelrdavila/muxon/harness/internal/session"
	"github.com/angelrdavila/muxon/harness/internal/tools"
)

// ContinueText is the goal that [Session.Continue] sends.
const ContinueText = "Continue the previous task from where you left off."

// ErrNothingToContinue is returned by [Session.Continue] when the last goal did
// not stop early.
var ErrNothingToContinue = errors.New("nothing to continue")

// LoadPast reads a saved session to continue it with [SessionOptions.Past]. [FindSession]
// says in which workspace it is. An empty id means the newest session of the workspace. It
// returns the session's id.
// The conversation is in the database, so a session whose folder is gone, for example
// because it was idle for long, can still be continued. One that the user deleted can't,
// also if files of it are left: see [director.ErrDeleted].
func LoadPast(workspace, id string) (string, director.PastSession, error) {
	if id == "" {
		var err error
		if id, err = newestSession(workspace); err != nil {
			return "", director.PastSession{}, err
		}
	}
	major, err := session.MajorSchema(tracePath(workspace, id))
	gone := errors.Is(err, fs.ErrNotExist)
	if err != nil && !gone {
		return "", director.PastSession{}, err
	}
	if major > 1 {
		return "", director.PastSession{}, &NewerSessionError{Schema: major}
	}
	past, err := director.LoadSession(workspace, id)
	if err == nil && gone && len(past.Messages) == 0 && past.State == "" {
		err = fmt.Errorf("no session %q is saved for %s", id, workspace)
	}
	return id, past, err
}

// NewerSessionError means that a newer muxon wrote the session.
type NewerSessionError struct{ Schema int }

func (e *NewerSessionError) Error() string {
	return fmt.Sprintf("trace schema %d needs a newer muxon", e.Schema)
}

// newestSession relies on session ids that sort by the time they were made.
func newestSession(workspace string) (string, error) {
	entries, err := os.ReadDir(filepath.Join(workspace, ".muxon", "sessions"))
	if err != nil {
		return "", err
	}
	newest := ""
	for _, e := range entries {
		if e.IsDir() {
			newest = max(newest, e.Name())
		}
	}
	if newest == "" {
		return "", errors.New("no sessions")
	}
	return newest, nil
}

func tracePath(workspace, id string) string {
	return filepath.Join(workspace, ".muxon", "sessions", id, "trace.jsonl")
}

// TracePath is where the session's trace is written once a goal runs.
func (s *Session) TracePath() string { return tracePath(s.opt.Workspace, s.opt.ID) }

// resultOf returns the result of a call from the messages after it. The calls of models
// without tool calls of their own all have the same id, so it looks no further than the next
// message of the model.
func resultOf(id string, after []director.PastMessage) provider.Message {
	for _, msg := range after {
		if msg.Role == "assistant" {
			break
		}
		if msg.Role == "tool" && msg.ToolCallID == id {
			return msg.Message
		}
	}
	return provider.Message{}
}

// skillOf returns the name of the skill that a tool call loaded, or "".
func skillOf(call provider.ToolCall) string {
	var args toolArgs
	if call.Name != "skill" || json.Unmarshal(call.Arguments, &args) != nil {
		return ""
	}
	return args.Name
}

// restore puts a saved conversation into a new session. The events show it like a
// conversation that just happened.
func (s *Session) restore(past director.PastSession) {
	s.chat = past.ChatID
	if len(past.Messages) == 0 {
		return
	}
	calls, goal := 0, 0
	var loaded []string
	for i, msg := range past.Messages {
		s.history = append(s.history, msg.Message)
		text := strings.TrimSpace(msg.Content)
		switch {
		case msg.Role == "user" && !msg.FromHarness:
			goal--
			loaded = nil
			s.events = append(s.events, GoalStarted{Text: text})
			if len(msg.Images) > 0 {
				s.events = append(s.events, GoalPictures{Images: msg.Images})
			}
		case msg.Role == "assistant" && text != "":
			s.events = append(s.events, AssistantText{Text: text})
		}
		for _, call := range msg.ToolCalls {
			calls++
			result := resultOf(call.ID, past.Messages[i+1:])
			s.events = append(s.events, ToolActivity{director.ToolActivity{
				ID: fmt.Sprintf("0.%d", calls), Name: call.Name, Args: call.Arguments, Done: true, OK: true, Output: result.Content, Images: result.Images,
			}})
			if name := skillOf(call); name != "" {
				loaded = append(loaded, name)
			}
			if page, ok := s.pages.restoreCall(call, goal); ok {
				s.events = append(s.events, page)
			}
		}
	}
	if past.Context.ContextTokens() > 0 {
		s.events = append(s.events, ContextRestored{past.Context})
	}
	s.outcome = director.Outcome{State: past.State}
	if past.State == "" {
		s.outcome = director.Outcome{State: director.StatePaused, Reason: "interrupted"}
	}
	s.outcome.Skills = loaded
}

// History returns the conversation as the model sees it.
func (s *Session) History() []provider.Message {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]provider.Message(nil), s.history...)
}

// LastOutcome is how the last goal ended. It is empty before the first one.
func (s *Session) LastOutcome() director.Outcome {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.outcome
}

// CanContinue reports whether the last goal stopped early, so that
// [Session.Continue] can take it up again.
func (s *Session) CanContinue() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.canContinueLocked()
}

func (s *Session) canContinueLocked() bool {
	return !s.busyLocked() && (s.outcome.State == director.StatePaused || s.outcome.State == director.StateFailed)
}

// Continue takes up a goal that stopped early, with the skills that it had loaded.
func (s *Session) Continue() error {
	if !s.CanContinue() {
		return ErrNothingToContinue
	}
	return s.start(context.Background(), nil, func(trusted bool, last director.Outcome) (string, []string, error) {
		return ContinueText, s.unfinishedSkills(trusted, last), nil
	})
}

// NextUndo returns what [Session.Undo] would do now, without the folder that keeps the undone
// versions. It changes nothing. It returns [checkpoint.ErrNone] when there is nothing to undo
// and [ErrBusy] while a goal runs. It does not look for other sessions that work in the folder.
func (s *Session) NextUndo() (tools.UndoResult, error) {
	s.mu.Lock()
	closed, busy := s.closed, s.busyLocked()
	s.mu.Unlock()
	switch {
	case closed:
		return tools.UndoResult{}, ErrClosed
	case busy:
		return tools.UndoResult{}, ErrBusy
	}
	return director.NextUndo(s.opt.Workspace, s.opt.ID)
}

// Undo reverts the newest batch of file changes and tells the model. It returns
// [checkpoint.ErrNone] when there is none, [ErrBusy] while a goal runs and a
// [claims.BusyError] while another session works in the folder.
func (s *Session) Undo() (director.UndoResult, error) {
	if err := s.reserve(); err != nil {
		return director.UndoResult{}, err
	}
	var res director.UndoResult
	folder, _, err := s.work(s.Title(), false)
	if err == nil {
		res, err = director.Undo(s.opt.Workspace, s.opt.ID)
		s.syncMockups(context.Background())
		folder.Release()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.reserved = false
	if err == nil && len(res.Restored) > 0 {
		s.history = append(append([]provider.Message(nil), s.history...), res.Note)
	}
	return res, err
}

// Clear starts the conversation over. An error means that a later resume brings
// the old one back, or [ErrBusy] that nothing was cleared.
func (s *Session) Clear() error {
	if err := s.reserve(); err != nil {
		return err
	}
	s.mu.Lock()
	saved := len(s.history) > 0
	s.history, s.shortened, s.chat = nil, contextengine.Shortened{}, ""
	s.events, s.outcome, s.escalate = s.opening(), director.Outcome{}, ""
	s.pages.shown, s.pages.mockup = nil, ""
	s.mu.Unlock()
	var err error
	if saved {
		err = director.ClearSession(s.opt.Workspace, s.opt.ID)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.reserved = false
	return err
}

// reserve keeps goals from starting until reserved is reset.
func (s *Session) reserve() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch {
	case s.closed:
		return ErrClosed
	case s.busyLocked():
		return ErrBusy
	}
	s.reserved = true
	return nil
}

func (s *Session) busyLocked() bool { return s.cancel != nil || s.reserved }
