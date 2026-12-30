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
	// Archived asks for the archived sessions instead of the others.
	Archived bool
	// Limit is how many sessions to return at most. 0 means all of them.
	Limit int
	// Include is the id of a session that is returned even if it is older than the
	// others, such as the one that is open. It is not returned if it is archived and the
	// filter asks for the others, or the other way round.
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
	// More is set when the filter matches other sessions than these.
	More bool
	// Archived is how many sessions of the workspace are archived, whether they are
	// listed or not.
	Archived int
}

// Sessions lists the saved sessions of a workspace, whichever interface made them. A
// session is saved when its first goal starts. [Open] continues one of them, also an
// archived one.
func Sessions(ctx context.Context, f SessionFilter) (SessionList, error) {
	database, err := db.Open()
	if err != nil {
		return SessionList{}, err
	}
	defer func() { _ = database.Close() }()
	query := db.SessionQuery{Workspace: f.Workspace, Archived: f.Archived, Include: f.Include}
	if f.Limit > 0 {
		query.Limit = f.Limit + 1
	}
	saved, err := database.Sessions(ctx, query)
	if err != nil {
		return SessionList{}, err
	}
	archived, err := database.CountArchived(ctx, f.Workspace)
	if err != nil {
		return SessionList{}, err
	}
	list := SessionList{More: f.Limit > 0 && len(saved) > f.Limit, Archived: archived}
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

// Archive takes a saved session out of the list of [Sessions]. Nothing is deleted.
// [Restore] brings it back, and so does the next goal in it. A session that still runs a
// goal should be closed first. It returns [db.ErrNoSession] when none is saved with that
// id.
func Archive(ctx context.Context, workspace, id string) error {
	return setArchived(ctx, workspace, id, true)
}

// Restore puts an archived session back into the list of [Sessions].
func Restore(ctx context.Context, workspace, id string) error {
	return setArchived(ctx, workspace, id, false)
}

func setArchived(ctx context.Context, workspace, id string, archived bool) error {
	database, err := db.Open()
	if err != nil {
		return err
	}
	defer func() { _ = database.Close() }()
	return database.SetArchived(ctx, workspace, id, archived)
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
