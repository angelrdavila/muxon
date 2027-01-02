package db

import (
	"slices"
	"testing"
	"time"
)

// TestOrderWithinASecond uses times whose fractions have different lengths, because zeros at
// the end are not stored.
func TestOrderWithinASecond(t *testing.T) {
	t.Setenv("MUXON_HOME", t.TempDir())
	database := openTest(t)
	workspace := t.TempDir()
	times := map[string]string{"a": "2027-01-02T03:37:13Z", "b": "2027-01-02T03:37:13.62Z", "c": "2027-01-02T03:37:13.6234Z", "d": "2027-01-02T03:37:13.7Z"}
	for id, at := range times {
		say(t, database, workspace, id, goal(id))
		used, err := time.Parse(time.RFC3339Nano, at)
		if err != nil {
			t.Fatal(err)
		}
		if err := database.AddWorktree(t.Context(), Worktree{Folder: id, Root: id, Project: workspace, Branch: id, Commit: "c1"}); err != nil {
			t.Fatal(err)
		}
		if _, err := database.KeepDocument(t.Context(), Document{Project: workspace, Workspace: workspace, Path: id, Updated: used}); err != nil {
			t.Fatal(err)
		}
		for _, change := range []string{
			`UPDATE chats SET started_at = ? WHERE session_id = ?`,
			`UPDATE messages SET created_at = ? WHERE content = ?`,
			`UPDATE worktrees SET created_at = ? WHERE branch = ?`,
		} {
			if _, err := database.sql.Exec(change, at, id); err != nil {
				t.Fatal(err)
			}
		}
	}
	if got := listed(t, database, SessionQuery{Workspace: workspace}); !slices.Equal(got, []string{"d=d", "c=c", "b=b", "a=a"}) {
		t.Errorf("sessions = %q", got)
	}
	var branches, paths []string
	worktrees, err := database.worktrees(t.Context(), `project = ?`, workspace)
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range worktrees {
		branches = append(branches, w.Branch)
	}
	documents, err := database.documents(t.Context(), `project = ?`, canonicalPath(workspace))
	if err != nil {
		t.Fatal(err)
	}
	for _, doc := range documents {
		paths = append(paths, doc.Path)
	}
	want := []string{"d", "c", "b", "a"}
	if !slices.Equal(branches, want) || !slices.Equal(paths, want) {
		t.Errorf("worktrees = %q, documents = %q, want %q", branches, paths, want)
	}
}
