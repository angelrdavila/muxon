package state

import (
	"cmp"
	"slices"
	"time"

	"github.com/angelrdavila/muxon/harness/internal/app"
)

const (
	// Untitled is the title of a session without a goal.
	Untitled = "New session"
	// Leftover is the title of a session that is deleted, except for some of its files.
	Leftover = "Deleted, files left"
)

// Project is a project in the sidebar.
type Project struct {
	Folder string
	// Collapsed is set when the sessions are hidden. Sessions is empty then.
	Collapsed bool
	// HidesOpen is set when the open session is one of the hidden ones.
	HidesOpen bool
	// Hidden is the most urgent activity of the hidden sessions.
	Hidden Activity
	// Unread is set until the saved sessions are read. Sessions is not complete then.
	Unread   bool
	Sessions []Session
	// More is set when the project has older sessions that are not listed.
	More    bool
	Archive Archive
}

// Archive is what the sidebar shows of the archived sessions of a [Project].
type Archive struct {
	// Count is how many sessions are archived.
	Count int
	// Expanded is set while the archived sessions are listed. Otherwise Sessions only
	// has those that are live.
	Expanded bool
	Sessions []Session
	// More is set when older archived sessions are not listed.
	More bool
}

// Session is a session of a [Project].
type Session struct {
	ID       string
	Title    string
	Archived bool
	// Active is when it was last used. It is zero for a session that is not saved yet.
	Active time.Time
	// Open is set for the session that the window shows.
	Open bool
	// Activity is what the session does, also while the window shows another one.
	Activity Activity
	// Deleted is set for a session of which only files are left. It can't be opened.
	Deleted bool
	// Worktree and Branch say where it works. They are empty if that is the project itself.
	Worktree, Branch string
}

// Activity is what a live session does. A higher one is more urgent for the user.
type Activity int

// What a live session does.
const (
	Idle Activity = iota
	// HasProcesses means that programs of the session run in the background, or its browser.
	HasProcesses
	// Works means that a goal runs.
	Works
	// HasEnded means that a goal ended and the user has not looked at the session since.
	HasEnded
	// WaitsForUser means that a goal waits for an answer or a decision.
	WaitsForUser
)

// LiveSession is a session that the app has open, in the window or in the background.
type LiveSession struct {
	Folder, ID, Title string
	// Open is set for the one that the window shows.
	Open     bool
	Activity Activity
	// Worktree and Branch are those of [Session].
	Worktree, Branch string
}

// Saved is what was read about the sessions of a project.
type Saved struct {
	// Active are those that are not archived.
	Active, Archived app.SessionList
}

// Projects lists the sessions of each folder that is not collapsed, the last used one
// first. saved holds what was read for a folder, and expanded has the folders whose
// archived sessions are listed. The live sessions are listed even if they are not saved yet.
func Projects(folders, collapsed []string, saved map[string]Saved, expanded map[string]bool, live []LiveSession) []Project {
	projects := make([]Project, len(folders))
	for i, folder := range folders {
		if slices.Contains(collapsed, folder) {
			projects[i] = Project{Folder: folder, Collapsed: true}
			for _, s := range live {
				if s.Folder == folder {
					projects[i].HidesOpen = projects[i].HidesOpen || s.Open
					projects[i].Hidden = max(projects[i].Hidden, s.Activity)
				}
			}
			continue
		}
		read, isRead := saved[folder]
		p := Project{
			Folder: folder, Unread: !isRead, Sessions: sessions(read.Active, false), More: read.Active.More,
			Archive: Archive{Count: read.Active.Archived, Expanded: expanded[folder], Sessions: sessions(read.Archived, true), More: read.Archived.More},
		}
		for _, s := range live {
			if s.Folder == folder && !mark(p.Sessions, s) && !mark(p.Archive.Sessions, s) {
				p.Sessions = slices.Insert(p.Sessions, 0, Session{ID: s.ID, Title: cmp.Or(s.Title, Untitled), Open: s.Open, Activity: s.Activity, Worktree: s.Worktree, Branch: s.Branch})
			}
		}
		if !p.Archive.Expanded {
			p.Archive.Sessions, p.Archive.More = onlyLive(p.Archive.Sessions, live), false
		}
		projects[i] = p
	}
	return projects
}

func sessions(list app.SessionList, archived bool) []Session {
	var out []Session
	for _, s := range list.Sessions {
		title := cmp.Or(s.Title, Untitled)
		if s.Deleted {
			title = Leftover
		}
		out = append(out, Session{ID: s.ID, Title: title, Archived: archived, Active: s.Active, Deleted: s.Deleted, Worktree: s.Folder, Branch: s.Branch})
	}
	return out
}

// mark says in sessions what a live one does, and reports whether it is one of them.
func mark(sessions []Session, live LiveSession) bool {
	at := slices.IndexFunc(sessions, func(s Session) bool { return s.ID == live.ID })
	if at < 0 {
		return false
	}
	s := &sessions[at]
	s.Open, s.Activity, s.Title = live.Open, live.Activity, cmp.Or(live.Title, Untitled)
	return true
}

// onlyLive returns those of sessions that are live.
func onlyLive(sessions []Session, live []LiveSession) []Session {
	var out []Session
	for _, s := range sessions {
		if slices.ContainsFunc(live, func(l LiveSession) bool { return l.ID == s.ID }) {
			out = append(out, s)
		}
	}
	return out
}
