package tools

import (
	"fmt"
	"maps"
	"slices"

	"github.com/PLACEHOLDER/muxon/harness/internal/mockup"
	"github.com/PLACEHOLDER/muxon/harness/internal/security"
)

// MaxLooks is how often the model is told to look at a mock-up and improve it before a goal
// ends. The first look counts.
const MaxLooks = 3

// Look is what muxon saw when it opened a page.
type Look struct {
	// Failed is set when the page could not be looked at.
	Failed bool
	// Flaws is how many places have a wrong layout.
	Flaws int
}

// mockupState is how far the review of a mock-up is.
type mockupState struct {
	// revision is when the files of the mock-up last changed, and looks how often it was
	// looked at.
	revision, looks int
}

// mockupReview is what is known about a mock-up that the goal works on.
type mockupReview struct {
	last Look
	// seen is how the mock-up was at the last look.
	seen mockupState
	// asked is for which state the goal was kept from ending.
	asked mockupState
}

// NoteLook records that the model looked at a page of the workspace. It returns how often
// that was in this goal, or 0 for a page that is no mock-up or that the goal did not change.
func (e *Env) NoteLook(path string, look Look) int {
	name := mockup.Name(path)
	revision, changed := e.Workspace.ChangedMockups()[name]
	if name == "" || !changed || e.Session == nil {
		return 0
	}
	if e.Session.reviews == nil {
		e.Session.reviews = map[string]mockupReview{}
	}
	review := e.Session.reviews[name]
	review.last = look
	review.seen = mockupState{revision: revision, looks: review.seen.looks + 1}
	e.Session.reviews[name] = review
	return review.seen.looks
}

// MissingReview returns what the model still has to do with a mock-up that the goal
// changed, before the goal may end, or "". It says so only once for the same state of a
// mock-up, so a model that disagrees, or can't do it, is not kept.
func (e *Env) MissingReview() string {
	changed := e.Workspace.ChangedMockups()
	for _, name := range slices.Sorted(maps.Keys(changed)) {
		review := e.Session.reviews[name]
		now := mockupState{revision: changed[name], looks: review.seen.looks}
		missing := review.missing(mockup.Dir+"/"+name, now)
		if missing == "" || review.asked == now {
			continue
		}
		if e.Session.reviews == nil {
			e.Session.reviews = map[string]mockupReview{}
		}
		review.asked = now
		e.Session.reviews[name] = review
		return missing
	}
	return ""
}

func (r mockupReview) missing(path string, now mockupState) string {
	switch {
	case r.last.Failed:
		return ""
	case r.seen.revision < now.revision:
		return fmt.Sprintf("Not done yet: you did not look at %s after your last change to it. Call preview with its page, then fix what is wrong.", path)
	case r.seen.looks >= MaxLooks:
		return ""
	case r.last.Flaws > 0:
		return fmt.Sprintf("Not done yet: %s still has the layout problems that preview listed. Fix them and call preview again. If one is meant to be like that, end again and tell the user which.", path)
	case r.seen.looks == 1:
		return fmt.Sprintf("Not done yet: you looked at %s once and changed nothing. Write down its three worst faults, as someone who did not make it. Fix those that matter and call preview again. If none matters, end again and tell the user what is still weak.", path)
	}
	return ""
}

// AllowOwnPage lets the model open the site of a page that muxon itself serves on this
// computer without asking the user, for the rest of the session.
func (e *Env) AllowOwnPage(page string) error {
	address, err := security.ParseAddress(page)
	if err != nil {
		return err
	}
	e.Approvals.allow(approvalKey{site: address.Site()})
	return nil
}
