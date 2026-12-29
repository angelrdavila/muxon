package state

import (
	"cmp"
	"slices"
	"time"

	"github.com/PLACEHOLDER/muxon/harness/internal/app"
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
	// has the open one, if it is archived.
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
	// Deleted is set for a session of which only files are left. It can't be opened.
	Deleted bool
}

// OpenSession is the session that the window shows. Its zero value means that there is
// none.
type OpenSession struct{ Folder, ID, Title string }

// Saved is what was read about the sessions of a project.
type Saved struct {
	// Active are those that are not archived.
	Active, Archived app.SessionList
}

// Projects lists the sessions of each folder that is not collapsed, the last used one
// first. saved holds what was read for a folder, and expanded has the folders whose
// archived sessions are listed. The open session is listed even if it is not saved yet.
func Projects(folders, collapsed []string, saved map[string]Saved, expanded map[string]bool, open OpenSession) []Project {
	projects := make([]Project, len(folders))
	for i, folder := range folders {
		if slices.Contains(collapsed, folder) {
			projects[i] = Project{Folder: folder, Collapsed: true, HidesOpen: open.ID != "" && open.Folder == folder}
			continue
		}
		read, isRead := saved[folder]
		p := Project{
			Folder: folder, Unread: !isRead, Sessions: sessions(read.Active, false), More: read.Active.More,
			Archive: Archive{Count: read.Active.Archived, Expanded: expanded[folder], Sessions: sessions(read.Archived, true), More: read.Archived.More},
		}
		if open.ID != "" && open.Folder == folder && !mark(p.Sessions, open) && !mark(p.Archive.Sessions, open) {
			p.Sessions = slices.Insert(p.Sessions, 0, Session{ID: open.ID, Title: cmp.Or(open.Title, Untitled), Open: true})
		}
		if !p.Archive.Expanded {
			p.Archive.Sessions, p.Archive.More = onlyOpen(p.Archive.Sessions), false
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
		out = append(out, Session{ID: s.ID, Title: title, Archived: archived, Active: s.Active, Deleted: s.Deleted})
	}
	return out
}

// mark marks the open session, and reports whether it is one of sessions.
func mark(sessions []Session, open OpenSession) bool {
	at := slices.IndexFunc(sessions, func(s Session) bool { return s.ID == open.ID })
	if at < 0 {
		return false
	}
	sessions[at].Open, sessions[at].Title = true, cmp.Or(open.Title, Untitled)
	return true
}

func onlyOpen(sessions []Session) []Session {
	for _, s := range sessions {
		if s.Open {
			return []Session{s}
		}
	}
	return nil
}
