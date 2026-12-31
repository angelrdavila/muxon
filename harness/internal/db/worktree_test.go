package db

import (
	"errors"
	"path/filepath"
	"slices"
	"testing"
)

func TestSessionsInWorktrees(t *testing.T) {
	t.Setenv("MUXON_HOME", t.TempDir())
	database := openTest(t)
	project, other, tree := t.TempDir(), t.TempDir(), t.TempDir()
	gone := filepath.Join(t.TempDir(), "gone")
	for _, w := range []Worktree{
		{Folder: tree, Root: tree, Project: project, Branch: "muxon/b", Commit: "c1", Trusted: true},
		{Folder: gone, Root: gone, Project: project, Branch: "muxon/d", Commit: "c1"},
	} {
		if err := database.AddWorktree(t.Context(), w); err != nil {
			t.Fatal(err)
		}
	}
	say(t, database, project, "a", goal("in the project"))
	say(t, database, tree, "b", goal("in a worktree"))
	say(t, database, other, "c", goal("elsewhere"))
	say(t, database, gone, "d", goal("in one that is gone"))

	query := SessionQuery{Workspace: project}
	if got := listed(t, database, query); !slices.Equal(got, []string{"d=in one that is gone", "b=in a worktree", "a=in the project"}) {
		t.Errorf("sessions = %q", got)
	}
	saved, err := database.Sessions(t.Context(), query)
	if err != nil || saved[1].Branch != "muxon/b" || saved[1].Folder != canonicalPath(tree) || saved[2].Branch != "" || saved[2].Folder != "" {
		t.Errorf("Sessions() = %+v, %v", saved, err)
	}
	if got := listed(t, database, SessionQuery{Workspace: tree}); !slices.Equal(got, []string{"b=in a worktree"}) {
		t.Errorf("sessions of the worktree = %q", got)
	}
	if err := database.SetArchived(t.Context(), tree, "b", true); err != nil {
		t.Fatal(err)
	}
	if count, err := database.CountArchived(t.Context(), project); count != 1 || err != nil {
		t.Errorf("CountArchived() = %d, %v", count, err)
	}
	for id, want := range map[string]string{"a": project, "b": tree, "d": gone} {
		if got, err := database.SessionFolder(t.Context(), project, id); err != nil || got != canonicalPath(want) {
			t.Errorf("SessionFolder(%s) = %s, %v, want %s", id, got, err, want)
		}
	}
	if _, err := database.SessionFolder(t.Context(), project, "c"); !errors.Is(err, ErrNoSession) {
		t.Errorf("SessionFolder() of another project = %v", err)
	}
}

func TestWorktree(t *testing.T) {
	t.Setenv("MUXON_HOME", t.TempDir())
	database := openTest(t)
	project, tree := t.TempDir(), t.TempDir()
	want := Worktree{Folder: canonicalPath(tree), Root: canonicalPath(tree), Project: canonicalPath(project), Branch: "b", Commit: "c", Trusted: true}
	if err := database.AddWorktree(t.Context(), Worktree{Folder: tree, Root: tree, Project: project, Branch: "b", Commit: "c", Trusted: true}); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if got, err := database.Worktree(t.Context(), tree); got != want || err != nil {
			t.Errorf("Worktree() = %+v, %v, want %+v", got, err, want)
		}
		if err := database.SetWorktreeUp(t.Context(), tree); err != nil {
			t.Fatal(err)
		}
		want.SetUp = true
	}
	if all, err := database.Worktrees(t.Context(), project); err != nil || !slices.Equal(all, []Worktree{want}) {
		t.Errorf("Worktrees() = %+v, %v", all, err)
	}
	if err := database.RemoveWorktree(t.Context(), tree); err != nil {
		t.Fatal(err)
	}
	if _, err := database.Worktree(t.Context(), tree); !errors.Is(err, ErrNoWorktree) {
		t.Errorf("after RemoveWorktree(), Worktree() = %v", err)
	}
}

func TestSessionsIn(t *testing.T) {
	t.Setenv("MUXON_HOME", t.TempDir())
	database := openTest(t)
	project, tree := t.TempDir(), t.TempDir()
	part, inside, beside := filepath.Join(project, "part"), filepath.Join(project, "inside"), project+"-beside"
	if err := database.AddWorktree(t.Context(), Worktree{Folder: filepath.Join(tree, "part"), Root: tree, Project: part, Branch: "b", Commit: "c"}); err != nil {
		t.Fatal(err)
	}
	for id, folder := range map[string]string{"1": project, "2": part, "3": filepath.Join(inside, "part"), "4": beside, "5": filepath.Join(tree, "part"), "6": tree} {
		say(t, database, folder, id, goal("goal "+id))
	}
	if err := database.SetArchived(t.Context(), tree, "6", true); err != nil {
		t.Fatal(err)
	}
	folders := []string{project, inside, tree, t.TempDir()}
	got, err := database.SessionsIn(t.Context(), folders)
	if err != nil {
		t.Fatal(err)
	}
	for i, want := range [][]string{{"1", "2"}, {"3"}, {"5", "6"}, nil} {
		var ids []string
		for _, s := range got[folders[i]] {
			ids = append(ids, s.SessionID)
			if s.Goal != "goal "+s.SessionID || s.Archived != (s.SessionID == "6") {
				t.Errorf("session %s = %+v", s.SessionID, s)
			}
		}
		slices.Sort(ids)
		if !slices.Equal(ids, want) {
			t.Errorf("the sessions in %s are %q, want %q", folders[i], ids, want)
		}
	}
	if last := got[tree][1]; last.SessionID != "6" {
		t.Errorf("the archived session is not the last one: %+v", got[tree])
	}
	if first := got[tree][0]; first.Project != canonicalPath(part) || first.Branch != "b" {
		t.Errorf("the session in the worktree = %+v, want the project %s", first, part)
	}
	if none, err := database.SessionsIn(t.Context(), nil); err != nil || len(none) != 0 {
		t.Errorf("SessionsIn() of nothing = %v, %v", none, err)
	}
}
