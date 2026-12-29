package app

import (
	"context"

	"github.com/PLACEHOLDER/muxon/harness/internal/checkpoint"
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
