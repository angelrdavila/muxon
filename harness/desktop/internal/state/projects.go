package state

import (
	"slices"
	"time"

	"github.com/PLACEHOLDER/muxon/harness/internal/app"
)

// Untitled is the title of a session without a goal.
const Untitled = "New session"

// Project is a project in the sidebar.
type Project struct {
	Folder   string
	Sessions []Session
	// More is set when the project has older sessions that are not listed.
	More bool
}

// Session is a session of a [Project].
type Session struct {
	ID    string
	Title string
	// Active is when it was last used. It is zero for a session that is not saved yet.
	Active time.Time
	// Open is set for the session that the window shows.
	Open bool
}

// OpenSession is the session that the window shows. Its zero value means that there is
// none.
type OpenSession struct{ Folder, ID, Title string }

// Projects lists the sessions of each folder, the last used one first. saved holds what
// was read for a folder. The open session is listed even if it is not saved yet.
func Projects(folders []string, saved map[string]app.SessionList, open OpenSession) []Project {
	projects := make([]Project, len(folders))
	for i, folder := range folders {
		list := saved[folder]
		p := Project{Folder: folder, More: list.More}
		for _, s := range list.Sessions {
			p.Sessions = append(p.Sessions, Session{ID: s.ID, Title: s.Title, Active: s.Active})
		}
		if open.ID != "" && open.Folder == folder {
			at := slices.IndexFunc(p.Sessions, func(s Session) bool { return s.ID == open.ID })
			if at < 0 {
				p.Sessions = slices.Insert(p.Sessions, 0, Session{ID: open.ID})
				at = 0
			}
			p.Sessions[at].Open, p.Sessions[at].Title = true, open.Title
		}
		for j := range p.Sessions {
			if p.Sessions[j].Title == "" {
				p.Sessions[j].Title = Untitled
			}
		}
		projects[i] = p
	}
	return projects
}
