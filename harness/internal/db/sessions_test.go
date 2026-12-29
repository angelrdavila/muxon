package db

import (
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
		{"limit with an old one", SessionQuery{Workspace: workspace, Limit: 2, Include: "b"}, []string{"a=first of a", long}},
		{"limit with one that is not stored", SessionQuery{Workspace: workspace, Limit: 2, Include: "new"}, []string{"a=first of a", "e="}},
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
