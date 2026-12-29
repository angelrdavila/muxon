package state

import (
	"reflect"
	"testing"
	"time"

	"github.com/PLACEHOLDER/muxon/harness/internal/app"
)

func TestProjects(t *testing.T) {
	t.Parallel()
	now := time.Now()
	folders := []string{"a", "b"}
	saved := map[string]Saved{
		"a": {
			Active:   app.SessionList{More: true, Archived: 3, Sessions: []app.SessionInfo{{ID: "2", Title: "two", Active: now}, {ID: "1", Active: now.Add(-time.Hour)}}},
			Archived: app.SessionList{More: true, Archived: 3, Sessions: []app.SessionInfo{{ID: "5", Title: "five", Active: now}, {ID: "4", Active: now}}},
		},
		"gone": {Active: app.SessionList{Sessions: []app.SessionInfo{{ID: "9", Title: "not listed"}}}},
	}
	two, one := Session{ID: "2", Title: "two", Active: now}, Session{ID: "1", Title: Untitled, Active: now.Add(-time.Hour)}
	five, four := Session{ID: "5", Title: "five", Archived: true, Active: now}, Session{ID: "4", Title: Untitled, Archived: true, Active: now}
	opened := func(s Session, title string) Session {
		s.Open, s.Title = true, title
		return s
	}
	collapsed, all := Archive{Count: 3}, Archive{Count: 3, Expanded: true, More: true, Sessions: []Session{five, four}}
	tests := []struct {
		name     string
		open     OpenSession
		expanded string
		a, b     []Session
		archive  Archive
	}{
		{"none is open", OpenSession{}, "", []Session{two, one}, nil, collapsed},
		{"a saved one", OpenSession{"a", "1", "one"}, "", []Session{two, opened(one, "one")}, nil, collapsed},
		{"a new one", OpenSession{"a", "3", ""}, "", []Session{{ID: "3", Title: Untitled, Open: true}, two, one}, nil, collapsed},
		{"one with its first goal", OpenSession{"b", "2", "same id"}, "", []Session{two, one}, []Session{{ID: "2", Title: "same id", Open: true}}, collapsed},
		{"one of a project that is not listed", OpenSession{"c", "3", "three"}, "", []Session{two, one}, nil, collapsed},
		{"with the archived ones", OpenSession{"a", "1", "one"}, "a", []Session{two, opened(one, "one")}, nil, all},
		{"the archived ones of another project", OpenSession{}, "b", []Session{two, one}, nil, collapsed},
		{"an archived one", OpenSession{"a", "4", ""}, "a", []Session{two, one}, nil,
			Archive{Count: 3, Expanded: true, More: true, Sessions: []Session{five, opened(four, Untitled)}}},
		{"an archived one while they are hidden", OpenSession{"a", "5", "five"}, "", []Session{two, one}, nil,
			Archive{Count: 3, Sessions: []Session{opened(five, "five")}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			want := []Project{{Folder: "a", More: true, Sessions: tt.a, Archive: tt.archive}, {Folder: "b", Unread: true, Sessions: tt.b, Archive: Archive{Expanded: tt.expanded == "b"}}}
			if got := Projects(folders, nil, saved, map[string]bool{tt.expanded: true}, tt.open); !reflect.DeepEqual(got, want) {
				t.Errorf("Projects() = %+v, want %+v", got, want)
			}
			want[0] = Project{Folder: "a", Collapsed: true, HidesOpen: tt.open.Folder == "a"}
			if got := Projects(folders, []string{"a", "gone"}, saved, map[string]bool{tt.expanded: true}, tt.open); !reflect.DeepEqual(got, want) {
				t.Errorf("with a collapsed, Projects() = %+v, want %+v", got, want)
			}
		})
	}
	if saved["a"].Active.Sessions[1].Title != "" {
		t.Error("Projects() changed what was read")
	}
}

func TestProjectsNameWhatIsLeftOfASession(t *testing.T) {
	t.Parallel()
	left := app.SessionList{Archived: 1, Sessions: []app.SessionInfo{{ID: "1", Deleted: true}}}
	got := Projects([]string{"a"}, nil, map[string]Saved{"a": {Active: left, Archived: left}}, map[string]bool{"a": true}, OpenSession{})
	want := []Project{{
		Folder: "a", Sessions: []Session{{ID: "1", Title: Leftover, Deleted: true}},
		Archive: Archive{Count: 1, Expanded: true, Sessions: []Session{{ID: "1", Title: Leftover, Archived: true, Deleted: true}}},
	}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Projects() = %+v, want %+v", got, want)
	}
}
