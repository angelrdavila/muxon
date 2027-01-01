package git

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// at is the path that git has for a folder.
func at(t *testing.T, path ...string) string {
	t.Helper()
	folder, err := filepath.EvalSymlinks(filepath.Join(path...))
	must(t, err)
	return folder
}

// firstCommit returns a repository with one commit.
func firstCommit(t *testing.T) string {
	t.Helper()
	folder := newRepository(t)
	write(t, folder, "a.zz", "one\n")
	commit(t, folder)
	return folder
}

func checkouts(t *testing.T, folder string) []Checkout {
	t.Helper()
	found, err := Checkouts(t.Context(), folder)
	must(t, err)
	return found
}

func base(t *testing.T, folder string) Base {
	t.Helper()
	found, err := FindBase(t.Context(), folder, checkouts(t, folder))
	must(t, err)
	return found
}

func TestCheckouts(t *testing.T) {
	t.Parallel()
	main := firstCommit(t)
	first := do(t, main, "rev-parse", "HEAD")
	beside := filepath.Join(t.TempDir(), "zorp quux é")
	do(t, main, "worktree", "add", "-q", "-b", "zorp/quux", beside)
	inside := filepath.Join(main, "inside")
	do(t, main, "worktree", "add", "-q", "--detach", inside)
	gone := filepath.Join(t.TempDir(), "gone")
	do(t, main, "worktree", "add", "-q", "-b", "gone", gone)
	do(t, main, "worktree", "lock", gone)
	want := []Checkout{
		{Root: at(t, main), Branch: "main", Commit: first, Main: true},
		{Root: at(t, inside), Commit: first},
		{Root: at(t, beside), Branch: "zorp/quux", Commit: first},
		{Root: filepath.Join(at(t, filepath.Dir(gone)), "gone"), Branch: "gone", Commit: first, Locked: true, Gone: true},
	}
	must(t, os.RemoveAll(gone))
	write(t, main, "part/b.zz", "b\n")
	for _, folder := range []string{main, filepath.Join(main, "part"), beside, inside} {
		got := checkouts(t, folder)
		if len(got) != len(want) || got[0] != want[0] {
			t.Fatalf("Checkouts(%s) = %+v, want %+v", folder, got, want)
		}
		for _, c := range want {
			if !slices.Contains(got, c) {
				t.Errorf("Checkouts(%s) = %+v, without %+v", folder, got, c)
			}
		}
	}
	if _, err := Checkouts(t.Context(), t.TempDir()); err != ErrNoRepository {
		t.Errorf("without a repository: %v", err)
	}
}

func TestCheckoutsOfUnusualRepositories(t *testing.T) {
	t.Parallel()
	empty := newRepository(t)
	if got := checkouts(t, empty); len(got) != 1 || got[0] != (Checkout{Root: at(t, empty), Branch: "main", Main: true}) {
		t.Errorf("without a commit: %+v", got)
	}

	source := firstCommit(t)
	parent := firstCommit(t)
	do(t, parent, "submodule", "--quiet", "add", source, "mod")
	module := filepath.Join(parent, "mod")
	linked := filepath.Join(t.TempDir(), "linked")
	do(t, module, "worktree", "add", "-q", "-b", "quux", linked)
	for _, folder := range []string{module, linked} {
		if got := checkouts(t, folder); len(got) != 2 || got[0].Root != at(t, module) || got[0].Gone || got[1].Root != at(t, linked) {
			t.Errorf("of the submodule, from %s: %+v", folder, got)
		}
	}

	apart := filepath.Join(t.TempDir(), "apart")
	must(t, os.Mkdir(apart, 0o755))
	do(t, apart, "init", "-q", "-b", "main", "--separate-git-dir", filepath.Join(t.TempDir(), "data"))
	if got := checkouts(t, apart); len(got) != 1 || got[0].Root != at(t, apart) || got[0].Gone {
		t.Errorf("with its data elsewhere: %+v", got)
	}

	bare := filepath.Join(t.TempDir(), "bare")
	do(t, source, "clone", "-q", "--bare", source, bare)
	only := filepath.Join(t.TempDir(), "only")
	do(t, bare, "worktree", "add", "-q", "-b", "quux", only)
	if got := checkouts(t, only); len(got) != 1 || got[0].Root != at(t, only) || got[0].Main {
		t.Errorf("of a bare repository: %+v", got)
	}
	if got := base(t, only); got.Name != "" {
		t.Errorf("the base of a bare repository = %+v", got)
	}
}

func TestFindBase(t *testing.T) {
	t.Parallel()
	source := firstCommit(t)
	if got := base(t, source); got.Name != "main" || got.Remote || !got.Holds("main") || got.Holds("") || got.Holds("quux") {
		t.Errorf("without a remote: %+v", got)
	}
	do(t, source, "checkout", "-q", "-b", "team/zorp")
	do(t, source, "branch", "team/zorp-old")

	clone := filepath.Join(t.TempDir(), "clone")
	do(t, source, "clone", "-q", "-o", "far/away", source, clone)
	do(t, clone, "checkout", "-q", "-b", "quux")
	if got := base(t, clone); got.Name != "team/zorp" || !got.Remote || !got.Holds("team/zorp") || got.Holds("quux") {
		t.Errorf("of a clone: %+v", got)
	}

	other := firstCommit(t)
	do(t, clone, "remote", "add", "other", other)
	do(t, clone, "fetch", "-q", "other")
	do(t, clone, "remote", "set-head", "other", "main")
	if got := base(t, clone); got.Name != "team/zorp or main" && got.Name != "main or team/zorp" {
		t.Errorf("with two remotes: %+v", got)
	}

	do(t, clone, "remote", "set-head", "far/away", "--delete")
	do(t, clone, "remote", "remove", "other")
	do(t, clone, "checkout", "-q", "team/zorp")
	if got := base(t, clone); got.Name != "team/zorp" || !got.Remote || !slices.Contains(got.refs, "refs/remotes/far/away/team/zorp") {
		t.Errorf("of a remote without a default branch: %+v", got)
	}
}

func TestUnmerged(t *testing.T) {
	t.Parallel()
	main := firstCommit(t)
	made := 0
	branch := func(name string, texts ...string) {
		t.Helper()
		do(t, main, "checkout", "-q", "-b", name, "main")
		for _, text := range texts {
			made++
			write(t, main, name+".zz", text)
			commit(t, main)
		}
		do(t, main, "checkout", "-q", "main")
	}
	branch("new")
	branch("merged", "1\n")
	branch("squashed", "1\n", "2\n")
	branch("picked", "1\n")
	branch("open", "1\n", "2\n", "3\n")
	branch("undone", "1\n")
	branch("clash")
	do(t, main, "checkout", "-q", "clash")
	write(t, main, "a.zz", "clash\n")
	commit(t, main)
	do(t, main, "checkout", "-q", "main")
	do(t, main, "merge", "-q", "--no-ff", "-m", "x", "merged")
	for _, name := range []string{"squashed", "undone"} {
		do(t, main, "merge", "-q", "--squash", name)
		do(t, main, "commit", "-q", "-m", "x")
	}
	do(t, main, "revert", "--no-edit", "HEAD")
	do(t, main, "cherry-pick", "picked")
	write(t, main, "a.zz", "two\n")
	commit(t, main)

	objects := do(t, main, "count-objects", "-v")
	b := base(t, main)
	for name, want := range map[string]int{"main": 0, "new": 0, "merged": 0, "squashed": 0, "picked": 0, "open": 3, "undone": 1, "clash": 1} {
		got, err := b.Unmerged(t.Context(), Checkout{Root: main, Commit: do(t, main, "rev-parse", name)})
		if err != nil || got != want {
			t.Errorf("Unmerged(%s) = %d, %v, want %d", name, got, err, want)
		}
	}
	if after := do(t, main, "count-objects", "-v"); after != objects {
		t.Errorf("the repository had\n%s\nand now has\n%s", objects, after)
	}
	if got, err := b.Unmerged(t.Context(), Checkout{Root: main}); got != 0 || err != nil {
		t.Errorf("without a commit: %d, %v", got, err)
	}
	if got, err := (Base{}).Unmerged(t.Context(), Checkout{Root: main, Commit: do(t, main, "rev-parse", "open")}); got != 0 || err != nil {
		t.Errorf("without a base: %d, %v", got, err)
	}
}

func TestCountUncommitted(t *testing.T) {
	t.Parallel()
	folder := firstCommit(t)
	write(t, folder, ".gitignore", "*.log\n")
	write(t, folder, "gone.zz", "old\n")
	commit(t, folder)
	expect := func(want int) {
		t.Helper()
		got, incomplete, err := CountUncommitted(t.Context(), folder)
		if got != want || incomplete != "" || err != nil {
			t.Errorf("CountUncommitted() = %d, %q, %v, want %d", got, incomplete, err, want)
		}
		found, err := Uncommitted(t.Context(), folder)
		if err != nil || len(found.Files) != want {
			t.Errorf("Uncommitted() = %+v, %v, want %d files", found.Files, err, want)
		}
	}
	expect(0)
	write(t, folder, "a.zz", "changed\n")
	write(t, folder, "staged.zz", "x\n")
	do(t, folder, "add", "staged.zz")
	must(t, os.Remove(filepath.Join(folder, "gone.zz")))
	write(t, folder, "new/b.zz", "x\n")
	write(t, folder, "new/c.zz", strings.Repeat("x\n", 10))
	write(t, folder, "ignored.log", "x\n")
	write(t, folder, ".muxon/sessions/1/trace.jsonl", "{}\n")
	expect(5)

	empty := newRepository(t)
	write(t, empty, "a.zz", "x\n")
	if got, _, err := CountUncommitted(t.Context(), empty); got != 1 || err != nil {
		t.Errorf("without a commit: %d, %v", got, err)
	}
}
