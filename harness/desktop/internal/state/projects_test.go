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
	saved := map[string]app.SessionList{
		"a":    {More: true, Sessions: []app.SessionInfo{{ID: "2", Title: "two", Active: now}, {ID: "1", Active: now.Add(-time.Hour)}}},
		"gone": {Sessions: []app.SessionInfo{{ID: "9", Title: "not listed"}}},
	}
	two, one := Session{ID: "2", Title: "two", Active: now}, Session{ID: "1", Title: Untitled, Active: now.Add(-time.Hour)}
	opened := func(s Session, title string) Session {
		s.Open, s.Title = true, title
		return s
	}
	tests := []struct {
		name string
		open OpenSession
		a, b []Session
	}{
		{"none is open", OpenSession{}, []Session{two, one}, nil},
		{"a saved one", OpenSession{"a", "1", "one"}, []Session{two, opened(one, "one")}, nil},
		{"a new one", OpenSession{"a", "3", ""}, []Session{{ID: "3", Title: Untitled, Open: true}, two, one}, nil},
		{"one with its first goal", OpenSession{"b", "2", "same id"}, []Session{two, one}, []Session{{ID: "2", Title: "same id", Open: true}}},
		{"one of a project that is not listed", OpenSession{"c", "3", "three"}, []Session{two, one}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			want := []Project{{Folder: "a", More: true, Sessions: tt.a}, {Folder: "b", Sessions: tt.b}}
			if got := Projects(folders, saved, tt.open); !reflect.DeepEqual(got, want) {
				t.Errorf("Projects() = %+v, want %+v", got, want)
			}
		})
	}
	if saved["a"].Sessions[1].Title != "" {
		t.Error("Projects() changed what was read")
	}
}
