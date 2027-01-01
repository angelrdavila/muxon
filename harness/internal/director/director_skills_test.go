package director

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/angelrdavila/muxon/harness/internal/contextengine"
	"github.com/angelrdavila/muxon/harness/internal/observability"
	"github.com/angelrdavila/muxon/harness/internal/provider"
	"github.com/angelrdavila/muxon/harness/internal/provider/scripted"
	"github.com/angelrdavila/muxon/harness/internal/testutil"
)

const noSkillsLine = "\n\nSkills: (none)\n"

// writeSkill writes a skill whose body is a text that no prompt contains without it.
func writeSkill(t *testing.T, root, name, body string) {
	t.Helper()
	path := filepath.Join(root, "skills", name, "SKILL.md")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	text := fmt.Sprintf("---\nname: %s\ndescription: How to %s here\n---\n%s\n", name, name, body)
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

// useTool is how a model calls a tool in the given protocol.
func useTool(t *testing.T, protocol, id, name string, args map[string]any) []provider.Response {
	t.Helper()
	if protocol == "native" {
		return []provider.Response{call(t, id, name, args)}
	}
	raw, err := json.Marshal(args)
	if err != nil {
		t.Fatal(err)
	}
	return []provider.Response{{Text: fmt.Sprintf(`{"tool":%q}`, name)}, {Text: string(raw)}}
}

type skillRun struct {
	protocol string
	window   int
	calls    []provider.Response
	edit     func(*Config)
}

type skillResult struct {
	out      Outcome
	err      error
	requests []provider.Request
	events   []observability.Event
	trace    string
}

func (r skillRun) run(t *testing.T) skillResult {
	t.Helper()
	manifest := manifestWithParallel(t, false)
	worker, err := manifest.ResolveRole("worker")
	if err != nil {
		t.Fatal(err)
	}
	worker.Capabilities.ToolProtocol = r.protocol
	if r.window > 0 {
		worker.Capabilities.ContextWindow = r.window
	}
	model := scripted.New(r.calls)
	cfg := Config{
		Goal: "zorp it", Workspace: testutil.CopyFixture(t, "go-failing-test"), Trusted: true, Interactive: true,
		RegisterAllTools: true, MuxonVersion: "t", Provider: model, Manifest: manifest, MaxRounds: 60,
		TracePath: filepath.Join(t.TempDir(), "t.jsonl"),
	}
	var res skillResult
	cfg.OnEvent = func(ev observability.Event) { res.events = append(res.events, ev) }
	if r.edit != nil {
		r.edit(&cfg)
	}
	res.out, res.err = Run(context.Background(), cfg)
	res.requests = model.Requests()
	res.trace = readText(t, cfg.TracePath)
	return res
}

func (r skillResult) last(t *testing.T) string {
	t.Helper()
	if len(r.requests) == 0 {
		t.Fatalf("no request was sent: %+v, %v", r.out, r.err)
	}
	return historyText(r.requests[len(r.requests)-1].Messages)
}

func offersSkillTool(req provider.Request) bool {
	return strings.Contains(historyText(req.Messages), "skill:") ||
		slices.ContainsFunc(req.Tools, func(s provider.ToolDef) bool { return s.Name == "skill" })
}

func TestModelLoadsAUsersSkill(t *testing.T) {
	for _, protocol := range []string{"native", "two_step", "fenced"} {
		t.Run(protocol, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("MUXON_HOME", home)
			writeSkill(t, home, "zorp", "Zorp with both hands.")
			calls := useTool(t, protocol, "1", "skill", map[string]any{"name": "zorp"})
			calls = append(calls, useTool(t, protocol, "2", "finish", map[string]any{"summary": "zorped"})...)
			got := skillRun{protocol: protocol, calls: calls}.run(t)
			if got.err != nil || got.out.State != StateDone || !slices.Equal(got.out.Skills, []string{"zorp"}) {
				t.Fatalf("outcome = %+v, %v", got.out, got.err)
			}
			first := historyText(got.requests[0].Messages)
			if !strings.Contains(first, "zorp: How to zorp here\n") || strings.Contains(first, "both hands") {
				t.Errorf("the first prompt should name the skill without its body:\n%s", first)
			}
			last := got.last(t)
			if strings.Count(last, "Zorp with both hands.") != 1 || !strings.Contains(last, "Loaded zorp.") {
				t.Errorf("the prompt after the call should have the body once:\n%s", last)
			}
			if got.requests[0].Messages[0].Content != got.requests[len(got.requests)-1].Messages[0].Content {
				t.Error("loading the skill changed the system prompt")
			}
		})
	}
}

func TestNoSkillsNoSkillTool(t *testing.T) {
	home := t.TempDir()
	t.Setenv("MUXON_HOME", home)
	writeSkill(t, home, "zorp", "Zorp.")
	writeSkill(t, home, "broken", "")
	got := skillRun{protocol: "native", calls: []provider.Response{{Text: "Hi."}}, edit: func(cfg *Config) { cfg.DisableSkills = true }}.run(t)
	if got.err != nil || len(got.requests) == 0 {
		t.Fatal(got.err)
	}
	if !strings.Contains(got.last(t), noSkillsLine) || offersSkillTool(got.requests[0]) {
		t.Errorf("the model is told about skills:\n%s", got.last(t))
	}
	if strings.Contains(got.trace, "skill") {
		t.Errorf("the trace mentions skills:\n%s", got.trace)
	}
}

func TestBuiltInSkillsAreOfferedInEverySession(t *testing.T) {
	t.Setenv("MUXON_HOME", t.TempDir())
	for _, protocol := range []string{"native", "two_step", "fenced"} {
		t.Run(protocol, func(t *testing.T) {
			got := skillRun{protocol: protocol, calls: []provider.Response{{Text: "Hi."}, {Text: "Hi."}}}.run(t)
			if text := got.last(t); !strings.Contains(text, "\ndesign-file: Write or update DESIGN.md") || !offersSkillTool(got.requests[0]) {
				t.Errorf("a session without skills of its own does not offer the built-in one:\n%s", text)
			}
		})
	}
}

func TestSkillToolRefusals(t *testing.T) {
	home := t.TempDir()
	t.Setenv("MUXON_HOME", home)
	for _, name := range []string{"one", "two", "three"} {
		writeSkill(t, home, name, "Body of "+name+".")
	}
	writeSkill(t, home, "huge", strings.Repeat("Body of huge. ", 2000))
	var calls []provider.Response
	for i, name := range []string{"nope", "huge", "one", "two", "three"} {
		calls = append(calls, call(t, fmt.Sprint(i), "skill", map[string]any{"name": name}))
	}
	calls = append(calls, provider.Response{Text: "Done."})
	got := skillRun{protocol: "native", window: 16384, calls: calls}.run(t)
	if got.err != nil || !slices.Equal(got.out.Skills, []string{"one", "two"}) {
		t.Fatalf("outcome = %+v, %v", got.out, got.err)
	}
	last := got.last(t)
	for _, want := range []string{
		`unknown skill "nope"; the skills are: `, `huge, mockup, one, three, two`,
		`skill "huge" not loaded: it has 27999 bytes`,
		`skill "three" not loaded: a goal can load 2, and has loaded one, two`,
		"Body of one.", "Body of two.",
	} {
		if !strings.Contains(strings.ReplaceAll(last, `\"`, `"`), want) {
			t.Errorf("last prompt lacks %q:\n%s", want, last)
		}
	}
	for _, not := range []string{"Body of three.", "Body of huge."} {
		if strings.Contains(last, not) {
			t.Errorf("a refused skill is in the prompt: %q", not)
		}
	}
}

func TestGoalStartsWithSkills(t *testing.T) {
	for _, tt := range []struct {
		name   string
		skills []string
		off    bool
		want   string
	}{
		{"loaded", []string{"zorp"}, false, ""},
		{"unknown", []string{"zorp", "nope"}, false, `unknown skill "nope"; the skills are: `},
		{"turned off", []string{"zorp"}, true, `unknown skill "zorp": there are no skills`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("MUXON_HOME", home)
			writeSkill(t, home, "zorp", "Zorp with both hands.")
			got := skillRun{protocol: "native", calls: []provider.Response{{Text: "Zorped."}}, edit: func(cfg *Config) {
				cfg.Skills, cfg.DisableSkills = tt.skills, tt.off
			}}.run(t)
			if tt.want == "" {
				if got.err != nil || !strings.Contains(historyText(got.requests[0].Messages), "Zorp with both hands.") {
					t.Errorf("Run() = %+v, %v, want the body in the first prompt", got.out, got.err)
				}
				return
			}
			if got.err == nil || !strings.HasPrefix(got.err.Error(), tt.want) || got.out.Reason != "setup" || got.out.ExitCode != 3 || len(got.requests) != 0 {
				t.Errorf("Run() = %+v, %v after %d requests, want %q before the first", got.out, got.err, len(got.requests), tt.want)
			}
		})
	}
}

func TestSkillOfAProjectNeedsTrust(t *testing.T) {
	t.Setenv("MUXON_HOME", t.TempDir())
	dir := testutil.CopyFixture(t, "go-failing-test")
	writeSkill(t, filepath.Join(dir, ".muxon"), "zorp", "Zorp the project.")
	writeSkill(t, filepath.Join(dir, ".muxon"), "empty", "")
	run := func(trusted bool) skillResult {
		return skillRun{protocol: "native", calls: []provider.Response{{Text: "Hi."}}, edit: func(cfg *Config) {
			cfg.Workspace, cfg.Trusted = dir, trusted
		}}.run(t)
	}
	if got := run(true); got.err != nil || !strings.Contains(got.last(t), "zorp: How to zorp here") || !offersSkillTool(got.requests[0]) {
		t.Errorf("trusted: %+v, %v, want the skill of the project offered", got.out, got.err)
	}
	got := run(false)
	if got.out.Reason != "workspace_untrusted" || len(got.requests) != 0 || strings.Contains(got.trace, "skill") {
		t.Errorf("untrusted: %+v after %d requests, want the project's skills left alone", got.out, len(got.requests))
	}
}

func TestBrokenSkillIsReported(t *testing.T) {
	home := t.TempDir()
	t.Setenv("MUXON_HOME", home)
	writeSkill(t, home, "good", "Fine.")
	writeSkill(t, home, "empty", "")
	got := skillRun{protocol: "native", calls: []provider.Response{{Text: "Hi."}}}.run(t)
	var told []string
	for _, ev := range got.events {
		if ev.Type == "skill.skipped" {
			told = append(told, ev.Error)
		}
	}
	if len(told) != 1 || !strings.Contains(told[0], filepath.Join("empty", "SKILL.md")) {
		t.Errorf("skill.skipped = %q, want one for the empty skill", told)
	}
	if !strings.Contains(got.trace, `"type":"skill.skipped"`) {
		t.Error("the trace does not have the event")
	}
	if got.err != nil || !strings.Contains(got.last(t), "good: How to good here") {
		t.Errorf("the good skill is gone: %v", got.err)
	}
}

func TestLoadedSkillSurvivesCompaction(t *testing.T) {
	const window = 16384
	home := t.TempDir()
	t.Setenv("MUXON_HOME", home)
	body := "First line of zorp.\n" + strings.Repeat("Zorp every part with care. ", 200) + "\nLast line of zorp."
	writeSkill(t, home, "zorp", body)
	dir := testutil.CopyFixture(t, "go-failing-test")
	var lines strings.Builder
	for i := range 3000 {
		fmt.Fprintf(&lines, "line %d of a long file with many words in it\n", i)
	}
	if err := os.WriteFile(filepath.Join(dir, "long.txt"), []byte(lines.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	calls := []provider.Response{call(t, "load", "skill", map[string]any{"name": "zorp"})}
	for i := range 20 {
		calls = append(calls, call(t, fmt.Sprint(i), "read", map[string]any{"path": "long.txt", "start_line": i*100 + 1, "end_line": i*100 + 80}))
	}
	calls = append(calls, provider.Response{Text: "Zorped."})
	got := skillRun{protocol: "native", window: window, calls: calls, edit: func(cfg *Config) { cfg.Workspace = dir }}.run(t)
	if got.err != nil || got.out.State != StateDone {
		t.Fatalf("outcome = %+v, %v", got.out, got.err)
	}
	if !strings.Contains(got.trace, `"type":"compact.run"`) {
		t.Fatal("the goal was not long enough to compact")
	}
	for i, req := range got.requests[1:] {
		text := historyText(req.Messages)
		if strings.Count(text, body) != 1 {
			t.Fatalf("request %d has the whole body %d times", i+1, strings.Count(text, body))
		}
		if tokens := contextengine.NewEstimator().EstimateMessages(req.Messages); tokens > window {
			t.Errorf("request %d has about %d tokens, more than the window", i+1, tokens)
		}
	}
}
