package app

import (
	"context"

	"github.com/angelrdavila/muxon/harness/internal/contextengine"
	"github.com/angelrdavila/muxon/harness/internal/director"
)

// designSkill is the built-in skill that says how to write a design file.
const designSkill = "design-file"

// DesignFile returns the path of the project's design file, relative to the workspace, and
// whether it exists.
func (s *Session) DesignFile() (path string, exists bool) {
	s.mu.Lock()
	trusted := s.projectTrustedLocked()
	s.mu.Unlock()
	design, _ := contextengine.FindDesign(s.opt.Workspace, trusted)
	return design.Path, design.Exists
}

// DesignGoal is the goal that [Session.WriteDesign] sends now. It is short enough to name
// a button.
func (s *Session) DesignGoal() string {
	return designGoal(s.DesignFile())
}

func designGoal(path string, exists bool) string {
	if exists {
		return "Update " + path
	}
	return "Write " + path
}

// WriteDesign starts the goal that writes or updates the design file. It fails like
// [Session.Send], and also if the settings name a file that can't be used. A chat without a
// project has no such file, and gets [ErrNoProject].
func (s *Session) WriteDesign() error { return s.WriteDesignContext(context.Background()) }

// WriteDesignContext is WriteDesign with the ctx of [Session.SendPicturesContext].
func (s *Session) WriteDesignContext(ctx context.Context) error {
	return s.start(ctx, nil, func(trusted bool, _ director.Outcome) (string, []string, error) {
		if s.opt.NoProject != nil {
			return "", nil, ErrNoProject
		}
		design, err := contextengine.FindDesign(s.opt.Workspace, trusted)
		return designGoal(design.Path, design.Exists), []string{designSkill}, err
	})
}
