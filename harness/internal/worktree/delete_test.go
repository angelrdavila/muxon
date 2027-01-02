package worktree

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func worktreesOf(t *testing.T, folder string) int {
	t.Helper()
	return strings.Count(do(t, folder, "worktree", "list")+"\n", "\n") - 1
}

// isGone checks that nothing is left of a worktree, also not beside it.
func isGone(t *testing.T, root string) {
	t.Helper()
	entries, err := os.ReadDir(filepath.Dir(root))
	must(t, err)
	for _, e := range entries {
		if e.Name() == filepath.Base(root) || strings.HasPrefix(e.Name(), ".muxon-delete-") {
			t.Errorf("%s is left", e.Name())
		}
	}
}

func TestDelete(t *testing.T) {
	t.Parallel()
	project := repository(t)
	foreign := filepath.Join(t.TempDir(), "zorp quux é")
	do(t, project, "worktree", "add", "-q", "-b", "zorp", foreign)
	write(t, foreign, "deep/new.zz", "new\n")
	must(t, Delete(t.Context(), project, foreign))
	isGone(t, foreign)
	if got := worktreesOf(t, project); got != 0 {
		t.Errorf("%d worktrees are left", got)
	}
	do(t, project, "rev-parse", "--verify", "refs/heads/zorp")
}

func TestDeleteOneWithoutAFolder(t *testing.T) {
	t.Parallel()
	project := repository(t)
	gone, other := filepath.Join(t.TempDir(), "gone"), filepath.Join(t.TempDir(), "other")
	do(t, project, "worktree", "add", "-q", "--detach", gone)
	do(t, project, "worktree", "add", "-q", "--detach", other)
	must(t, os.RemoveAll(gone))
	must(t, Delete(t.Context(), project, gone))
	must(t, os.Remove(filepath.Join(other, ".git")))
	write(t, other, "mine.zz", "mine\n")
	must(t, Delete(t.Context(), project, other))
	has(t, other, "mine.zz", "mine\n")
	if got := worktreesOf(t, project); got != 0 {
		t.Errorf("%d worktrees are left", got)
	}
}

func TestDeleteKeepsAllWhenGitRefuses(t *testing.T) {
	t.Parallel()
	project := repository(t)
	locked := filepath.Join(t.TempDir(), "locked")
	do(t, project, "worktree", "add", "-q", "--detach", locked)
	do(t, project, "worktree", "lock", locked)
	write(t, locked, "new.zz", "new\n")
	if err := Delete(t.Context(), project, locked); err == nil {
		t.Error("a locked worktree was deleted")
	}
	has(t, locked, "new.zz", "new\n")
	if got := do(t, locked, "status", "--porcelain"); !strings.Contains(got, "new.zz") {
		t.Errorf("status = %q", got)
	}
}

func TestDeleteWithSubmodules(t *testing.T) {
	t.Parallel()
	inner, library, project := repository(t), repository(t), repository(t)
	do(t, library, "submodule", "--quiet", "add", inner, "in ner")
	commit(t, library)
	do(t, project, "submodule", "--quiet", "add", library, "one")
	do(t, project, "submodule", "--quiet", "update", "--init", "--recursive")
	commit(t, project)
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(t.TempDir(), link); err != nil {
		t.Logf("without a link in the path: %v", err)
		must(t, os.Mkdir(link, 0o750))
	}
	w := create(t, Options{Project: project, Root: filepath.Join(link, "w")})
	has(t, w.Folder, "one/in ner/a.zz", "one\n")
	must(t, Delete(t.Context(), project, w.Root))
	isGone(t, w.Root)
	for _, folder := range []string{project, filepath.Join(project, "one"), filepath.Join(project, "one", "in ner")} {
		if got := worktreesOf(t, folder); got != 0 {
			t.Errorf("%s still has %d worktrees", folder, got)
		}
	}
}
