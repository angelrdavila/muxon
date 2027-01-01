package app

import "github.com/angelrdavila/muxon/harness/internal/contextengine"

// designSkill is the built-in skill that says how to write a design file.
const designSkill = "design-file"

// DesignFile returns the path of the project's design file, relative to the workspace, and
// whether it exists.
func (s *Session) DesignFile() (path string, exists bool) {
	design, _ := contextengine.FindDesign(s.opt.Workspace, s.Trusted())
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
// [Session.Send], and also if the settings name a file that can't be used.
func (s *Session) WriteDesign() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.readyLocked(); err != nil {
		return err
	}
	design, err := contextengine.FindDesign(s.opt.Workspace, s.trusted)
	if err != nil {
		return err
	}
	return s.sendLocked(designGoal(design.Path, design.Exists), []string{designSkill}, nil)
}
