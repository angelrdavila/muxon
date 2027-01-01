package worktree

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/angelrdavila/muxon/harness/internal/git"
	"github.com/angelrdavila/muxon/harness/internal/testutil"
)

func TestMain(m *testing.M) {
	testutil.RunWithGitSettings(m, "[core]\n\tautocrlf = false\n[maintenance]\n\tauto = false\n")
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// do runs git as the user would.
func do(t *testing.T, folder string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-c", "protocol.file.allow=always", "-c", "core.longpaths=true", "-c", "user.name=Zorp", "-c", "user.email=zorp@example.com"}, args...)...)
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

// has checks the content of a file. Empty means that there must be no such file.
func has(t *testing.T, folder, name, want string) {
	t.Helper()
	got, err := os.ReadFile(filepath.Join(folder, filepath.FromSlash(name)))
	if want == "" && errors.Is(err, fs.ErrNotExist) {
		return
	}
	if err != nil || string(got) != want {
		t.Errorf("%s = %q, %v, want %q", name, got, err, want)
	}
}

// repository returns one with a commit.
func repository(t *testing.T) string {
	t.Helper()
	folder := filepath.Join(t.TempDir(), "zorp")
	must(t, os.Mkdir(folder, 0o755))
	do(t, folder, "init", "-q", "-b", "main")
	write(t, folder, "a.zz", "one\n")
	write(t, folder, "gone.zz", "old\n")
	write(t, folder, "part/b.zz", "b\n")
	write(t, folder, ".gitignore", "*.log\n")
	commit(t, folder)
	return folder
}

func commit(t *testing.T, folder string) {
	t.Helper()
	do(t, folder, "add", "-A")
	do(t, folder, "commit", "-q", "-m", "x")
}

func place(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "trees", "s1")
	return path
}

func create(t *testing.T, opt Options) *Worktree {
	t.Helper()
	if opt.Root == "" {
		opt.Root = place(t)
	}
	if opt.Name == "" {
		opt.Name = "s1"
	}
	w, err := Create(t.Context(), opt)
	must(t, err)
	return w
}

// looks is everything about a repository that a worktree must not change.
func looks(t *testing.T, folder string) string {
	t.Helper()
	return strings.Join([]string{
		do(t, folder, "--no-optional-locks", "status", "--porcelain=v1", "--branch", "--ignored"), do(t, folder, "diff"), do(t, folder, "diff", "--cached"),
		do(t, folder, "stash", "list"), do(t, folder, "for-each-ref"), do(t, folder, "config", "--local", "--list"), do(t, folder, "worktree", "list"),
	}, "\n--\n")
}

// change leaves staged, unstaged, new, deleted, ignored and binary files in a repository.
func change(t *testing.T, folder string) {
	t.Helper()
	write(t, folder, "a.zz", "staged\n")
	do(t, folder, "add", "a.zz")
	write(t, folder, "a.zz", "staged\nand more\n")
	must(t, os.Remove(filepath.Join(folder, "gone.zz")))
	write(t, folder, "new dir/ü.bin", "\x00\x01")
	write(t, folder, "debug.log", "noise")
	write(t, folder, ".muxon/sessions/x/trace.jsonl", "{}")
	write(t, folder, ".muxon/skills/zorp/SKILL.md", "do it")
}

func TestCreateFromTheLastCommit(t *testing.T) {
	t.Parallel()
	project := repository(t)
	change(t, project)
	w := create(t, Options{Project: project})
	if w.Folder != w.Root || w.Branch != "muxon/s1" || w.Commit != do(t, project, "rev-parse", "main") || w.Problems != nil {
		t.Errorf("Create() = %+v", w)
	}
	has(t, w.Folder, "a.zz", "one\n")
	has(t, w.Folder, "gone.zz", "old\n")
	has(t, w.Folder, "new dir/ü.bin", "")
	if got := do(t, w.Folder, "status", "--porcelain", "--branch"); got != "## muxon/s1" {
		t.Errorf("the worktree has the status %q", got)
	}
}

func TestCreateWithUncommittedChanges(t *testing.T) {
	t.Parallel()
	project := repository(t)
	change(t, project)
	before := looks(t, project)
	w := create(t, Options{Project: project, Uncommitted: true})
	has(t, w.Folder, "a.zz", "staged\nand more\n")
	has(t, w.Folder, "gone.zz", "")
	has(t, w.Folder, "new dir/ü.bin", "\x00\x01")
	has(t, w.Folder, "debug.log", "")
	has(t, w.Folder, ".muxon/sessions/x/trace.jsonl", "")
	has(t, w.Folder, ".muxon/skills/zorp/SKILL.md", "do it")
	if got := do(t, w.Folder, "-c", "core.quotepath=false", "status", "--porcelain"); got != "M a.zz\n D gone.zz\n?? .muxon/\n?? \"new dir/\"" {
		t.Errorf("the worktree has the status %q", got)
	}
	if untouched, err := w.Untouched(t.Context()); !untouched || err != nil {
		t.Errorf("Untouched() = %t, %v", untouched, err)
	}
	must(t, w.Remove(t.Context()))
	if after := looks(t, project); after != before {
		t.Errorf("the project was\n%s\n\nand is\n%s", before, after)
	}
	if _, err := os.Stat(filepath.Dir(w.Root)); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the folder of the worktrees is left: %v", err)
	}
}

func TestCreateForAPartOfARepository(t *testing.T) {
	t.Parallel()
	project := repository(t)
	do(t, project, "checkout", "-q", "--detach")
	part := filepath.Join(project, "part")
	w := create(t, Options{Project: part})
	if w.Folder != filepath.Join(w.Root, "part") {
		t.Errorf("the session works in %s, the worktree is %s", w.Folder, w.Root)
	}
	has(t, w.Folder, "b.zz", "b\n")

	write(t, project, "fresh/c.zz", "c\n")
	fresh := Options{Project: filepath.Join(project, "fresh"), Name: "s2", Root: place(t)}
	refused(t, project, fresh, ErrNotThere)
	fresh.Uncommitted = true
	has(t, create(t, fresh).Folder, "c.zz", "c\n")
}

// refused checks that a worktree can't be made, and that nothing of it is left. Without want,
// any error is fine.
func refused(t *testing.T, project string, opt Options, want error) {
	t.Helper()
	before := ""
	if project != "" {
		before = looks(t, project)
	}
	if w, err := Create(t.Context(), opt); w != nil || err == nil || want != nil && !errors.Is(err, want) {
		t.Errorf("Create() = %+v, %v, want %v", w, err, want)
	}
	if _, err := os.Lstat(opt.Root); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("%s is left: %v", opt.Root, err)
	}
	if project != "" {
		if after := looks(t, project); after != before {
			t.Errorf("the project was\n%s\n\nand is\n%s", before, after)
		}
	}
}

func TestCreateRefuses(t *testing.T) {
	t.Parallel()
	project := repository(t)
	empty := filepath.Join(t.TempDir(), "empty")
	must(t, os.Mkdir(empty, 0o755))
	refused(t, "", Options{Project: empty, Root: place(t), Name: "s1"}, git.ErrNoRepository)
	do(t, empty, "init", "-q")
	write(t, empty, "a.zz", "a")
	refused(t, "", Options{Project: empty, Root: place(t), Name: "s1"}, ErrNoCommits)
	refused(t, project, Options{Project: project, Root: place(t), Name: "no..name"}, nil)

	do(t, project, "checkout", "-q", "-b", "other")
	write(t, project, "a.zz", "theirs\n")
	commit(t, project)
	do(t, project, "checkout", "-q", "main")
	write(t, project, "a.zz", "ours\n")
	commit(t, project)
	merge := exec.Command("git", "-c", "user.name=Zorp", "-c", "user.email=zorp@example.com", "merge", "other")
	merge.Dir = project
	if out, err := merge.CombinedOutput(); err == nil {
		t.Fatalf("there is no conflict: %s", out)
	}
	opt := Options{Project: project, Root: place(t), Name: "s1", Uncommitted: true}
	before := looks(t, project)
	_, err := Create(t.Context(), opt)
	if conflict, ok := errors.AsType[*ConflictError](err); !ok || conflict.File != "a.zz" || looks(t, project) != before {
		t.Errorf("with a conflict, Create() = %v", err)
	}
	opt.Uncommitted = false
	has(t, create(t, opt).Folder, "a.zz", "ours\n")

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := Create(ctx, Options{Project: project, Root: place(t), Name: "s3"}); !errors.Is(err, context.Canceled) {
		t.Errorf("Create() after a cancel = %v", err)
	}
}

func TestCreateWithoutGit(t *testing.T) {
	project := repository(t)
	t.Setenv("PATH", t.TempDir())
	if _, err := Create(t.Context(), Options{Project: project, Root: place(t), Name: "s4"}); !errors.Is(err, git.ErrNotInstalled) {
		t.Errorf("Create() without git = %v", err)
	}
}

func TestCreateKeepsWhatIsThere(t *testing.T) {
	t.Parallel()
	project := repository(t)
	root := place(t)
	write(t, root, "mine.zz", "mine")
	if _, err := Create(t.Context(), Options{Project: project, Root: root, Name: "s1"}); !errors.Is(err, fs.ErrExist) {
		t.Errorf("Create() in a folder that is there = %v", err)
	}
	has(t, root, "mine.zz", "mine")

	do(t, project, "branch", "muxon/s1")
	if w := create(t, Options{Project: project}); w.Branch != "muxon-s1" {
		t.Errorf("beside the branch muxon/s1, the branch is %s", w.Branch)
	}
	if w := create(t, Options{Project: project}); w.Branch != "muxon-s1-2" {
		t.Errorf("beside two such branches, the branch is %s", w.Branch)
	}
	do(t, project, "branch", "-D", "muxon/s1")
	do(t, project, "branch", "muxon")
	if w := create(t, Options{Project: project, Name: "s2"}); w.Branch != "muxon-s2" {
		t.Errorf("beside the branch muxon, the branch is %s", w.Branch)
	}
}

func TestSubmodules(t *testing.T) {
	t.Parallel()
	inner, library, project := repository(t), repository(t), repository(t)
	do(t, library, "submodule", "--quiet", "add", inner, "in ner")
	commit(t, library)
	do(t, project, "submodule", "--quiet", "add", library, "libs/one")
	do(t, project, "submodule", "--quiet", "add", library, "two")
	do(t, project, "submodule", "--quiet", "update", "--init", "--recursive", "libs/one")
	commit(t, project)
	do(t, project, "submodule", "--quiet", "deinit", "--force", "two")
	write(t, project, "libs/one/a.zz", "changed\n")
	write(t, project, "libs/one/in ner/new.zz", "new\n")

	clean := create(t, Options{Project: project})
	has(t, clean.Folder, "libs/one/a.zz", "one\n")
	has(t, clean.Folder, "libs/one/in ner/a.zz", "one\n")
	has(t, clean.Folder, "two/a.zz", "")
	if got := do(t, clean.Folder, "status", "--porcelain"); got != "" || clean.Problems != nil {
		t.Errorf("status %q, problems %q", got, clean.Problems)
	}
	before := looks(t, project)
	changed := create(t, Options{Project: project, Name: "s2", Uncommitted: true})
	has(t, changed.Folder, "libs/one/a.zz", "changed\n")
	has(t, changed.Folder, "libs/one/in ner/new.zz", "new\n")
	if untouched, err := changed.Untouched(t.Context()); !untouched || err != nil {
		t.Errorf("Untouched() = %t, %v", untouched, err)
	}
	write(t, changed.Folder, "libs/one/in ner/new.zz", "newer\n")
	if untouched, err := changed.Untouched(t.Context()); untouched || err != nil {
		t.Errorf("after a change in a submodule, Untouched() = %t, %v", untouched, err)
	}
	has(t, project, "libs/one/in ner/new.zz", "new\n")
	must(t, changed.Remove(t.Context()))
	if after := looks(t, project); after != before {
		t.Errorf("the project was\n%s\n\nand is\n%s", before, after)
	}
	if got := do(t, filepath.Join(project, "libs", "one"), "worktree", "list"); strings.Count(got, "\n") != 1 {
		t.Errorf("the submodule has the worktrees\n%s", got)
	}

	do(t, project, "update-index", "--cacheinfo", "160000,"+strings.Repeat("ab", 20)+",libs/one")
	do(t, project, "commit", "-q", "-m", "a commit that was not fetched")
	lacks := create(t, Options{Project: project, Name: "s3"})
	if len(lacks.Problems) != 1 || !strings.Contains(lacks.Problems[0], "libs/one") {
		t.Errorf("problems = %q", lacks.Problems)
	}
}

func TestUntouched(t *testing.T) {
	t.Parallel()
	project := repository(t)
	for name, touch := range map[string]func(w *Worktree){
		"a changed file":  func(w *Worktree) { write(t, w.Folder, "a.zz", "two\n") },
		"a new file":      func(w *Worktree) { write(t, w.Folder, "c.zz", "c") },
		"an ignored file": func(w *Worktree) { write(t, w.Folder, "x.log", "x") },
		"a commit": func(w *Worktree) {
			write(t, w.Folder, "a.zz", "two\n")
			commit(t, w.Folder)
		},
	} {
		w := create(t, Options{Project: project, Name: strings.ReplaceAll(name, " ", "-")})
		write(t, w.Folder, ".muxon/shadow/git/x", "x")
		if untouched, err := w.Untouched(t.Context()); !untouched || err != nil {
			t.Fatalf("at first, Untouched() = %t, %v", untouched, err)
		}
		touch(w)
		if untouched, err := w.Untouched(t.Context()); untouched || err != nil {
			t.Errorf("after %s, Untouched() = %t, %v", name, untouched, err)
		}
	}
}

func TestLongPaths(t *testing.T) {
	t.Parallel()
	project := repository(t)
	deep := strings.Repeat("a-rather-long-folder-name/", 9) + "file.zz"
	write(t, project, deep, "deep\n")
	commit(t, project)
	write(t, project, deep, "deeper\n")
	w := create(t, Options{Project: project, Uncommitted: true})
	if runtime.GOOS == "windows" && len(filepath.Join(w.Folder, deep)) < 260 {
		t.Fatal("the path is not long")
	}
	has(t, w.Folder, deep, "deeper\n")
	if found, err := git.Uncommitted(t.Context(), w.Folder); err != nil || len(found.Files) != 1 {
		t.Errorf("Uncommitted() = %+v, %v", found.Files, err)
	}
	must(t, w.Remove(t.Context()))
	if _, err := os.Lstat(w.Root); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the worktree is left: %v", err)
	}
}

func TestPath(t *testing.T) {
	home := t.TempDir()
	t.Setenv("MUXON_HOME", home)
	for project, want := range map[string]string{
		filepath.Join("x", "zorp"):                         "zorp",
		string(filepath.Separator):                         "project",
		filepath.Join("x", strings.Repeat("ü", 30)):        strings.Repeat("ü", 24),
		filepath.Join("x", strings.Repeat("a", 23)+". bc"): strings.Repeat("a", 23),
	} {
		if got, err := Path(project, "s1"); err != nil || got != filepath.Join(home, "worktrees", want, "s1") {
			t.Errorf("Path(%s) = %s, %v", project, got, err)
		}
	}
}
