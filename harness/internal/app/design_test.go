package app

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/angelrdavila/muxon/harness/internal/director"
	"github.com/angelrdavila/muxon/harness/internal/provider"
	"github.com/angelrdavila/muxon/harness/internal/provider/scripted"
	"github.com/angelrdavila/muxon/harness/internal/testutil"
)

const (
	designSkillText = "# Write or update the design file"
	designNote      = " says how this project looks."
)

func writeFile(t *testing.T, s *Session, name, text string) {
	t.Helper()
	path := filepath.Join(s.Workspace(), filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func checkDesign(t *testing.T, s *Session, path string, exists bool, goal string) {
	t.Helper()
	gotPath, gotExists := s.DesignFile()
	if gotPath != path || gotExists != exists || s.DesignGoal() != goal {
		t.Errorf("DesignFile() = %q, %t with the goal %q, want %q, %t, %q", gotPath, gotExists, s.DesignGoal(), path, exists, goal)
	}
}

func TestWriteDesign(t *testing.T) {
	t.Setenv("MUXON_HOME", t.TempDir())
	s := testSession(t)
	writeFile(t, s, "muxon.toml", "[verify]\ncommand = \"go version\"\n")
	checkDesign(t, s, "DESIGN.md", false, "Write DESIGN.md")

	events := watch(t, s)
	model := scripted.New([]provider.Response{
		toolCall(t, "write", map[string]string{"path": "DESIGN.md", "content": "# Zorp\n"}),
		{Text: "It covers the output of zorp."},
	})
	connect(t, s, model)
	if err := s.WriteDesign(); err != nil {
		t.Fatal(err)
	}
	seen := until(t, events, isKind[GoalFinished])
	if seen[0] != Event(GoalStarted{Text: "Write DESIGN.md"}) {
		t.Errorf("first event = %#v", seen[0])
	}
	if out := seen[len(seen)-1].(GoalFinished).Outcome; out.State != director.StateDone || out.Reason != "verified" {
		t.Errorf("outcome = %+v", out)
	}
	if got := prompt(model.Requests()[0]); !strings.Contains(got, designSkillText) || strings.Contains(got, designNote) {
		t.Errorf("the goal should start with the skill, and without a note about a file that is not there:\n%s", got)
	}
	checkDesign(t, s, "DESIGN.md", true, "Update DESIGN.md")

	next := scripted.New([]provider.Response{{Text: "Nothing to update."}})
	connect(t, s, next)
	if err := s.WriteDesign(); err != nil {
		t.Fatal(err)
	}
	if seen := until(t, events, isKind[GoalFinished]); seen[0] != Event(GoalStarted{Text: "Update DESIGN.md"}) {
		t.Errorf("first event of the second goal = %#v", seen[0])
	}
	if got := prompt(next.Requests()[0]); !strings.Contains(got, designSkillText) || !strings.Contains(got, "DESIGN.md"+designNote) {
		t.Errorf("the next goal does not know about the file:\n%s", got)
	}
}

func TestWriteDesignAtAnotherPath(t *testing.T) {
	t.Setenv("MUXON_HOME", t.TempDir())
	s := testSession(t)
	writeFile(t, s, "muxon.toml", "[design]\nfile = \"docs/look.md\"\n")
	writeFile(t, s, "DESIGN.md", "not this one")
	checkDesign(t, s, "docs/look.md", false, "Write docs/look.md")
	events := watch(t, s)
	connect(t, s, scripted.New([]provider.Response{{Text: "Hi."}}))
	if err := s.WriteDesign(); err != nil {
		t.Fatal(err)
	}
	if seen := until(t, events, isKind[GoalFinished]); seen[0] != Event(GoalStarted{Text: "Write docs/look.md"}) {
		t.Errorf("first event = %#v", seen[0])
	}
	writeFile(t, s, "docs/look.md", "this one")
	checkDesign(t, s, "docs/look.md", true, "Update docs/look.md")
}

func TestWriteDesignStartsNothing(t *testing.T) {
	t.Setenv("MUXON_HOME", t.TempDir())
	t.Run("without a provider", func(t *testing.T) {
		s := testSession(t)
		if err := s.WriteDesign(); !errors.Is(err, ErrNoProvider) || s.Running() {
			t.Errorf("WriteDesign() = %v, running %t", err, s.Running())
		}
	})
	t.Run("while a goal runs", func(t *testing.T) {
		s := testSession(t)
		stuck := blockingProvider{asked: make(chan struct{}, 1)}
		if err := send(t, s, "wait", stuck); err != nil {
			t.Fatal(err)
		}
		<-stuck.asked
		if err := s.WriteDesign(); !errors.Is(err, ErrBusy) {
			t.Errorf("WriteDesign() = %v, want %v", err, ErrBusy)
		}
	})
	t.Run("in an untrusted workspace", func(t *testing.T) {
		s := NewSession(SessionOptions{Workspace: testutil.CopyFixture(t, "go-failing-test")})
		t.Cleanup(s.Close)
		writeFile(t, s, "muxon.toml", "[design]\nfile = \"docs/look.md\"\n")
		writeFile(t, s, "docs/look.md", "x")
		connect(t, s, scripted.New(nil))
		checkDesign(t, s, "DESIGN.md", false, "Write DESIGN.md")
		if err := s.WriteDesign(); !errors.Is(err, ErrUntrusted) || s.Running() {
			t.Errorf("WriteDesign() = %v, running %t", err, s.Running())
		}
		s.TrustOnce()
		checkDesign(t, s, "docs/look.md", true, "Update docs/look.md")
	})
	t.Run("for a path that leads out", func(t *testing.T) {
		s := testSession(t)
		writeFile(t, s, "muxon.toml", "[design]\nfile = \"../look.md\"\n")
		connect(t, s, scripted.New(nil))
		checkDesign(t, s, "DESIGN.md", false, "Write DESIGN.md")
		if err := s.WriteDesign(); err == nil || !strings.Contains(err.Error(), "../look.md") || s.Running() {
			t.Errorf("WriteDesign() = %v, running %t, want the path refused", err, s.Running())
		}
	})
	t.Run("after the session is closed", func(t *testing.T) {
		s := testSession(t)
		connect(t, s, scripted.New(nil))
		s.Close()
		if err := s.WriteDesign(); !errors.Is(err, ErrClosed) {
			t.Errorf("WriteDesign() = %v, want %v", err, ErrClosed)
		}
	})
}

func TestDesignFileThatCantBeUsedIsToldOncePerSession(t *testing.T) {
	t.Setenv("MUXON_HOME", t.TempDir())
	s := testSession(t)
	writeFile(t, s, "muxon.toml", "[design]\nfile = \"../look.md\"\n")
	events := watch(t, s)
	told := 0
	for range 2 {
		if err := send(t, s, "hello", scripted.New([]provider.Response{{Text: "Hi."}})); err != nil {
			t.Fatal(err)
		}
		for _, ev := range until(t, events, isKind[GoalFinished]) {
			if ev, ok := ev.(EngineEvent); ok && ev.Type == "design.skipped" {
				told++
			}
		}
	}
	if told != 1 {
		t.Errorf("told %d times, want once", told)
	}
}
