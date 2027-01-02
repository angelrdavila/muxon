package app

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func (l WorktreeList) named(t *testing.T, indexes []int) []string {
	t.Helper()
	var names []string
	for _, i := range indexes {
		names = append(names, l.Worktrees[i].Branch)
	}
	slices.Sort(names)
	return names
}

func there(folder string) bool {
	_, err := os.Stat(folder)
	return err == nil
}

// manyWorktrees returns a project and the folders of its worktrees, which are named for what is
// special about them.
func manyWorktrees(t *testing.T) (project string, folders map[string]string) {
	t.Helper()
	project, folders = gitProject(t, nil), map[string]string{}
	for _, name := range []string{"merged", "changed", "ahead", "locked", "gone", "outer"} {
		folders[name] = filepath.Join(t.TempDir(), name)
		inGit(t, project, "worktree", "add", "-q", "-b", name, folders[name])
	}
	folders["inner"] = filepath.Join(folders["outer"], "inner")
	inGit(t, project, "worktree", "add", "-q", "-b", "inner", folders["inner"])
	put(t, project, ".git/info/exclude", "inner\n")
	put(t, folders["inner"], "a.zz", "changed\n")
	put(t, folders["changed"], "new.zz", "new\n")
	put(t, folders["ahead"], "b.zz", "b\n")
	inGit(t, folders["ahead"], "add", "b.zz")
	inGit(t, folders["ahead"], "commit", "-q", "-m", "x")
	inGit(t, project, "worktree", "lock", folders["locked"])
	if err := os.RemoveAll(folders["gone"]); err != nil {
		t.Fatal(err)
	}
	return project, folders
}

func TestDeletableWorktrees(t *testing.T) {
	t.Parallel()
	project, folders := manyWorktrees(t)
	list := inspected(t, project)
	if got := list.named(t, list.Deletable(true)); !slices.Equal(got, []string{"gone", "merged"}) {
		t.Errorf("finished: %q", got)
	}
	all := list.Deletable(false)
	if got := list.named(t, all); !slices.Equal(got, []string{"ahead", "changed", "gone", "inner", "merged", "outer"}) {
		t.Errorf("all: %q", got)
	}
	for folder, want := range map[string]string{project: "own folder", folders["locked"]: "locked", folders["outer"]: "inner is inside", folders["merged"]: ""} {
		if got := list.Keeps(list.At(folder)); !strings.Contains(got, want) || want == "" && got != "" {
			t.Errorf("Keeps(%s) = %q, want %q", folder, got, want)
		}
	}
	text := list.DescribeDelete(all)
	for _, want := range []string{"2 worktrees have uncommitted files, which are lost", "1 worktree has commits that are not in main", "Branches stay"} {
		if !strings.Contains(text, want) {
			t.Errorf("DescribeDelete() = %q, without %q", text, want)
		}
	}
	if !list.LosesWork(all) || list.LosesWork(list.Deletable(true)) || list.LosesWork([]int{list.At(folders["ahead"])}) {
		t.Error("LosesWork() is wrong")
	}
}

func TestDeleteWorktrees(t *testing.T) {
	t.Parallel()
	project, folders := manyWorktrees(t)
	list := inspected(t, project)
	all := list.Deletable(false)
	put(t, folders["merged"], "late.zz", "late\n")
	deleted, err := list.Delete(t.Context(), list.Deletable(true), true)
	if deleted != 1 || err == nil || !strings.Contains(err.Error(), "1 uncommitted file") || !there(filepath.Join(folders["merged"], "late.zz")) {
		t.Errorf("with work that is new since the list: %d, %v", deleted, err)
	}
	if deleted, err := list.Delete(t.Context(), all, false); err != nil || deleted != len(all) {
		t.Errorf("all: %d, %v", deleted, err)
	}
	left := inspected(t, project)
	if len(left.Worktrees) != 2 || !there(folders["locked"]) || there(folders["outer"]) || there(folders["changed"]) {
		t.Errorf("left: %+v", left.Worktrees)
	}
	if got := strings.Fields(inGit(t, project, "branch", "--format=%(refname:short)")); len(got) != 8 {
		t.Errorf("branches: %q", got)
	}
	if got := left.Deletable(false); len(got) != 0 {
		t.Errorf("still deletable: %v", got)
	}
}

func TestDeleteKeepsAWorktreeInUse(t *testing.T) {
	t.Parallel()
	project := gitProject(t, nil)
	made := newWorktree(t, WorktreeOptions{Project: project})
	chat := openIn(t, OpenOptions{Workspace: project, Worktree: made})
	for _, when := range []string{"before the first goal", "during it"} {
		list := inspected(t, project)
		if deleted, err := list.Delete(t.Context(), list.Deletable(false), false); deleted != 0 || err == nil || !strings.Contains(err.Error(), "session") || !there(made.Root) {
			t.Errorf("%s: %d, %v", when, deleted, err)
		}
		if when == "before the first goal" {
			busy(t, chat, "Paint it red")
		}
	}
	own := inspected(t, made.Folder)
	if at := own.At(made.Folder); own.Keeps(at) != "You are working in it" || slices.Contains(own.Deletable(false), at) {
		t.Errorf("from inside: %q", own.Keeps(at))
	}
	chat.Close()
	list := inspected(t, project)
	if deleted, err := list.Delete(t.Context(), list.Deletable(false), false); deleted != 1 || err != nil {
		t.Errorf("after the session: %d, %v", deleted, err)
	}
	saved, err := Sessions(t.Context(), SessionFilter{Workspace: project})
	if err != nil || len(saved.Sessions) != 1 {
		t.Errorf("sessions: %+v, %v", saved, err)
	}
}
