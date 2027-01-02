package checkpoint

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func write(t *testing.T, root, name, content string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// tree returns the content of every file and folder outside .muxon, without links.
func tree(t *testing.T, root string) map[string]string {
	t.Helper()
	got := map[string]string{}
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		rel = filepath.ToSlash(rel)
		switch {
		case rel == ".muxon" || rel == ".git":
			return filepath.SkipDir
		case rel == ".":
		case d.IsDir():
			got[rel+"/"] = ""
		case !d.Type().IsRegular():
		default:
			b, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			got[rel] = string(b)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func wantTree(t *testing.T, root string, want map[string]string) {
	t.Helper()
	got := tree(t, root)
	if len(got) != len(want) {
		t.Errorf("workspace = %v, want %v", got, want)
		return
	}
	for name, content := range want {
		if have, ok := got[name]; !ok || have != content {
			t.Errorf("%s = %q (present %t), want %q", name, have, ok, content)
		}
	}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func undo(t *testing.T, s *Store) ([]string, []string) {
	t.Helper()
	res, err := s.Undo()
	must(t, err)
	return res.Restored, res.Unsaved
}

func TestUndoRestoresEdits(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		edit func(t *testing.T, root string, s *Store)
	}{
		{"changed file", func(t *testing.T, root string, s *Store) {
			must(t, s.Save("x/index.zz"))
			write(t, root, "x/index.zz", "new")
		}},
		{"same name in two folders", func(t *testing.T, root string, s *Store) {
			must(t, s.Save("x/index.zz"))
			write(t, root, "x/index.zz", "1")
			must(t, s.Save("y/index.zz"))
			write(t, root, "y/index.zz", "2")
		}},
		{"file changed twice in one batch", func(t *testing.T, root string, s *Store) {
			for _, content := range []string{"1", "2"} {
				must(t, s.Save("x/index.zz"))
				write(t, root, "x/index.zz", content)
				must(t, s.Seal())
			}
		}},
		{"new file in new folders", func(t *testing.T, root string, s *Store) {
			must(t, s.Save("a/b/c.txt"))
			write(t, root, "a/b/c.txt", "new")
		}},
		{"deleted folder", func(t *testing.T, root string, s *Store) {
			must(t, s.Save("x"))
			must(t, os.RemoveAll(filepath.Join(root, "x")))
		}},
		{"moved folder", func(t *testing.T, root string, s *Store) {
			must(t, s.SaveMove("x", "moved"))
			must(t, os.Rename(filepath.Join(root, "x"), filepath.Join(root, "moved")))
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := t.TempDir()
			write(t, root, "x/index.zz", "X\r\n")
			write(t, root, "y/index.zz", "Y")
			before := tree(t, root)
			s := New(root, "s")
			s.Begin()
			tt.edit(t, root, s)
			must(t, s.Seal())
			// A new store stands for a resumed session.
			undo(t, New(root, "s"))
			wantTree(t, root, before)
			if _, err := s.Undo(); !errors.Is(err, ErrNone) {
				t.Errorf("second Undo() error = %v, want ErrNone", err)
			}
		})
	}
}

func TestUndoStepsBack(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	write(t, root, "f", "0")
	for _, content := range []string{"1", "2", "3"} {
		// Each run of a session has its own store.
		s := New(root, "s")
		s.Begin()
		must(t, s.Save("f"))
		write(t, root, "f", content)
		must(t, s.Seal())
	}
	for _, want := range []string{"2", "1", "0"} {
		if files, _ := undo(t, New(root, "s")); !slices.Equal(files, []string{"f"}) {
			t.Errorf("files = %v", files)
		}
		wantTree(t, root, map[string]string{"f": want})
	}
}

func TestNextUndo(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	write(t, root, "f", "0")
	s := New(root, "s")
	if _, err := s.NextUndo(); !errors.Is(err, ErrNone) {
		t.Errorf("NextUndo() without changes = %v, want ErrNone", err)
	}
	wantTree(t, root, map[string]string{"f": "0"})
	if _, err := os.Stat(filepath.Join(root, ".muxon")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("NextUndo() made a folder: %v", err)
	}
	must(t, s.Save("f"))
	write(t, root, "f", "1")
	must(t, s.Seal())
	s.Begin()
	must(t, s.Save("b", "a"))
	write(t, root, "a", "A")
	write(t, root, "b", "B")
	must(t, s.Seal())
	s.current.addUnsaved("gone")
	must(t, s.current.write())

	for _, want := range []string{"[a b] [gone]", "[f] []"} {
		for range 2 {
			next, err := New(root, "s").NextUndo()
			must(t, err)
			if got := fmt.Sprint(next.Restored, next.Unsaved); got != want {
				t.Errorf("NextUndo() = %s, want %s", got, want)
			}
		}
		files, unsaved := undo(t, New(root, "s"))
		if got := fmt.Sprint(files, unsaved); got != want {
			t.Errorf("Undo() = %s, but NextUndo() said %s", got, want)
		}
	}
	if _, err := s.NextUndo(); !errors.Is(err, ErrNone) {
		t.Errorf("NextUndo() at the end = %v, want ErrNone", err)
	}
}

func TestUndoKeepsForeignChanges(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	write(t, root, "a", "A")
	write(t, root, "b", "B")
	s := New(root, "s")
	must(t, s.Save("a", "b"))
	write(t, root, "a", "A2")
	write(t, root, "b", "B2")
	must(t, s.Seal())
	write(t, root, "b", "by the user")

	var changed *ChangedError
	if _, err := s.Undo(); !errors.As(err, &changed) || !slices.Equal(changed.Files, []string{"b"}) {
		t.Fatalf("Undo() error = %v, want a conflict on b", err)
	}
	wantTree(t, root, map[string]string{"a": "A2", "b": "by the user"})
}

func TestUndoCommand(t *testing.T) {
	t.Parallel()
	for _, inGit := range []bool{false, true} {
		t.Run(map[bool]string{false: "plain folder", true: "git repository"}[inGit], func(t *testing.T) {
			root := t.TempDir()
			if inGit {
				cmd := exec.Command("git", "init", "-q")
				cmd.Dir = root
				must(t, cmd.Run())
			}
			write(t, root, ".gitattributes", "* text=auto eol=lf\n")
			write(t, root, "crlf.txt", "a\r\nb\r\n")
			write(t, root, "gone.bin", "\x00\x01")
			write(t, root, "same.txt", "same")
			before := tree(t, root)

			s := New(root, "s")
			ctx := context.Background()
			s.BeforeCommand(ctx)
			write(t, root, "crlf.txt", "changed")
			write(t, root, "new.txt", "new")
			must(t, os.Remove(filepath.Join(root, "gone.bin")))
			must(t, s.AfterCommand(ctx, []string{"new.txt"}, []string{"crlf.txt", "gone.bin"}, nil))

			if inGit {
				cmd := exec.Command("git", "status", "--porcelain", "-uall")
				cmd.Dir = root
				out, err := cmd.Output()
				must(t, err)
				if strings.Contains(string(out), ".muxon") {
					t.Errorf("snapshots show up in the user's repository:\n%s", out)
				}
			}
			files, unsaved := undo(t, s)
			if want := []string{"crlf.txt", "gone.bin", "new.txt"}; !slices.Equal(files, want) || len(unsaved) > 0 {
				t.Errorf("Undo() = %v, %v, want %v", files, unsaved, want)
			}
			wantTree(t, root, before)
			must(t, Prune(ctx, root))
		})
	}
}

func TestUndoReportsFilesWithoutACopy(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	write(t, root, ".gitignore", "local.cfg\n")
	write(t, root, "local.cfg", "old")
	s := New(root, "s")
	ctx := context.Background()
	s.BeforeCommand(ctx)
	write(t, root, "local.cfg", "new")
	must(t, s.AfterCommand(ctx, nil, []string{"local.cfg"}, nil))
	files, unsaved := undo(t, s)
	if len(files) != 0 || !slices.Equal(unsaved, []string{"local.cfg"}) {
		t.Errorf("Undo() = %v, %v, want local.cfg unsaved", files, unsaved)
	}
}

func TestUndoSkipsFailedEdits(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	write(t, root, "f", "0")
	s := New(root, "s")
	must(t, s.Save("f"))
	write(t, root, "f", "1")
	must(t, s.Seal())
	s.Begin()
	must(t, s.Save("f"))
	must(t, s.Seal())
	if files, _ := undo(t, s); !slices.Equal(files, []string{"f"}) {
		t.Errorf("files = %v, want f", files)
	}
	wantTree(t, root, map[string]string{"f": "0"})
}

func TestSaveRejectsPathsOutside(t *testing.T) {
	t.Parallel()
	s := New(t.TempDir(), "s")
	for _, path := range []string{"..", "../x", "a/../../x"} {
		if err := s.Save(path); err == nil {
			t.Errorf("Save(%q) succeeded", path)
		}
	}
}

func TestCheckpointsAreLimited(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	s := New(root, "s")
	for range keep + 5 {
		s.Begin()
		must(t, s.Save("f"))
		must(t, s.Seal())
	}
	if n, err := s.numbers(); err != nil || len(n) != keep || n[len(n)-1] != keep+5 {
		t.Errorf("numbers() = %v, %v, want the newest %d", n, err, keep)
	}
}

func TestUndoCaseOnlyRename(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	write(t, root, "Foo.txt", "old")
	write(t, root, "Src/a.txt", "a")
	s := New(root, "s")
	ctx := context.Background()
	s.BeforeCommand(ctx)
	must(t, os.Rename(filepath.Join(root, "Foo.txt"), filepath.Join(root, "foo.txt")))
	must(t, os.Rename(filepath.Join(root, "Src"), filepath.Join(root, "src")))
	must(t, s.AfterCommand(ctx, []string{"foo.txt", "src/a.txt"}, []string{"Foo.txt", "Src/a.txt"}, nil))
	undo(t, s)
	for name, want := range map[string]string{"Foo.txt": "old", "Src/a.txt": "a"} {
		if b, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(name))); err != nil || string(b) != want {
			t.Errorf("%s = %q, %v, want %q", name, b, err, want)
		}
	}
}

func TestUndoKeepsWhatItReplaces(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	write(t, root, "a", "old")
	s := New(root, "s")
	ctx := context.Background()
	s.BeforeCommand(ctx)
	write(t, root, "a", "new")
	write(t, root, "sub/moved in", "only copy")
	must(t, s.AfterCommand(ctx, []string{"sub/moved in"}, []string{"a"}, nil))
	res, err := s.Undo()
	must(t, err)
	kept := tree(t, filepath.Join(root, filepath.FromSlash(res.Kept)))
	if res.Kept == "" || kept["a"] != "new" || kept["sub/moved in"] != "only copy" {
		t.Errorf("kept in %q: %v", res.Kept, kept)
	}
}

// link makes something at path that undo can't copy or that leaves the workspace.
func link(t *testing.T, target, path string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		if out, err := exec.Command("cmd", "/c", "mklink", "/J", path, target).CombinedOutput(); err != nil {
			t.Fatalf("mklink: %v: %s", err, out)
		}
		return
	}
	must(t, os.Symlink(target, path))
}

func TestUndoWithLinksOutOfTheWorkspace(t *testing.T) {
	t.Parallel()
	root, outside := t.TempDir(), t.TempDir()
	write(t, outside, "theirs", "untouched")
	write(t, root, "pkg/a", "A")
	link(t, outside, filepath.Join(root, "pkg", "link"))
	s := New(root, "s")
	must(t, s.SaveMove("pkg", "moved"))
	must(t, os.Rename(filepath.Join(root, "pkg"), filepath.Join(root, "moved")))
	must(t, s.Seal())
	s.Begin()
	must(t, s.Save("b"))
	write(t, root, "b", "B")
	link(t, outside, filepath.Join(root, "new-link"))
	must(t, s.AfterCommand(context.Background(), []string{"new-link"}, nil, nil))

	undo(t, s)
	undo(t, s)
	got := tree(t, filepath.Join(root, "pkg"))
	if got["a"] != "A" {
		t.Errorf("pkg = %v, want a back", got)
	}
	if _, err := os.Lstat(filepath.Join(root, "b")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("b is still there: %v", err)
	}
	wantTree(t, outside, map[string]string{"theirs": "untouched"})
}

func TestSnapshotSurvivesTrouble(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	write(t, root, "a", "old")
	write(t, root, "nested/b", "in a repository without a commit")
	cmd := exec.Command("git", "init", "-q", filepath.Join(root, "nested"))
	must(t, cmd.Run())
	s := New(root, "s")
	must(t, os.MkdirAll(filepath.Dir(s.shadow.index), 0o755))
	must(t, os.WriteFile(s.shadow.index+".lock", nil, 0o600))
	ctx := context.Background()
	s.BeforeCommand(ctx)
	write(t, root, "a", "new")
	must(t, s.AfterCommand(ctx, nil, []string{"a"}, nil))
	if files, unsaved := undo(t, s); !slices.Equal(files, []string{"a"}) || len(unsaved) > 0 {
		t.Errorf("Undo() = %v, %v, want a", files, unsaved)
	}
}
