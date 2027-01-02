package state

import (
	"reflect"
	"testing"
	"time"

	"github.com/angelrdavila/muxon/harness/internal/app"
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
		open     []LiveSession
		expanded string
		a, b     []Session
		archive  Archive
	}{
		{"none is open", nil, "", []Session{two, one}, nil, collapsed},
		{"a saved one", []LiveSession{{Folder: "a", ID: "1", Title: "one", Open: true}}, "", []Session{two, opened(one, "one")}, nil, collapsed},
		{"a new one in a worktree", []LiveSession{{Folder: "a", ID: "3", Worktree: "/w", Branch: "zorp"}}, "", []Session{{ID: "3", Title: Untitled, Worktree: "/w", Branch: "zorp"}, two, one}, nil, collapsed},
		{"a new one", []LiveSession{{Folder: "a", ID: "3", Title: "", Open: true}}, "", []Session{{ID: "3", Title: Untitled, Open: true}, two, one}, nil, collapsed},
		{"one with its first goal", []LiveSession{{Folder: "b", ID: "2", Title: "same id", Open: true}}, "", []Session{two, one}, []Session{{ID: "2", Title: "same id", Open: true}}, collapsed},
		{"one of a project that is not listed", []LiveSession{{Folder: "c", ID: "3", Title: "three", Open: true}}, "", []Session{two, one}, nil, collapsed},
		{"with the archived ones", []LiveSession{{Folder: "a", ID: "1", Title: "one", Open: true}}, "a", []Session{two, opened(one, "one")}, nil, all},
		{"the archived ones of another project", nil, "b", []Session{two, one}, nil, collapsed},
		{
			"an archived one",
			[]LiveSession{{Folder: "a", ID: "4", Title: "", Open: true}},
			"a",
			[]Session{two, one},
			nil,
			Archive{Count: 3, Expanded: true, More: true, Sessions: []Session{five, opened(four, Untitled)}},
		},
		{
			"an archived one while they are hidden",
			[]LiveSession{{Folder: "a", ID: "5", Title: "five", Open: true}},
			"",
			[]Session{two, one},
			nil,
			Archive{Count: 3, Sessions: []Session{opened(five, "five")}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			want := []Project{{Folder: "a", More: true, Sessions: tt.a, Archive: tt.archive}, {Folder: "b", Unread: true, Sessions: tt.b, Archive: Archive{Expanded: tt.expanded == "b"}}}
			if got := Projects(folders, nil, saved, map[string]bool{tt.expanded: true}, tt.open); !reflect.DeepEqual(got, want) {
				t.Errorf("Projects() = %+v, want %+v", got, want)
			}
			want[0] = Project{Folder: "a", Collapsed: true, HidesOpen: tt.open != nil && tt.open[0].Folder == "a" && tt.open[0].Open}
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
	got := Projects([]string{"a"}, nil, map[string]Saved{"a": {Active: left, Archived: left}}, map[string]bool{"a": true}, nil)
	want := []Project{{
		Folder: "a", Sessions: []Session{{ID: "1", Title: Leftover, Deleted: true}},
		Archive: Archive{Count: 1, Expanded: true, Sessions: []Session{{ID: "1", Title: Leftover, Archived: true, Deleted: true}}},
	}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Projects() = %+v, want %+v", got, want)
	}
}

func TestProjectsWithSeveralLiveSessions(t *testing.T) {
	t.Parallel()
	saved := map[string]Saved{"a": {
		Active:   app.SessionList{Archived: 2, Sessions: []app.SessionInfo{{ID: "2", Title: "two"}, {ID: "1", Title: "one"}}},
		Archived: app.SessionList{Sessions: []app.SessionInfo{{ID: "5", Title: "five"}, {ID: "4", Title: "four"}}},
	}}
	live := []LiveSession{
		{Folder: "a", ID: "1", Title: "one", Open: false, Activity: Works}, {Folder: "a", ID: "5", Title: "five", Open: false, Activity: WaitsForUser}, {Folder: "a", ID: "3", Title: "", Open: true, Activity: Idle}, {Folder: "b", ID: "1", Title: "other", Open: false, Activity: HasEnded},
	}
	got := Projects([]string{"a", "b"}, nil, saved, nil, live)
	want := []Project{
		{
			Folder: "a", Sessions: []Session{{ID: "3", Title: Untitled, Open: true}, {ID: "2", Title: "two"}, {ID: "1", Title: "one", Activity: Works}},
			Archive: Archive{Count: 2, Sessions: []Session{{ID: "5", Title: "five", Archived: true, Activity: WaitsForUser}}},
		},
		{Folder: "b", Unread: true, Sessions: []Session{{ID: "1", Title: "other", Activity: HasEnded}}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Projects() = %+v, want %+v", got, want)
	}
	got = Projects([]string{"a", "b"}, []string{"a", "b"}, saved, nil, live)
	want = []Project{{Folder: "a", Collapsed: true, HidesOpen: true, Hidden: WaitsForUser}, {Folder: "b", Collapsed: true, Hidden: HasEnded}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("collapsed, Projects() = %+v, want %+v", got, want)
	}
}
