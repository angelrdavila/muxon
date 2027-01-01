package session

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/angelrdavila/muxon/harness/internal/workspace"
)

func TestGCKeepsRefsOfFreshSession(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"GIT_AUTHOR", "GIT_COMMITTER"} {
		t.Setenv(name+"_NAME", "muxon")
		t.Setenv(name+"_EMAIL", "muxon@example.com")
	}
	if out, err := exec.Command("git", "init", root).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v %s", err, out)
	}
	id := NewID()
	if err := os.MkdirAll(filepath.Join(root, ".muxon", "sessions", id), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := workspace.EnsureSessionBase(root, id); err != nil {
		t.Fatal(err)
	}
	n, err := GC(root, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Errorf("GC() = %d, want 0", n)
	}
	ref := "refs/muxon/sessions/" + id + "/base"
	if out, err := exec.Command("git", "-C", root, "rev-parse", "--verify", ref).CombinedOutput(); err != nil {
		t.Errorf("%s is gone: %s", ref, out)
	}
}
