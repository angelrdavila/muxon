package session_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/angelrdavila/muxon/harness/internal/session"
)

var specNow = time.Date(2026, 6, 30, 12, 0, 0, 0, time.UTC)

const specDay = 24 * time.Hour

func TestSpecGC(t *testing.T) {
	t.Parallel()
	const (
		oldID   = "20260501T090000Z-aaaaaa"
		freshID = "20260629T090000Z-bbbbbb"
	)
	tests := []struct {
		name  string
		files map[string]time.Duration
		refs  []string
		want  int
		dirs  []string
		kept  []string
	}{
		{
			name:  "idle session goes with all its refs",
			files: map[string]time.Duration{oldID + "/trace.jsonl": 20 * specDay, freshID + "/trace.jsonl": specDay},
			refs:  []string{oldID + "/base", oldID + "/cp-1", oldID + "/cp-2", freshID + "/base", freshID + "/cp-1"},
			want:  4, dirs: []string{freshID}, kept: []string{freshID + "/base", freshID + "/cp-1"},
		},
		{
			name:  "old session with a recent trace stays",
			files: map[string]time.Duration{oldID + "/trace.jsonl": specDay},
			refs:  []string{oldID + "/base"},
			want:  0, dirs: []string{oldID}, kept: []string{oldID + "/base"},
		},
		{
			name:  "recent change in a subdirectory counts",
			files: map[string]time.Duration{oldID + "/trace.jsonl": 40 * specDay, oldID + "/snapshots/base/a.txt": 2 * specDay},
			want:  0, dirs: []string{oldID},
		},
		{
			name:  "exactly 14 days is idle",
			files: map[string]time.Duration{oldID + "/trace.jsonl": 14 * specDay},
			want:  1,
		},
		{
			name: "refs without a directory",
			refs: []string{oldID + "/base", oldID + "/cp-1", freshID + "/base", "imported/base"},
			want: 2, kept: []string{freshID + "/base", "imported/base"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := specRepo(t)
			for name, age := range tt.files {
				specFile(t, root, name, specNow.Add(-age))
			}
			specAgeDirs(t, root)
			for _, ref := range append([]string{"../other/keep"}, tt.refs...) {
				specGit(t, root, "update-ref", specRef(ref), "HEAD")
			}
			got, err := session.GC(root, specNow)
			if err != nil {
				t.Fatal(err)
			}
			if got != tt.want {
				t.Errorf("GC() = %d, want %d", got, tt.want)
			}
			if again, err := session.GC(root, specNow); err != nil || again != 0 {
				t.Errorf("second GC() = %d, %v, want 0", again, err)
			}
			var dirs []string
			entries, _ := os.ReadDir(filepath.Join(root, ".muxon", "sessions"))
			for _, e := range entries {
				dirs = append(dirs, e.Name())
			}
			if strings.Join(dirs, " ") != strings.Join(tt.dirs, " ") {
				t.Errorf("directories = %v, want %v", dirs, tt.dirs)
			}
			want := []string{specRef("../other/keep")}
			for _, ref := range tt.kept {
				want = append(want, specRef(ref))
			}
			if got := specGit(t, root, "for-each-ref", "--format=%(refname)", "refs/muxon"); got != strings.Join(want, "\n") {
				t.Errorf("refs:\n%s\nwant:\n%s", got, strings.Join(want, "\n"))
			}
		})
	}
}

func TestSpecGCWithoutGit(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	specFile(t, root, "20260501T090000Z-aaaaaa/trace.jsonl", specNow.Add(-20*specDay))
	specAgeDirs(t, root)
	if got, err := session.GC(root, specNow); err != nil || got != 1 {
		t.Fatalf("GC() = %d, %v, want 1", got, err)
	}
}

func specRef(name string) string {
	if rest, ok := strings.CutPrefix(name, "../"); ok {
		return "refs/muxon/" + rest
	}
	return "refs/muxon/sessions/" + name
}

func specRepo(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	specGit(t, root, "init", "-q")
	specGit(t, root, "-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "-q", "--allow-empty", "-m", "start")
	return root
}

func specGit(t *testing.T, root string, args ...string) string {
	t.Helper()
	out, err := exec.Command("git", append([]string{"-C", root}, args...)...).CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v %s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func specFile(t *testing.T, root, name string, modified time.Time) {
	t.Helper()
	path := filepath.Join(root, ".muxon", "sessions", filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, modified, modified); err != nil {
		t.Fatal(err)
	}
}

func specAgeDirs(t *testing.T, root string) {
	t.Helper()
	old := specNow.Add(-60 * specDay)
	err := filepath.WalkDir(filepath.Join(root, ".muxon"), func(path string, d os.DirEntry, err error) error {
		if err != nil || !d.IsDir() {
			return err
		}
		return os.Chtimes(path, old, old)
	})
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
}
