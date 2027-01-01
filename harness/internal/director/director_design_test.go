package director

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/angelrdavila/muxon/harness/internal/provider"
	"github.com/angelrdavila/muxon/harness/internal/testutil"
)

const designNote = " says how this project looks. Read it before you change or mock up something that the user sees."

func TestDesignFileCountsFromTheNextGoalOn(t *testing.T) {
	for _, protocol := range []string{"native", "two_step"} {
		t.Run(protocol, func(t *testing.T) {
			t.Setenv("MUXON_HOME", t.TempDir())
			dir := testutil.CopyFixture(t, "go-failing-test")
			goal := func(calls ...provider.Response) skillResult {
				t.Helper()
				got := skillRun{protocol: protocol, calls: calls, edit: func(cfg *Config) {
					cfg.Workspace, cfg.VerifyArgv, cfg.Skills = dir, []string{"go", "version"}, []string{"design-file"}
				}}.run(t)
				if got.err != nil || got.out.State != StateDone {
					t.Fatalf("outcome = %+v, %v", got.out, got.err)
				}
				return got
			}

			calls := useTool(t, protocol, "1", "write", map[string]any{"path": "DESIGN.md", "content": "# Zorp\n\nAll is #0f0.\n"})
			calls = append(calls, useTool(t, protocol, "2", "finish", map[string]any{"summary": "written"})...)
			got := goal(calls...)
			if text, err := os.ReadFile(filepath.Join(dir, "DESIGN.md")); err != nil || !strings.Contains(string(text), "#0f0") {
				t.Fatalf("DESIGN.md = %q, %v", text, err)
			}
			first := got.requests[0].Messages[0].Content
			if strings.Contains(first, designNote) || !strings.Contains(historyText(got.requests[0].Messages), "# Write or update the design file") {
				t.Errorf("the first goal should start with the skill and without the note:\n%s", first)
			}
			for i, req := range got.requests {
				if req.Messages[0].Content != first {
					t.Errorf("the system prompt changed with request %d:\n%s", i, req.Messages[0].Content)
				}
			}

			next := goal(useTool(t, protocol, "3", "finish", map[string]any{"summary": "nothing to do"})...)
			if system := next.requests[0].Messages[0].Content; strings.Count(system, "DESIGN.md"+designNote) != 1 || strings.Contains(system, "#0f0") {
				t.Errorf("the next goal should name the file once, without its text:\n%s", system)
			}
		})
	}
}

func TestDesignFileThatCantBeUsedIsReported(t *testing.T) {
	t.Setenv("MUXON_HOME", t.TempDir())
	dir := testutil.CopyFixture(t, "go-failing-test")
	if err := os.WriteFile(filepath.Join(dir, "muxon.toml"), []byte("[design]\nfile = '../zorp.md'\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	got := skillRun{protocol: "native", calls: []provider.Response{{Text: "Hi."}}, edit: func(cfg *Config) { cfg.Workspace = dir }}.run(t)
	if got.err != nil || got.out.State != StateDone {
		t.Fatalf("outcome = %+v, %v", got.out, got.err)
	}
	var told []string
	for _, ev := range got.events {
		if ev.Type == "design.skipped" {
			told = append(told, ev.Error)
		}
	}
	if len(told) != 1 || told[0] != "[design] file: path escapes workspace: ../zorp.md" || !strings.Contains(got.trace, `"type":"design.skipped"`) {
		t.Errorf("design.skipped = %q, want the reason once, also in the trace", told)
	}
	if strings.Contains(got.last(t), designNote) {
		t.Errorf("the prompt names a design file:\n%s", got.last(t))
	}
}
