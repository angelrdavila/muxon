package db

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// say adds messages to a session, a moment after everything before.
func say(t *testing.T, database *DB, workspace, session string, msgs ...Message) {
	t.Helper()
	time.Sleep(time.Millisecond)
	if err := database.AppendMessages(startChat(t, database, workspace, session), msgs); err != nil {
		t.Fatal(err)
	}
}

func goal(text string) Message { return Message{Role: "user", Content: text} }

// listed returns "id=goal" for each session of the query.
func listed(t *testing.T, database *DB, q SessionQuery) []string {
	t.Helper()
	sessions, err := database.Sessions(t.Context(), q)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, s := range sessions {
		out = append(out, s.SessionID+"="+s.Goal)
	}
	return out
}

func TestSessions(t *testing.T) {
	t.Setenv("MUXON_HOME", t.TempDir())
	workspace, other := t.TempDir(), t.TempDir()
	database := openTest(t)
	harness := Message{Role: "user", Name: "muxon", Content: "The checks failed"}
	say(t, database, workspace, "a", goal("first of a"), Message{Role: "assistant", Content: "hi"}, goal("second of a"))
	say(t, database, workspace, "b", harness, goal(strings.Repeat("é", 1000)))
	say(t, database, other, "a", goal("elsewhere"))
	say(t, database, workspace, "c", goal("before"), Message{Role: ClearedRole}, harness, goal("after"))
	say(t, database, workspace, "d", goal("before"), Message{Role: ClearedRole})
	say(t, database, workspace, "e")
	say(t, database, workspace, "a", Message{Role: "assistant", Content: "more"})

	long := "b=" + strings.Repeat("é", goalStart)
	tests := []struct {
		name string
		q    SessionQuery
		want []string
	}{
		{"all, last used first", SessionQuery{Workspace: workspace}, []string{"a=first of a", "e=", "d=", "c=after", long}},
		{"another workspace", SessionQuery{Workspace: other}, []string{"a=elsewhere"}},
		{"unknown workspace", SessionQuery{Workspace: filepath.Join(other, "gone")}, nil},
		{"limit", SessionQuery{Workspace: workspace, Limit: 2}, []string{"a=first of a", "e="}},
		{"limit with an old one", SessionQuery{Workspace: workspace, Limit: 2, Include: []string{"b"}}, []string{"a=first of a", long}},
		{"limit with one that is not stored", SessionQuery{Workspace: workspace, Limit: 2, Include: []string{"new"}}, []string{"a=first of a", "e="}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := listed(t, database, tt.q); !slices.Equal(got, tt.want) {
				t.Errorf("Sessions(%+v) = %q, want %q", tt.q, got, tt.want)
			}
		})
	}

	time.Sleep(time.Millisecond)
	before := time.Now()
	if err := database.FinishChat(startChat(t, database, workspace, "e"), Summary{Outcome: "done"}); err != nil {
		t.Fatal(err)
	}
	sessions, err := database.Sessions(t.Context(), SessionQuery{Workspace: workspace, Limit: 1})
	if err != nil || len(sessions) != 1 || sessions[0].SessionID != "e" || sessions[0].Active.Before(before.UTC().Truncate(time.Millisecond)) {
		t.Errorf("after the end of e: %+v, %v", sessions, err)
	}
}

func TestSessionsOfALinkedWorkspace(t *testing.T) {
	t.Setenv("MUXON_HOME", t.TempDir())
	workspace := t.TempDir()
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(workspace, link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	database := openTest(t)
	say(t, database, link, "a", goal("through the link"))
	say(t, database, workspace, "b", goal("direct"))
	for _, folder := range []string{workspace, link} {
		if got := listed(t, database, SessionQuery{Workspace: folder}); !slices.Equal(got, []string{"b=direct", "a=through the link"}) {
			t.Errorf("Sessions(%s) = %q", folder, got)
		}
	}
}

func TestArchive(t *testing.T) {
	t.Setenv("MUXON_HOME", t.TempDir())
	workspace, other := t.TempDir(), t.TempDir()
	database := openTest(t)
	for _, id := range []string{"a", "b", "c", "d"} {
		say(t, database, workspace, id, goal(id))
	}
	say(t, database, other, "b", goal("elsewhere"))
	set := func(archived bool, ids ...string) {
		t.Helper()
		for _, id := range ids {
			if err := database.SetArchived(t.Context(), workspace, id, archived); err != nil {
				t.Fatal(err)
			}
		}
	}
	check := func(when string, count int, active, archived []string) {
		t.Helper()
		if got := listed(t, database, SessionQuery{Workspace: workspace}); !slices.Equal(got, active) {
			t.Errorf("%s: sessions = %q, want %q", when, got, active)
		}
		if got := listed(t, database, SessionQuery{Workspace: workspace, Archived: true}); !slices.Equal(got, archived) {
			t.Errorf("%s: archived sessions = %q, want %q", when, got, archived)
		}
		if got, err := database.CountArchived(t.Context(), SessionQuery{Workspace: workspace}); err != nil || got != count {
			t.Errorf("%s: CountArchived() = %d, %v, want %d", when, got, err, count)
		}
		if got := listed(t, database, SessionQuery{Workspace: other}); !slices.Equal(got, []string{"b=elsewhere"}) {
			t.Errorf("%s: sessions of the other workspace = %q", when, got)
		}
	}
	set(true, "b", "c", "b")
	check("after archiving", 2, []string{"d=d", "a=a"}, []string{"c=c", "b=b"})

	for _, tt := range []struct {
		q    SessionQuery
		want []string
	}{
		{SessionQuery{Limit: 2}, []string{"d=d", "a=a"}},
		{SessionQuery{Limit: 1, Include: []string{"c"}}, []string{"d=d"}},
		{SessionQuery{Limit: 1, Include: []string{"b"}, Archived: true}, []string{"b=b"}},
		{SessionQuery{Limit: 1, Include: []string{"d"}, Archived: true}, []string{"c=c"}},
	} {
		tt.q.Workspace = workspace
		if got := listed(t, database, tt.q); !slices.Equal(got, tt.want) {
			t.Errorf("Sessions(%+v) = %q, want %q", tt.q, got, tt.want)
		}
	}
	saved, err := database.Transcript(workspace, "b")
	if err != nil || len(saved.Messages) != 1 {
		t.Errorf("Transcript() of an archived session = %+v, %v", saved, err)
	}

	set(false, "b", "a")
	check("after restoring", 1, []string{"d=d", "b=b", "a=a"}, []string{"c=c"})
	if err := database.AppendToSession(workspace, "c", []Message{{Role: ClearedRole}}); err != nil {
		t.Fatal(err)
	}
	check("after clearing", 1, []string{"d=d", "b=b", "a=a"}, []string{"c="})
	say(t, database, workspace, "c", goal("again"))
	check("after a new goal", 0, []string{"c=again", "d=d", "b=b", "a=a"}, nil)

	if err := database.SetArchived(t.Context(), workspace, "zorp", true); !errors.Is(err, ErrNoSession) {
		t.Errorf("SetArchived() of an unknown session = %v", err)
	}
	if err := database.SetArchived(t.Context(), other, "a", true); !errors.Is(err, ErrNoSession) {
		t.Errorf("SetArchived() of a session of another workspace = %v", err)
	}
}
