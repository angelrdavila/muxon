package app

import (
	"context"
	"strings"
	"time"
	"unicode"

	"github.com/PLACEHOLDER/muxon/harness/internal/db"
)

// titleLength is how many characters of a goal a title has at most.
const titleLength = 80

// SessionFilter says which sessions [Sessions] returns.
type SessionFilter struct {
	Workspace string
	// Limit is how many sessions to return at most. 0 means all of them.
	Limit int
	// Include is the id of a session that is returned even if it is older than the
	// others, such as the one that is open.
	Include string
}

// SessionInfo describes a saved session.
type SessionInfo struct {
	ID string
	// Title is the start of the first goal. It is empty when the conversation has no
	// goal, which is also so after the user cleared it.
	Title string
	// Active is when something last happened in the session.
	Active time.Time
}

// SessionList is a part of the sessions of a workspace, the last used one first.
type SessionList struct {
	Sessions []SessionInfo
	// More is set when the workspace has other sessions than these.
	More bool
}

// Sessions lists the saved sessions of a workspace, whichever interface made them. A
// session is saved when its first goal starts. [Open] continues one of them.
func Sessions(ctx context.Context, f SessionFilter) (SessionList, error) {
	database, err := db.Open()
	if err != nil {
		return SessionList{}, err
	}
	defer func() { _ = database.Close() }()
	query := db.SessionQuery{Workspace: f.Workspace, Include: f.Include}
	if f.Limit > 0 {
		query.Limit = f.Limit + 1
	}
	saved, err := database.Sessions(ctx, query)
	if err != nil {
		return SessionList{}, err
	}
	list := SessionList{More: f.Limit > 0 && len(saved) > f.Limit}
	extra := -1
	if list.More {
		extra = len(saved) - 1
		if saved[extra].SessionID == f.Include {
			extra--
		}
	}
	for i, s := range saved {
		if i != extra {
			list.Sessions = append(list.Sessions, SessionInfo{ID: s.SessionID, Title: title(s.Goal), Active: s.Active})
		}
	}
	return list, nil
}

// Title is the start of the first goal of the conversation, or "" before there is one.
func (s *Session) Title() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, ev := range s.events {
		if goal, ok := ev.(GoalStarted); ok {
			return title(goal.Text)
		}
	}
	return ""
}

// title makes one short line of the first line of goal that has text.
func title(goal string) string {
	for line := range strings.Lines(goal) {
		words := strings.FieldsFunc(line, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) })
		if len(words) == 0 {
			continue
		}
		text := []rune(strings.Join(words, " "))
		if len(text) <= titleLength {
			return string(text)
		}
		return strings.TrimSpace(string(text[:titleLength-1])) + "…"
	}
	return ""
}
