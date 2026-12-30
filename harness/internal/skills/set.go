package skills

import (
	"errors"
	"fmt"
	"slices"
)

// MaxLoaded is how many skills one goal can load.
const MaxLoaded = 2

// Set holds the skills that one goal may use, and the ones it has loaded. They stay loaded
// until the goal ends. It is not safe for concurrent use.
type Set struct {
	all    []Skill
	loaded []Skill
	room   func() int
}

// NewSet returns a set with nothing loaded. room returns how many bytes the bodies of the
// loaded skills may have together. Nil means that there is no limit.
func NewSet(all []Skill, room func() int) *Set { return &Set{all: all, room: room} }

// All returns the skills that the goal may use.
func (s *Set) All() []Skill { return s.all }

// Loaded returns the loaded skills, oldest first.
func (s *Set) Loaded() []Skill { return s.loaded }

// Load loads the skill with that name. Loading it again changes nothing.
func (s *Set) Load(name string) (Skill, error) {
	named := func(skill Skill) bool { return key(skill.Name) == key(name) }
	at := slices.IndexFunc(s.all, named)
	if at < 0 {
		if len(s.all) == 0 {
			return Skill{}, fmt.Errorf("unknown skill %q: there are no skills", name)
		}
		return Skill{}, fmt.Errorf("unknown skill %q; the skills are: %s", name, names(s.all))
	}
	skill := s.all[at]
	if slices.ContainsFunc(s.loaded, named) {
		return skill, nil
	}
	if len(s.loaded) >= MaxLoaded {
		return Skill{}, fmt.Errorf("skill %q not loaded: a goal can load %d, and has loaded %s", skill.Name, MaxLoaded, names(s.loaded))
	}
	if s.room != nil {
		left := s.room()
		for _, other := range s.loaded {
			left -= len(other.Body)
		}
		if len(skill.Body) > left {
			return Skill{}, fmt.Errorf("skill %q not loaded: it has %d bytes, and the context window of this model leaves %d for it", skill.Name, len(skill.Body), max(left, 0))
		}
	}
	s.loaded = append(slices.Clip(s.loaded), skill)
	return skill, nil
}

// Check returns why a goal can't start with the named skills loaded, or nil if it can. It
// can't know whether they fit the model.
func Check(workspaceRoot string, trusted bool, wanted []string) error {
	if len(wanted) == 0 {
		return nil
	}
	all, problems := Load(workspaceRoot, trusted)
	set := NewSet(all, nil)
	for _, name := range wanted {
		if _, err := set.Load(name); err != nil {
			return errors.Join(append([]error{err}, problems...)...)
		}
	}
	return nil
}
