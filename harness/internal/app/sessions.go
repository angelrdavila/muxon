package app

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/angelrdavila/muxon/harness/internal/db"
	"github.com/angelrdavila/muxon/harness/internal/session"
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
	// Include are the ids of sessions that are returned even if they are older than the
	// others, or more than Limit, such as those that are open. One is not returned if it is
	// archived and the filter asks for the others, or the other way round.
	Include []string
	// Remembered is for a workspace at which the caller looks with [reach.Look]. Then it is not
	// asked again where its links lead, which waits if it can't be reached.
	Remembered bool
}

// SessionInfo describes a saved session.
type SessionInfo struct {
	ID string
	// Title is the start of the first goal. It is empty when the conversation has no
	// goal, which is also so after the user cleared it.
	Title string
	// Active is when something last happened in the session.
	Active time.Time
	// Deleted is set for a session that [Delete] could not remove completely. It has no
	// conversation any more, and [Open] refuses it.
	Deleted bool
	// Folder and Branch are those of the worktree that the session works in. They are empty
	// if it works in the project itself.
	Folder, Branch string
	// Project is the folder of the project that lists the session.
	Project string
	// Archived is set for a session that [Archive] took out of the list.
	Archived bool
}

func sessionInfo(s db.SavedSession) SessionInfo {
	return SessionInfo{
		ID: s.SessionID, Title: title(s.Goal), Active: s.Active, Deleted: s.Deleted,
		Folder: s.Folder, Branch: s.Branch, Project: s.Project, Archived: s.Archived,
	}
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

// Sessions lists the saved sessions of a workspace, whichever interface made them, also those
// that work in a worktree of it. A session is saved when its first goal starts. [Open]
// continues one of them, also an archived one.
func Sessions(ctx context.Context, f SessionFilter) (SessionList, error) {
	database, err := db.Open()
	if err != nil {
		return SessionList{}, err
	}
	defer func() { _ = database.Close() }()
	query := db.SessionQuery{Workspace: f.Workspace, Archived: f.Archived, Include: f.Include, Remembered: f.Remembered}
	limit := max(f.Limit, len(f.Include))
	if f.Limit > 0 {
		query.Limit = limit + 1
	}
	saved, err := database.Sessions(ctx, query)
	if err != nil {
		return SessionList{}, err
	}
	archived, err := database.CountArchived(ctx, query)
	if err != nil {
		return SessionList{}, err
	}
	list := SessionList{More: f.Limit > 0 && len(saved) > limit, Archived: archived}
	extra := -1
	if list.More {
		extra = len(saved) - 1
		for slices.Contains(f.Include, saved[extra].SessionID) {
			extra--
		}
	}
	for i, s := range saved {
		if i != extra {
			list.Sessions = append(list.Sessions, sessionInfo(s))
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
	folder, err := workspaceOf(ctx, database, workspace, id)
	if err != nil {
		return err
	}
	return database.SetArchived(ctx, folder, id, archived)
}

// LeftError says what [Delete] could not remove.
type LeftError struct{ Err error }

func (e *LeftError) Error() string {
	return "the conversation is deleted, but not all files of the session: " + e.Err.Error()
}

func (e *LeftError) Unwrap() error { return e.Err }

// Delete removes a saved session for good: its conversation, and what it has in the
// project, such as its trace and undo history. The other files of the project stay as
// they are, and so does the worktree that the session works in, with its branch. A session that
// runs a goal should be closed first. A chat without a project goes with its folder and every
// file in it: [ChatFiles] says for a question what that is. One that another program has open is
// refused with [claims.ErrOpen].
//
// The files go first and the conversation last, so that a session of which something is
// left is still listed. When files can't be removed, the conversation is deleted all the
// same and the error is a [LeftError]. Then the caller can try again, or use
// [DeleteWithoutFiles]. It returns [db.ErrNoSession] when none is saved with that id, and
// does not look for files then.
func Delete(ctx context.Context, workspace, id string) error {
	if err := session.CheckID(id); err != nil {
		return err
	}
	database, err := db.Open()
	if err != nil {
		return err
	}
	defer func() { _ = database.Close() }()
	workspace, err = workspaceOf(ctx, database, workspace, id)
	if err != nil {
		return err
	}
	chat, err := database.IsChatFolder(ctx, workspace)
	if err != nil {
		return err
	}
	remove, forget := func() error { return session.Delete(ctx, workspace, id) }, func() error { return nil }
	if chat {
		claim, err := ClaimSession(workspace, id)
		if err != nil {
			return err
		}
		defer claim.Release()
		folder := &ChatFolder{Folder: workspace, id: id}
		remove = func() error { return folder.removeFiles(ctx, database) }
		forget = func() error { return database.RemoveChatFolder(ctx, workspace) }
	}
	left := remove()
	if left == nil {
		return errors.Join(database.Delete(ctx, workspace, id), forget())
	}
	if err := database.Empty(ctx, workspace, id); err != nil {
		return errors.Join(err, left)
	}
	return &LeftError{Err: left}
}

// DeleteWithoutFiles removes a session from the database only. It is for one whose files
// [Delete] can't remove.
func DeleteWithoutFiles(ctx context.Context, workspace, id string) error {
	database, err := db.Open()
	if err != nil {
		return err
	}
	defer func() { _ = database.Close() }()
	folder, err := workspaceOf(ctx, database, workspace, id)
	if err != nil {
		return err
	}
	return database.Delete(ctx, folder, id)
}

// Title is the start of the first goal of the conversation, or "" before there is one.
func (s *Session) Title() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.titleLocked()
}

func (s *Session) titleLocked() string {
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
