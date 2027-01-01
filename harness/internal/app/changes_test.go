package app

import (
	"errors"
	"os/exec"
	"strings"
	"testing"

	"github.com/angelrdavila/muxon/harness/internal/checkpoint"
	"github.com/angelrdavila/muxon/harness/internal/git"
)

func TestUncommittedNeedsTrust(t *testing.T) {
	t.Setenv("MUXON_HOME", t.TempDir())
	s := emptySession(t, SessionOptions{})
	if _, err := s.Uncommitted(t.Context()); !errors.Is(err, ErrUntrusted) {
		t.Errorf("Uncommitted() = %v, want ErrUntrusted", err)
	}
	if _, err := s.UncommittedPatch(t.Context(), git.Changes{}, checkpoint.Change{}); !errors.Is(err, ErrUntrusted) {
		t.Errorf("UncommittedPatch() = %v, want ErrUntrusted", err)
	}
	s.TrustOnce()
	if _, err := s.Uncommitted(t.Context()); !errors.Is(err, git.ErrNoRepository) {
		t.Errorf("Uncommitted() = %v, want ErrNoRepository", err)
	}
}

func TestUncommittedShowsTheWorkOfAGoal(t *testing.T) {
	t.Setenv("MUXON_HOME", t.TempDir())
	s := emptySession(t, SessionOptions{Trusted: true})
	if out, err := exec.Command("git", "init", "-q", s.Workspace()).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v %s", err, out)
	}
	writeNote(t, s)
	found, err := s.Uncommitted(t.Context())
	if err != nil || len(found.Files) != 1 || found.Files[0].Path != "notes.zz" {
		t.Fatalf("Uncommitted() = %+v, %v, want only notes.zz", found.Files, err)
	}
	patch, err := s.UncommittedPatch(t.Context(), found, found.Files[0])
	if err != nil || !strings.Contains(patch, "+hello") {
		t.Errorf("UncommittedPatch() = %q, %v", patch, err)
	}
}
