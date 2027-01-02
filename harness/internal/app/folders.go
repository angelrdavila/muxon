package app

import (
	"errors"
	"fmt"
	"log/slog"

	"github.com/angelrdavila/muxon/harness/internal/claims"
)

// MaxGoals is how many goals an interface with several sessions runs at once. Each has a
// model at work and may run a build or tests, which share one computer.
const MaxGoals = 6

// Goals counts the goals that sessions run at the same time.
type Goals struct{ slots chan struct{} }

// NewGoals lets the sessions that share it run most goals at once.
func NewGoals(most int) *Goals { return &Goals{slots: make(chan struct{}, most)} }

// TooManyGoalsError is returned by [Session.Send] when no other goal may start now.
type TooManyGoalsError struct{ Most int }

func (e *TooManyGoalsError) Error() string {
	return fmt.Sprintf("%d goals are running, and muxon runs no more at once. Wait for one to end, or stop one", e.Most)
}

// start takes a place for a goal, which end gives back. Without a limit both do nothing.
func (g *Goals) start() error {
	if g == nil {
		return nil
	}
	select {
	case g.slots <- struct{}{}:
		return nil
	default:
		return &TooManyGoalsError{Most: cap(g.slots)}
	}
}

func (g *Goals) end() {
	if g != nil {
		<-g.slots
	}
}

// FolderShared is sent after [GoalStarted] when another session works in the same folder and
// [SessionOptions.ShareFolder] is set.
type FolderShared struct{ With claims.BusyError }

func (FolderShared) sessionEvent() {}

// Describe says it as a warning for the user.
func (e FolderShared) Describe() string {
	return e.With.Error() + " at the same time. The two can overwrite each other's changes and fail each other's tests. A session in a git worktree of its own avoids that"
}

// ClaimSession claims a saved session for [SessionOptions.Claim], so that no other muxon
// program continues it at the same time. It returns [claims.ErrOpen] if one does.
func ClaimSession(workspace, id string) (*claims.Held, error) { return claims.Open(workspace, id) }

// WorkIn claims a folder and a new session for a goal that does not run in a [Session], until
// release is called. shared is set when another session works there.
func WorkIn(at SessionOptions, goal string) (shared *FolderShared, release func()) {
	workspace, id := at.Workspace, at.ID
	held, err := claims.Work(claims.Claim{Folder: workspace, Session: id, Title: title(goal)}, true)
	if busy, ok := errors.AsType[*claims.BusyError](err); ok {
		shared = &FolderShared{With: *busy}
	}
	opened := at.Claim
	if opened == nil {
		opened, err = claims.Open(workspace, id)
		if err != nil {
			slog.Warn("a session that is new is open already", "session", id, "err", err)
		}
	}
	return shared, func() {
		opened.Release()
		held.Release()
	}
}

// work claims the folder for a goal or an undo. shared is set when another session works
// there and share allows that.
func (s *Session) work(name string, share bool) (held *claims.Held, shared *FolderShared, err error) {
	held, err = claims.Work(claims.Claim{Folder: s.opt.Workspace, Session: s.opt.ID, Title: name}, share)
	if busy, ok := errors.AsType[*claims.BusyError](err); ok && held != nil {
		return held, &FolderShared{With: *busy}, nil
	}
	return held, nil, err
}
