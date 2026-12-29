package workspace

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestIdentifyTreeMatchesTheCommit(t *testing.T) {
	root := t.TempDir()
	run := func(args ...string) string {
		t.Helper()
		out, err := git(t.Context(), root, nil, args...)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	write := func(name, text string) {
		t.Helper()
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	run("init", "-q")
	run("config", "user.email", "t@example.com")
	run("config", "user.name", "t")
	write("a.txt", "one\n")
	write("built.txt", "tracked although ignored\n")
	run("add", "-A")
	run("commit", "-qm", "base")
	base := run("rev-parse", "HEAD")
	run("remote", "add", "origin", "https://ana:token@git.example.com/team/app.git")

	write(".gitignore", "built.txt\n*.log\n")
	write("a.txt", "two\n")
	write("new/b.txt", "new\n")
	write("x.log", "ignored\n")
	write(".muxon/trace.jsonl", "muxon's own\n")

	id, err := Identify(t.Context(), root)
	if err != nil {
		t.Fatal(err)
	}
	if id.Repository != "https://git.example.com/team/app.git" || id.BaseCommit != base {
		t.Errorf("Identify() = %+v, want the remote without its login, and base %s", id, base)
	}
	if staged := run("diff", "--cached", "--name-only"); staged != "" {
		t.Errorf("the user's index changed: %s", staged)
	}
	run("add", "a.txt", "new", ".gitignore")
	run("commit", "-qm", "work")
	if want := run("rev-parse", "HEAD^{tree}"); id.Tree != want {
		t.Errorf("Tree = %s, want the commit's tree %s", id.Tree, want)
	}
}

// A file that changes in the same moment in which git adds it, without a change in
// size, looks unchanged unless git knows when the index was written.
func TestIdentifySeesAChangeInTheSameMoment(t *testing.T) {
	root := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		if _, err := git(t.Context(), root, nil, args...); err != nil {
			t.Fatal(err)
		}
	}
	file, index := filepath.Join(root, "a.txt"), filepath.Join(root, ".git", "index")
	moment := time.Now().Add(-time.Hour).Truncate(time.Second)
	set := func(text string) {
		t.Helper()
		if err := errors.Join(os.WriteFile(file, []byte(text), 0o600), os.Chtimes(file, moment, moment)); err != nil {
			t.Fatal(err)
		}
	}
	run("init", "-q")
	set("one")
	run("add", "-A")
	before, err := Identify(t.Context(), root)
	if err != nil {
		t.Fatal(err)
	}
	set("two")
	if err := os.Chtimes(index, moment, moment); err != nil {
		t.Fatal(err)
	}
	after, err := Identify(t.Context(), root)
	if err != nil || after.Tree == before.Tree {
		t.Errorf("Identify() = %+v, %v; want another tree than %s", after, err, before.Tree)
	}
}

func TestIdentifyOutsideGit(t *testing.T) {
	root := filepath.Join(t.TempDir(), "plain")
	if err := os.Mkdir(root, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_CEILING_DIRECTORIES", filepath.Dir(root))
	id, err := Identify(t.Context(), root)
	if err != nil || id != (Identity{Repository: "plain"}) {
		t.Errorf("Identify() = %+v, %v; want only the folder name", id, err)
	}
}
