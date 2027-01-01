package checkpoint

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// summary writes changes as "added a.txt +2 -0", one per line.
func summary(changes Changes) string {
	var lines []string
	for _, c := range changes.Files {
		line := fmt.Sprintf("%s %s", c.Kind, c.Path)
		if c.From != "" {
			line += " from " + c.From
		}
		if c.Binary {
			line += " binary"
		} else {
			line += fmt.Sprintf(" +%d -%d", c.Added, c.Removed)
		}
		lines = append(lines, line)
	}
	return strings.Join(lines, "\n")
}

func wantChanges(t *testing.T, s *Store, want string) Changes {
	t.Helper()
	changes, err := s.Changes(t.Context())
	must(t, err)
	if got := summary(changes); got != want {
		t.Errorf("changes:\n%s\nwant:\n%s", got, want)
	}
	return changes
}

func TestChanges(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("a line of text\n", 20)
	for name, prepare := range map[string]func(root string){
		"folder": func(string) {},
		"repository": func(root string) {
			if out, err := exec.Command("git", "init", "-q", root).CombinedOutput(); err != nil {
				t.Fatalf("git init: %v %s", err, out)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			prepare(root)
			write(t, root, ".gitignore", "*.log\n")
			write(t, root, "edit.txt", "one\ntwo\n")
			write(t, root, "same.txt", "same\n")
			write(t, root, "gone.txt", "gone\n")
			write(t, root, "old name.txt", long)
			write(t, root, "picture.bin", "a\x00b")
			s := New(root, "s")
			wantChanges(t, s, "")
			must(t, s.Start(t.Context()))
			wantChanges(t, s, "")

			write(t, root, "edit.txt", "one\n2\nthree\n")
			must(t, os.Remove(filepath.Join(root, "gone.txt")))
			must(t, os.Rename(filepath.Join(root, "old name.txt"), filepath.Join(root, "new näme.txt")))
			must(t, New(root, "s").Start(t.Context()))
			write(t, root, "dir/new.txt", "new\n")
			write(t, root, "picture.bin", "a\x00c")
			write(t, root, "large.txt", strings.Repeat("0123456789abcde\n", MaxVersion/16+1))
			write(t, root, "noise.log", "ignored\n")
			changes := wantChanges(t, s, strings.Join([]string{
				"added dir/new.txt +1 -0",
				"modified edit.txt +2 -1",
				"deleted gone.txt +0 -1",
				fmt.Sprintf("added large.txt +%d -0", MaxVersion/16+1),
				"renamed new näme.txt from old name.txt +0 -0",
				"modified picture.bin binary",
			}, "\n"))
			if changes.Incomplete != "" {
				t.Errorf("incomplete: %s", changes.Incomplete)
			}
			for i, want := range []struct {
				lines string
				err   error
			}{
				{"+new\n", nil}, {" one\n-two\n+2\n+three\n", nil}, {"-gone\n", nil}, {"", ErrTooLarge}, {"", nil}, {"", ErrBinary},
			} {
				wantPatch(t, s, changes.Files[i], want.lines, want.err)
			}
			if out, err := exec.Command("git", "-C", root, "for-each-ref").CombinedOutput(); err == nil && len(out) > 0 {
				t.Errorf("the user's repository got refs:\n%s", out)
			}
		})
	}
}

// wantPatch checks the lines of the patch of c, without the headers.
func wantPatch(t *testing.T, s *Store, c Change, want string, wantErr error) {
	t.Helper()
	patch, err := s.Patch(t.Context(), c, 3)
	_, hunk, _ := strings.Cut(patch, "\n@@ ")
	_, got, _ := strings.Cut(hunk, "\n")
	if got != want || !errors.Is(err, wantErr) {
		t.Errorf("Patch(%s) = %q, %v, want %q, %v", c.Path, patch, err, want, wantErr)
	}
}

func TestStoppedSnapshot(t *testing.T) {
	root := t.TempDir()
	for i := range 2000 {
		write(t, root, fmt.Sprintf("%d.txt", i), "x\n")
	}
	var logged bytes.Buffer
	before := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logged, nil)))
	defer slog.SetDefault(before)
	s := New(root, "s")
	must(t, s.shadow.init(t.Context()))
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	go func() {
		// The lock appears when git starts to write.
		for ctx.Err() == nil {
			if _, err := os.Stat(s.shadow.index + ".lock"); err == nil {
				cancel()
			}
			time.Sleep(100 * time.Microsecond)
		}
	}()
	if _, err := s.shadow.writeTree(ctx); !errors.Is(err, context.Canceled) || logged.Len() > 0 {
		t.Errorf("writeTree() = %v, logged %q", err, logged.String())
	}
}

func TestPatchShowsOnlyTheSurroundings(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	lines := make([]string, 5000)
	for i := range lines {
		lines[i] = fmt.Sprintf("line %d\n", i+1)
	}
	write(t, root, "a.txt", strings.Join(lines, ""))
	s := New(root, "s")
	must(t, s.Start(t.Context()))
	lines[9], lines[4899] = "first\n", "second\n"
	write(t, root, "a.txt", strings.Join(lines, ""))
	changes := wantChanges(t, s, "modified a.txt +2 -2")
	patch, err := s.Patch(t.Context(), changes.Files[0], 1)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"@@ -9,3 +9,3 @@ line 8\n line 9\n-line 10\n+first\n line 11\n",
		"@@ -4899,3 +4899,3 @@ line 4898\n line 4899\n-line 4900\n+second\n line 4901\n",
	} {
		if !strings.Contains(patch, want) {
			t.Errorf("the patch has no %q:\n%s", want, patch)
		}
	}
}

func TestChangesShowIgnoredFilesThatToolsEdited(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	write(t, root, ".gitignore", "local.cfg\n")
	write(t, root, "local.cfg", "a\n")
	s := New(root, "s")
	must(t, s.Start(t.Context()))
	for _, name := range []string{"local.cfg", "b.txt"} {
		s.Begin()
		must(t, s.Save(name))
		write(t, root, name, "b\n")
		must(t, s.Seal())
	}
	changes := wantChanges(t, s, "added b.txt +1 -0\nmodified local.cfg +1 -1")
	wantPatch(t, s, changes.Files[1], "-a\n+b\n", nil)
	undo(t, s)
	undo(t, s)
	wantChanges(t, s, "")
}

func TestChangesWithoutASnapshot(t *testing.T) {
	root := t.TempDir()
	write(t, root, "a.txt", "one\n")
	s := New(root, "s")
	path := os.Getenv("PATH")
	t.Setenv("PATH", "")
	if err := s.Start(t.Context()); err == nil {
		t.Fatal("Start() without git = nil")
	}
	must(t, s.Save("a.txt", "b.txt"))
	write(t, root, "a.txt", "two\n")
	write(t, root, "b.txt", "x\x00")
	must(t, s.Seal())
	want := "modified a.txt +1 -1\nadded b.txt binary"
	if changes := wantChanges(t, s, want); !strings.Contains(changes.Incomplete, "undo knows") {
		t.Errorf("incomplete = %q", changes.Incomplete)
	}

	t.Setenv("PATH", path)
	must(t, s.Start(t.Context()))
	if changes := wantChanges(t, s, want); changes.Incomplete == "" {
		t.Error("a snapshot from the middle of the session counts as its start")
	}
}

func TestPruneKeepsTheStartOfSessions(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	write(t, root, "a.txt", "one\n")
	kept, gone := New(root, "kept session"), New(root, "gone")
	must(t, kept.Start(t.Context()))
	must(t, gone.Start(t.Context()))
	must(t, os.RemoveAll(filepath.Join(root, ".muxon", "sessions", "gone")))
	must(t, Prune(t.Context(), root))
	refs, err := kept.shadow.git(t.Context(), nil, "for-each-ref", "--format=%(refname)")
	must(t, err)
	if got := strings.TrimSpace(string(refs)); got != kept.startRef() {
		t.Errorf("refs = %q, want only %q", got, kept.startRef())
	}
	write(t, root, "a.txt", "two\n")
	wantChanges(t, kept, "modified a.txt +1 -1")
}

func TestNewSessionReadsOnlyWhatChanged(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	write(t, root, "a.txt", "one\n")
	must(t, New(root, "first").Start(t.Context()))
	second := newShadow(root, filepath.Join(root, ".muxon", "sessions", "second", "snapshots", "index"))
	second.seedIndex()
	files, err := second.git(t.Context(), nil, "ls-files")
	must(t, err)
	if !strings.Contains(string(files), "a.txt") {
		t.Errorf("the index of a new session starts with %q", files)
	}
}
