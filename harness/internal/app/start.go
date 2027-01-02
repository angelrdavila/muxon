package app

import (
	"cmp"
	"context"
	"errors"
	"fmt"

	"github.com/angelrdavila/muxon/harness/internal/claims"
	"github.com/angelrdavila/muxon/harness/internal/director"
	"github.com/angelrdavila/muxon/harness/internal/skills"
)

// prepared is a goal that can start, with the claims that it needs.
type prepared struct {
	text   string
	skills []string
	// claim is for the session, if it had none. folder is for the goal.
	claim, folder *claims.Held
	shared        *FolderShared
}

// start starts the goal that find returns, which learns whether the skills and settings in the
// workspace count, and how the last goal ended. Everything that reads the workspace happens without the lock of the
// session, because that waits while the drive does not answer. Until then the session is reserved.
func (s *Session) start(ctx context.Context, pictures []Attachment, find func(trusted bool, last director.Outcome) (text string, skills []string, err error)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.readyLocked(); err != nil {
		return err
	}
	s.reserved = true
	// A goal that was cancelled may still have claims until its folder answers.
	before, over := s.preparing, make(chan struct{})
	s.preparing = over
	trusted, last, name, claimed := s.projectTrustedLocked(), s.outcome, s.titleLocked(), s.claim != nil
	s.mu.Unlock()
	giveBack := func(goal prepared, err error) {
		if err == nil {
			s.release(goal)
		}
		close(over)
	}
	goal, err := await(ctx, giveBack, func() (goal prepared, err error) {
		if before != nil {
			<-before
		}
		if goal.text, goal.skills, err = find(trusted, last); err != nil {
			return goal, err
		}
		return s.prepare(ctx, goal, trusted, cmp.Or(name, title(goal.text)), claimed)
	})
	s.mu.Lock()
	s.reserved = false
	if errors.Is(err, errDropped) {
		return ctx.Err()
	}
	if err != nil {
		close(over)
		return err
	}
	if err = ctx.Err(); s.closed {
		err = ErrClosed
	}
	if err != nil {
		go giveBack(goal, nil)
		return err
	}
	s.launchLocked(goal, pictures)
	close(over)
	return nil
}

// errDropped says that what was waited for goes on without anybody who waits for it.
var errDropped = errors.New("nobody waits any more")

// await returns what do returns, or [errDropped] if ctx ends first. Then drop gets the result once
// it is there.
func await[T any](ctx context.Context, drop func(T, error), do func() (T, error)) (T, error) {
	type result struct {
		value T
		err   error
	}
	done := make(chan result, 1)
	go func() {
		value, err := do()
		done <- result{value, err}
	}()
	select {
	case r := <-done:
		return r.value, r.err
	case <-ctx.Done():
		go func() {
			r := <-done
			drop(r.value, r.err)
		}()
		var none T
		return none, errDropped
	}
}

// prepare checks the skills of a goal and claims what it needs. name is for the other sessions. It
// claims nothing once ctx ended, because the claims would be in the way of the next goal.
func (s *Session) prepare(ctx context.Context, goal prepared, trusted bool, name string, claimed bool) (prepared, error) {
	err := s.opt.NoProject.check()
	if err == nil {
		err = skills.Check(s.opt.Workspace, trusted, goal.skills)
	}
	if err = cmp.Or(err, ctx.Err()); err != nil {
		return prepared{}, err
	}
	if !claimed {
		if goal.claim, err = claims.Open(s.opt.Workspace, s.opt.ID); err != nil {
			return prepared{}, err
		}
	}
	if err := s.opt.Goals.start(); err != nil {
		goal.claim.Release()
		return prepared{}, err
	}
	goal.folder, goal.shared, err = s.work(name, s.opt.ShareFolder)
	if err == nil {
		return goal, nil
	}
	s.release(goal)
	instead := "wait for it to end, or stop it"
	if CanHaveWorktree(s.opt.Workspace) {
		instead += ", or start a new session in a worktree"
	}
	return prepared{}, fmt.Errorf("%w. Two goals in one folder would overwrite each other's changes, so %s", err, instead)
}

// release gives back what a goal has that does not start.
func (s *Session) release(goal prepared) {
	goal.folder.Release()
	goal.claim.Release()
	s.opt.Goals.end()
}
