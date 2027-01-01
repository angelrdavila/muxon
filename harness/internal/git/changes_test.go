package git

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/angelrdavila/muxon/harness/internal/checkpoint"
	"github.com/angelrdavila/muxon/harness/internal/testutil"
)

func TestMain(m *testing.M) { testutil.RunWithGitSettings(m, "[maintenance]\n\tauto = false\n") }

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// do runs git as the user would.
func do(t *testing.T, folder string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-c", "protocol.file.allow=always", "-c", "user.name=Zorp", "-c", "user.email=zorp@example.com"}, args...)...)
	cmd.Dir = folder
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func write(t *testing.T, folder, name, content string) {
	t.Helper()
	path := filepath.Join(folder, filepath.FromSlash(name))
	must(t, os.MkdirAll(filepath.Dir(path), 0o755))
	must(t, os.WriteFile(path, []byte(content), 0o644))
}

// newRepository returns a repository without commits.
func newRepository(t *testing.T) string {
	t.Helper()
	folder := filepath.Join(t.TempDir(), "zorp")
	must(t, os.Mkdir(folder, 0o755))
	do(t, folder, "init", "-q", "-b", "main")
	do(t, folder, "config", "core.autocrlf", "false")
	return folder
}

func commit(t *testing.T, folder string) {
	t.Helper()
	do(t, folder, "add", "-A")
	do(t, folder, "commit", "-q", "-m", "x")
}

// summary writes changes as "added a.txt +2 -0", one per line.
func summary(found Changes) string {
	var lines []string
	for _, file := range found.Files {
		line := fmt.Sprintf("%s %s", file.Kind, file.Path)
		if file.From != "" {
			line += " from " + file.From
		}
		switch {
		case file.Repository:
			line += " repository"
		case file.Binary:
			line += " binary"
		case file.Large:
			line += " large"
		default:
			line += fmt.Sprintf(" +%d -%d", file.Added, file.Removed)
		}
		lines = append(lines, line)
	}
	return strings.Join(lines, "\n")
}

func wantChanges(t *testing.T, folder string, want ...string) Changes {
	t.Helper()
	found, err := Uncommitted(t.Context(), folder)
	must(t, err)
	if got := summary(found); got != strings.Join(want, "\n") {
		t.Errorf("changes:\n%s\nwant:\n%s", got, strings.Join(want, "\n"))
	}
	if found.Incomplete != "" {
		t.Errorf("incomplete: %s", found.Incomplete)
	}
	return found
}

// wantPatch checks the lines of the patch of a file, without the headers.
func wantPatch(t *testing.T, found Changes, path string, kind checkpoint.ChangeKind, want string, wantErr error) {
	t.Helper()
	for _, file := range found.Files {
		if file.Path != path || file.Kind != kind {
			continue
		}
		patch, err := found.Patch(t.Context(), file, 1)
		_, part, _ := strings.Cut("\n"+patch, "\n@@ ")
		_, got, _ := strings.Cut(part, "\n")
		if got != want || !errors.Is(err, wantErr) || want == "" && patch != "" {
			t.Errorf("Patch(%s) = %q, %v, want %q, %v", path, patch, err, want, wantErr)
		}
		return
	}
	t.Errorf("%s %s is not in the changes", kind, path)
}

func TestUncommitted(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("a line of text\n", 20)
	folder := newRepository(t)
	for name, content := range map[string]string{
		".gitignore": "*.log\n", "edit.txt": "one\ntwo\n", "staged.txt": "one\n", "both.txt": "one\n", "back.txt": "one\n",
		"gone.txt": "gone\n", "old name.txt": long, "picture.bin": "a\x00b", "let go.txt": "kept\n", "same.txt": "same\n",
		"huge.txt": strings.Repeat("0123456789abcde\n", checkpoint.MaxVersion/16+1),
	} {
		write(t, folder, name, content)
	}
	commit(t, folder)
	if found := wantChanges(t, folder); found.Part || found.NoCommits {
		t.Errorf("found %+v", found)
	}

	write(t, folder, "edit.txt", "one\n2\nthree\n")
	write(t, folder, "both.txt", "two\n")
	write(t, folder, "back.txt", "two\n")
	write(t, folder, "staged.txt", "two\n")
	do(t, folder, "add", "both.txt", "back.txt", "staged.txt")
	write(t, folder, "both.txt", "two\nthree")
	write(t, folder, "back.txt", "one\n")
	must(t, os.Remove(filepath.Join(folder, "gone.txt")))
	do(t, folder, "mv", "old name.txt", "new name.txt")
	do(t, folder, "rm", "-q", "--cached", "let go.txt")
	write(t, folder, "picture.bin", "a\x00c")
	write(t, folder, "huge.txt", "small\n")
	write(t, folder, "noise.log", "ignored\n")
	write(t, folder, ".muxon/sessions/a/trace.jsonl", "{}\n")
	write(t, folder, "dir/new.txt", "a\nb")
	write(t, folder, "empty.txt", "")
	write(t, folder, "new.bin", "\x00")
	write(t, folder, "large.txt", strings.Repeat("0123456789abcde\n", checkpoint.MaxVersion/16+1))
	found := wantChanges(t, folder,
		"modified both.txt +2 -1", "untracked dir/new.txt +2 -0", "modified edit.txt +2 -1", "untracked empty.txt +0 -0",
		"deleted gone.txt +0 -1", fmt.Sprintf("modified huge.txt +1 -%d", checkpoint.MaxVersion/16+1), "untracked large.txt large",
		"deleted let go.txt +0 -1", "untracked let go.txt +1 -0", "renamed new name.txt from old name.txt +0 -0",
		"untracked new.bin binary", "modified picture.bin binary", "modified staged.txt +1 -1")
	for _, tt := range []struct {
		path string
		kind checkpoint.ChangeKind
		want string
		err  error
	}{
		{"both.txt", checkpoint.Modified, "-one\n+two\n+three\n\\ No newline at end of file\n", nil},
		{"dir/new.txt", checkpoint.Untracked, "+a\n+b\n\\ No newline at end of file\n", nil},
		{"edit.txt", checkpoint.Modified, " one\n-two\n+2\n+three\n", nil},
		{"empty.txt", checkpoint.Untracked, "", nil},
		{"gone.txt", checkpoint.Deleted, "-gone\n", nil},
		{"huge.txt", checkpoint.Modified, "", checkpoint.ErrTooLarge},
		{"large.txt", checkpoint.Untracked, "", checkpoint.ErrTooLarge},
		{"let go.txt", checkpoint.Deleted, "-kept\n", nil},
		{"let go.txt", checkpoint.Untracked, "+kept\n", nil},
		{"new.bin", checkpoint.Untracked, "", checkpoint.ErrBinary},
		{"new name.txt", checkpoint.Renamed, "", nil},
		{"picture.bin", checkpoint.Modified, "", checkpoint.ErrBinary},
		{"staged.txt", checkpoint.Modified, "-one\n+two\n", nil},
	} {
		wantPatch(t, found, tt.path, tt.kind, tt.want, tt.err)
	}
}

func TestNoCommits(t *testing.T) {
	t.Parallel()
	folder := newRepository(t)
	if found := wantChanges(t, folder); !found.NoCommits {
		t.Error("the repository has no commits")
	}
	write(t, folder, "staged.txt", "one\n")
	do(t, folder, "add", "-A")
	write(t, folder, "staged.txt", "two\n")
	write(t, folder, "new.txt", "new\n")
	found := wantChanges(t, folder, "untracked new.txt +1 -0", "added staged.txt +1 -0")
	wantPatch(t, found, "staged.txt", checkpoint.Added, "+two\n", nil)
}

func TestPartOfARepository(t *testing.T) {
	t.Parallel()
	top := newRepository(t)
	for _, name := range []string{"outside.txt", "a/b/inside.txt", "a/moved in.txt"} {
		write(t, top, name, name+"\n")
	}
	commit(t, top)
	write(t, top, "outside.txt", "x\n")
	write(t, top, "new outside.txt", "x\n")
	write(t, top, "a/b/inside.txt", "x\n")
	write(t, top, "a/b/c/new.txt", "x\n")
	do(t, top, "mv", "a/moved in.txt", "a/b/moved in.txt")
	part := filepath.Join(top, "a", "b")
	found := wantChanges(t, part, "untracked c/new.txt +1 -0", "modified inside.txt +1 -1", "added moved in.txt +1 -0")
	real, err := filepath.EvalSymlinks(top)
	must(t, err)
	if !found.Part || found.Repository != real {
		t.Errorf("part %t of %s, want %s", found.Part, found.Repository, real)
	}
	wantPatch(t, found, "inside.txt", checkpoint.Modified, "-a/b/inside.txt\n+x\n", nil)
	wantPatch(t, found, "moved in.txt", checkpoint.Added, "+a/moved in.txt\n", nil)
}

func TestConflicts(t *testing.T) {
	t.Parallel()
	folder := newRepository(t)
	write(t, folder, "both.txt", "base\n")
	write(t, folder, "deleted.txt", "base\n")
	commit(t, folder)
	do(t, folder, "checkout", "-q", "-b", "other")
	write(t, folder, "both.txt", "other\n")
	must(t, os.Remove(filepath.Join(folder, "deleted.txt")))
	commit(t, folder)
	do(t, folder, "checkout", "-q", "main")
	write(t, folder, "both.txt", "mine\n")
	write(t, folder, "deleted.txt", "mine\n")
	commit(t, folder)
	if out, err := exec.Command("git", "-C", folder, "-c", "user.name=Zorp", "-c", "user.email=zorp@example.com", "merge", "other").CombinedOutput(); err == nil {
		t.Fatalf("no conflict: %s", out)
	}
	found := wantChanges(t, folder, "conflict both.txt +4 -0", "conflict deleted.txt +0 -0")
	wantPatch(t, found, "both.txt", checkpoint.Conflicted, "+<<<<<<< HEAD\n mine\n+=======\n+other\n+>>>>>>> other\n", nil)
	wantPatch(t, found, "deleted.txt", checkpoint.Conflicted, "", nil)
}

func TestRepositoriesInside(t *testing.T) {
	t.Parallel()
	library := newRepository(t)
	write(t, library, "a.txt", "one\n")
	commit(t, library)
	folder := newRepository(t)
	do(t, folder, "submodule", "--quiet", "add", library, "dirty")
	do(t, folder, "submodule", "--quiet", "add", library, "moved")
	commit(t, folder)
	wantChanges(t, folder)

	write(t, folder, "dirty/a.txt", "two\n")
	write(t, folder, "moved/a.txt", "two\n")
	commit(t, filepath.Join(folder, "moved"))
	do(t, folder, "init", "-q", "nested")
	write(t, folder, "nested/b.txt", "b\n")
	commit(t, filepath.Join(folder, "nested"))
	before, after := do(t, library, "rev-parse", "HEAD"), do(t, filepath.Join(folder, "moved"), "rev-parse", "HEAD")
	found := wantChanges(t, folder, "modified dirty repository", "modified moved repository", "untracked nested repository")
	wantPatch(t, found, "dirty", checkpoint.Modified, "-Subproject commit "+before+"\n+Subproject commit "+before+"-dirty\n", nil)
	wantPatch(t, found, "moved", checkpoint.Modified, "-Subproject commit "+before+"\n+Subproject commit "+after+"\n", nil)
	wantPatch(t, found, "nested", checkpoint.Untracked, "", checkpoint.ErrRepository)
	wantChanges(t, filepath.Join(folder, "dirty"), "modified a.txt +1 -1")
}

func TestLinkedWorktree(t *testing.T) {
	t.Parallel()
	folder := newRepository(t)
	write(t, folder, "a.txt", "one\n")
	commit(t, folder)
	linked := filepath.Join(t.TempDir(), "linked")
	do(t, folder, "worktree", "add", "-q", "-b", "side", linked)
	write(t, linked, "a.txt", "two\n")
	found := wantChanges(t, linked, "modified a.txt +1 -1")
	wantPatch(t, found, "a.txt", checkpoint.Modified, "-one\n+two\n", nil)
	wantChanges(t, folder)
}

func TestOddNames(t *testing.T) {
	t.Parallel()
	names := []string{"-U0", "a b.txt", "näme ✓.txt", "[a].txt", "{x}.txt"}
	if runtime.GOOS != "windows" {
		names = append(names, "[a]*.txt", "line\nbreak", "tab\t.txt", `quo"te\.txt`, ":(top)x", "*", "~")
	}
	folder := newRepository(t)
	for _, name := range names {
		write(t, folder, name, "one\n")
	}
	commit(t, folder)
	for _, name := range names {
		write(t, folder, name, name+"\n")
		write(t, folder, "new/"+name, name+"\n")
	}
	found, err := Uncommitted(t.Context(), folder)
	must(t, err)
	if len(found.Files) != 2*len(names) {
		t.Fatalf("%d files, want %d:\n%s", len(found.Files), 2*len(names), summary(found))
	}
	for _, name := range names {
		added := "+" + strings.ReplaceAll(name, "\n", "\n+") + "\n"
		wantPatch(t, found, name, checkpoint.Modified, "-one\n"+added, nil)
		wantPatch(t, found, "new/"+name, checkpoint.Untracked, added, nil)
	}
}

func TestLinksAreNotFollowed(t *testing.T) {
	t.Parallel()
	folder := newRepository(t)
	secret := filepath.Join(t.TempDir(), "secret")
	must(t, os.WriteFile(secret, []byte("secret\n"), 0o600))
	if err := os.Symlink(secret, filepath.Join(folder, "link")); err != nil {
		t.Skip(err)
	}
	found := wantChanges(t, folder, "untracked link +1 -0")
	wantPatch(t, found, "link", checkpoint.Untracked, "+"+secret+"\n\\ No newline at end of file\n", nil)
}

func TestNoRepository(t *testing.T) {
	folder := t.TempDir()
	t.Setenv("PATH", "")
	if _, err := Uncommitted(t.Context(), folder); !errors.Is(err, ErrNoRepository) {
		t.Errorf("in a folder: %v", err)
	}
	must(t, os.Mkdir(filepath.Join(folder, ".git"), 0o755))
	if _, err := Uncommitted(t.Context(), folder); !errors.Is(err, ErrNotInstalled) {
		t.Errorf("without git: %v", err)
	}
}

func TestBrokenRepository(t *testing.T) {
	t.Parallel()
	folder := newRepository(t)
	must(t, os.WriteFile(filepath.Join(folder, ".git", "HEAD"), []byte("zorp"), 0o600))
	if _, err := Uncommitted(t.Context(), folder); err == nil || errors.Is(err, ErrNoRepository) || !strings.Contains(err.Error(), "git") {
		t.Errorf("Uncommitted() = %v, want what git says", err)
	}
}

func TestStopped(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := Uncommitted(ctx, newRepository(t)); !errors.Is(err, context.Canceled) {
		t.Errorf("Uncommitted() = %v", err)
	}
}

// TestSettingsRunNothing checks that programs that a repository names are not started,
// and that reading leaves the repository as it is.
func TestSettingsRunNothing(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the trap is a shell script")
	}
	folder := newRepository(t)
	library := filepath.Join(t.TempDir(), "library")
	must(t, os.Mkdir(library, 0o755))
	do(t, library, "init", "-q")
	write(t, library, "a.txt", "one\n")
	commit(t, library)
	do(t, folder, "submodule", "--quiet", "add", library, "sub")
	write(t, folder, "a.zorp", "one\ntwo\n\nthree\n")
	write(t, folder, "touched.txt", "same\n")
	write(t, folder, ".gitattributes", "*.zorp diff=zorp\n")
	commit(t, folder)
	write(t, folder, "a.zorp", "1\ntwo\n\nthree\n")
	write(t, folder, "sub/a.txt", "two\n")
	later := time.Now().Add(time.Hour)
	must(t, os.Chtimes(filepath.Join(folder, "touched.txt"), later, later))

	mark := filepath.Join(t.TempDir(), "started")
	trap := filepath.Join(t.TempDir(), "trap")
	must(t, os.WriteFile(trap, []byte("#!/bin/sh\necho \"$0 $@\" >> '"+mark+"'\n"), 0o700))
	for _, repository := range []string{folder, filepath.Join(folder, "sub")} {
		for _, name := range []string{"core.fsmonitor", "diff.external", "diff.zorp.command", "diff.zorp.textconv", "core.pager"} {
			do(t, repository, "config", name, trap)
		}
		hooks := do(t, repository, "rev-parse", "--absolute-git-dir")
		must(t, os.MkdirAll(filepath.Join(hooks, "hooks"), 0o755))
		must(t, os.Link(trap, filepath.Join(hooks, "hooks", "post-index-change")))
	}
	for name, value := range map[string]string{
		"diff.renames": "copies", "diff.noprefix": "true", "diff.suppressBlankEmpty": "true", "diff.autoRefreshIndex": "false",
		"diff.submodule": "log", "color.diff": "always", "color.ui": "always", "status.showUntrackedFiles": "no", "diff.context": "0",
	} {
		do(t, folder, "config", name, value)
	}
	do(t, folder, "diff")
	if _, err := os.Stat(mark); err != nil {
		t.Fatalf("the trap does not work: %v", err)
	}
	must(t, os.Remove(mark))
	must(t, os.Chtimes(filepath.Join(folder, "touched.txt"), later.Add(time.Hour), later.Add(time.Hour)))
	index := filepath.Join(folder, ".git", "index")
	before, err := os.ReadFile(index)
	must(t, err)
	t.Setenv("GIT_DIR", filepath.Join(t.TempDir(), "elsewhere"))
	t.Setenv("GIT_INDEX_FILE", filepath.Join(t.TempDir(), "index"))
	t.Setenv("GIT_EXTERNAL_DIFF", trap)

	found := wantChanges(t, folder, "modified a.zorp +1 -1", "modified sub repository")
	wantPatch(t, found, "a.zorp", checkpoint.Modified, "-one\n+1\n two\n", nil)
	if patch, err := found.Patch(t.Context(), found.Files[0], 4); err != nil || !strings.Contains(patch, "\n two\n \n three\n") {
		t.Errorf("patch %q, %v", patch, err)
	}
	if ran, err := os.ReadFile(mark); err == nil {
		t.Errorf("git started:\n%s", ran)
	}
	after, err := os.ReadFile(index)
	must(t, err)
	if !bytes.Equal(before, after) {
		t.Error("the index changed")
	}
}
