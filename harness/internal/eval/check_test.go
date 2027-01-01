package eval

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/angelrdavila/muxon/harness/internal/config"
	"github.com/angelrdavila/muxon/harness/internal/observability"
	"github.com/angelrdavila/muxon/harness/internal/provider"
	"github.com/angelrdavila/muxon/harness/internal/provider/scripted"
	"github.com/angelrdavila/muxon/harness/internal/verifier"
)

var checkGlob = filepath.Join("..", "..", "..", "evals", "small", "*", "*.txt")

// scriptReplies turns replies into provider responses. The two-step protocol
// asks twice per turn, so each reply is given twice.
func scriptReplies(t *testing.T, replies []CheckReply, copies int) []provider.Response {
	t.Helper()
	var out []provider.Response
	for _, reply := range replies {
		resp := provider.Response{Text: reply.Text, FinishReason: "stop"}
		if reply.Tool != "" {
			var err error
			if resp, err = scriptedCall("live", reply.CheckCall); err != nil {
				t.Fatal(err)
			}
		}
		for range copies {
			out = append(out, resp)
		}
	}
	return out
}

func runCheckTrial(t *testing.T, check PreparedTask, protocol string, replies []CheckReply) (TrialResult, string) {
	t.Helper()
	manifest, err := config.LoadEmbeddedManifest()
	if err != nil {
		t.Fatal(err)
	}
	copies := 1
	if protocol == "two_step" {
		copies = 2
	}
	// Ending the script early must not look like a pass, so spare turns do nothing useful.
	for len(replies) < check.Task.Small.Turns {
		replies = append(replies, CheckReply{CheckCall: CheckCall{Tool: "list", Args: map[string]any{"path": "."}}})
	}
	dir := t.TempDir()
	res, err := RunTrial(context.Background(), check.Task, TrialOptions{
		ModelID: "m0-worker", Manifest: manifest, Trusted: true, TaskDir: check.TaskDir, ArtifactDir: dir, HarnessSHA: "zorp",
		Provider: scripted.New(scriptReplies(t, replies, copies)), Overrides: map[string]string{"tool_protocol": protocol},
	})
	if err != nil {
		t.Fatalf("%s: %v", check.Task.ID, err)
	}
	return res, dir
}

// TestSmallChecksGradeCorrectly proves every check without a model: the good
// replies pass with both tool protocols, and the wrong ones fail.
func TestSmallChecksGradeCorrectly(t *testing.T) {
	checks, err := LoadChecks(checkGlob)
	if err != nil {
		t.Fatal(err)
	}
	for _, check := range checks {
		if program := check.Task.VerifyCmd[0]; !verifier.CommandExists([]string{program}) {
			t.Run(check.Task.ID, func(t *testing.T) { t.Skipf("%s is not installed", program) })
			continue
		}
		for _, protocol := range []string{"native", "two_step"} {
			t.Run(check.Task.ID+"/"+protocol, func(t *testing.T) {
				t.Parallel()
				good, dir := runCheckTrial(t, check, protocol, check.Task.Small.Good)
				if good.Row.Outcome != OutcomeSolved {
					log, _ := os.ReadFile(filepath.Join(dir, "grader.log"))
					t.Errorf("good replies: %s (%s)\n%s", good.Row.Outcome, good.Row.Reason, log)
				}
				if check.Task.Small.ContextWindow > 0 && !compacted(t, dir) {
					t.Error("the context was never shortened, so this check tests nothing")
				}
				if protocol != "native" {
					return
				}
				wrong, wrongDir := runCheckTrial(t, check, protocol, check.Task.Small.Wrong)
				log, _ := os.ReadFile(filepath.Join(wrongDir, "grader.log"))
				t.Logf("wrong replies: %s %s", wrong.Row.Reason, clipReason(graderFailures(string(log))+" "+string(log)))
				if wrong.Row.Reward != 0 || wrong.Row.Outcome == OutcomeRuntimeError {
					t.Errorf("wrong replies: %s (%s)", wrong.Row.Outcome, wrong.Row.Reason)
				}
			})
		}
	}
}

func compacted(t *testing.T, dir string) bool {
	t.Helper()
	events, err := observability.ReadTrace(filepath.Join(dir, "trace.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	for _, ev := range events {
		if ev.Type == "compact.run" {
			return true
		}
	}
	return false
}

// TestChecksCoverOtherLanguages keeps the checks from drifting back to Go only,
// which would hide that muxon works worse elsewhere.
func TestChecksCoverOtherLanguages(t *testing.T) {
	t.Parallel()
	checks, err := LoadChecks(checkGlob)
	if err != nil {
		t.Fatal(err)
	}
	commands := map[string]bool{}
	for _, check := range checks {
		if !hasGoFile(check.Task.Small.Files) {
			commands[check.Task.VerifyCmd[0]] = true
		}
	}
	if len(commands) < 3 {
		t.Errorf("checks without Go use only %d different programs, want at least 3", len(commands))
	}
}

func TestEverySectionHasChecks(t *testing.T) {
	t.Parallel()
	checks, err := LoadChecks(checkGlob)
	if err != nil {
		t.Fatal(err)
	}
	for _, section := range Sections() {
		if _, err := FilterSections(checks, []string{string(section)}); err != nil {
			t.Error(err)
		}
	}
	if _, err := FilterSections(checks, []string{"nope"}); err == nil {
		t.Error("accepted an unknown section")
	}
}

func TestParseCheckRejectsBadFiles(t *testing.T) {
	t.Parallel()
	const ok = `{"id":"a","section":"edit","prompt":"p","turns":1,"verify_cmd":["git","--version"],"expect":{"saw":"x"},"good":[{"text":"x"}],"wrong":[{"text":"y"}]}`
	if _, err := parseCheck([]byte(ok)); err != nil {
		t.Fatal(err)
	}
	for name, text := range map[string]string{
		"unknown field":   strings.Replace(ok, `"turns"`, `"extra":1,"turns"`, 1),
		"unknown section": strings.Replace(ok, `"edit"`, `"other"`, 1),
		"no verify_cmd":   strings.Replace(ok, `"verify_cmd":["git","--version"],`, ``, 1),
		"no check_cmd":    ok + "\n-- hidden/a_test.py --\nx\n",
		"no grading":      strings.Replace(ok, `{"saw":"x"}`, `{}`, 1),
		"no wrong reply":  strings.Replace(ok, `[{"text":"y"}]`, `[]`, 1),
		"missing data":    strings.Replace(ok, `[{"text":"x"}]`, `[{"tool":"write","args":{"path":"a","content":"@b"}}]`, 1),
		"outside":         ok + "\n-- work/../../x --\nhi\n",
		"unknown folder":  ok + "\n-- other/x --\nhi\n",
	} {
		if _, err := parseCheck([]byte(text)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}
