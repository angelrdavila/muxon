package app

import (
	"context"

	"github.com/angelrdavila/muxon/harness/internal/checkpoint"
	"github.com/angelrdavila/muxon/harness/internal/git"
)

// Changes returns the files that changed since the session started, whoever changed
// them. It may be called while a goal runs.
func (s *Session) Changes(ctx context.Context) (checkpoint.Changes, error) {
	s.changes.Lock()
	defer s.changes.Unlock()
	return checkpoint.New(s.opt.Workspace, s.opt.ID).Changes(ctx)
}

// patchContext is how many unchanged lines a patch shows around a difference.
const patchContext = 4

// Patch returns the change of a file from [Session.Changes] as a unified diff. The
// errors [checkpoint.ErrBinary] and [checkpoint.ErrTooLarge] say why there is none.
func (s *Session) Patch(ctx context.Context, c checkpoint.Change) (string, error) {
	return checkpoint.New(s.opt.Workspace, s.opt.ID).Patch(ctx, c, patchContext)
}

// Uncommitted compares the workspace with the last commit of its git repository. It
// returns [ErrUntrusted] until the user trusts the workspace, because the settings of a
// repository can name programs that git runs. [git.ErrNoRepository] and
// [git.ErrNotInstalled] say that there is nothing to compare with. So does [ErrNoProject], also
// if the model made a repository: its settings can name programs too, and nobody trusted them.
func (s *Session) Uncommitted(ctx context.Context) (git.Changes, error) {
	if s.opt.NoProject != nil {
		return git.Changes{}, ErrNoProject
	}
	if !s.Trusted() {
		return git.Changes{}, ErrUntrusted
	}
	return git.Uncommitted(ctx, s.opt.Workspace)
}

// UncommittedPatch is [Session.Patch] for a file from [Session.Uncommitted].
func (s *Session) UncommittedPatch(ctx context.Context, found git.Changes, c checkpoint.Change) (string, error) {
	if !s.Trusted() {
		return "", ErrUntrusted
	}
	return found.Patch(ctx, c, patchContext)
}
