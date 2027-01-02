package claims

import (
	"errors"
	"path/filepath"
	"strings"
	"time"

	"github.com/angelrdavila/muxon/harness/internal/reach"
)

// comparison remembers how the folders of other claims relate to the one of a new claim. To find
// that out takes long if one of them is on a drive that does not answer, so it must not happen
// while other sessions and programs wait for their turn.
type comparison struct {
	own     string
	related func(own, other string) bool
	answers map[string]bool
}

// unknownError says that the folder has to be compared before a claim can be made.
type unknownError struct{ folder string }

func (e *unknownError) Error() string { return "not compared yet: " + e.folder }

func newComparison(own string, related func(own, other string) bool) *comparison {
	return &comparison{own: own, related: related, answers: map[string]bool{}}
}

// with reports whether other is related, or returns an [unknownError].
func (c *comparison) with(other string) (bool, error) {
	if related, ok := c.answers[other]; ok || other == c.own {
		return related || other == c.own, nil
	}
	return false, &unknownError{folder: other}
}

// learn compares the folder that err asks for, and reports whether it asks for one. A folder that
// does not answer in time is compared by what muxon remembers of it.
func (c *comparison) learn(err error) bool {
	unknown, ok := errors.AsType[*unknownError](err)
	if !ok {
		return false
	}
	answer := make(chan bool, 1)
	go func() { answer <- c.related(c.own, unknown.folder) }()
	select {
	case c.answers[unknown.folder] = <-answer:
	case <-time.After(reach.Patience):
		c.answers[unknown.folder] = remembered(c.own, unknown.folder)
	}
	return true
}

// remembered is [Overlap] without asking the system.
func remembered(a, b string) bool {
	if reach.Same(a, b) {
		return true
	}
	a, b = reach.Resolved(a)+string(filepath.Separator), reach.Resolved(b)+string(filepath.Separator)
	return strings.HasPrefix(a, b) || strings.HasPrefix(b, a)
}
