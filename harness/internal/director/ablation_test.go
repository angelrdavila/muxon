package director

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/angelrdavila/muxon/harness/internal/config"
	"github.com/angelrdavila/muxon/harness/internal/provider"
	"github.com/angelrdavila/muxon/harness/internal/provider/scripted"
	"github.com/angelrdavila/muxon/harness/internal/testutil"
)

func readResponse(path string) provider.Response {
	args, _ := json.Marshal(map[string]interface{}{"path": path, "start_line": 1, "end_line": 20})
	return provider.Response{ToolCalls: []provider.ToolCall{{ID: "r", Name: "read", Arguments: args}}, FinishReason: "tool_calls"}
}

func patchResponse(search, replace string) provider.Response {
	args, _ := json.Marshal(map[string]interface{}{
		"path": "sum.go", "format": "search_replace",
		"replacements": []map[string]string{{"search": search, "replace": replace}},
	})
	return provider.Response{ToolCalls: []provider.ToolCall{{ID: "p", Name: "patch", Arguments: args}}, FinishReason: "tool_calls"}
}

func finishResponse() provider.Response {
	args, _ := json.Marshal(map[string]string{"summary": "done"})
	return provider.Response{ToolCalls: []provider.ToolCall{{ID: "f", Name: "finish", Arguments: args}}, FinishReason: "tool_calls"}
}

func runAblation(t *testing.T, cfg Config) (Outcome, []byte) {
	t.Helper()
	tracePath := filepath.Join(t.TempDir(), "trace.jsonl")
	cfg.TracePath = tracePath
	cfg.Trusted = true
	cfg.MuxonVersion = "test"
	cfg.VerifyArgv = []string{"go", "test", "."}
	out, _ := Run(context.Background(), cfg)
	data, err := os.ReadFile(tracePath)
	if err != nil {
		t.Fatal(err)
	}
	return out, data
}

func TestDisableEscalationSuppressesEscalateEvent(t *testing.T) {
	t.Parallel()
	script := []provider.Response{
		patchResponse("return a - b", "return 0"), finishResponse(),
		readResponse("sum.go"), patchResponse("return 0", "return 1"), finishResponse(),
		readResponse("sum.go"), patchResponse("return 1", "return a + b"), finishResponse(),
	}
	manifest := escalateTestManifest()
	out, data := runAblation(t, Config{
		Goal: "fix", Workspace: testutil.CopyFixture(t, "go-failing-test"),
		Provider: scripted.New(script), Manifest: manifest,
		Caps:              SessionCaps{MaxToolRounds: 30, MaxVerifyAttempts: 6, EscalateAfterVerifyFails: 2, MaxEscalations: 1},
		DisableEscalation: true,
	})
	if out.State != StateDone {
		t.Fatalf("Run() state = %s, reason = %s, want %s", out.State, out.Reason, StateDone)
	}
	if strings.Contains(string(data), `"type":"escalate"`) {
		t.Fatal("escalation fired while disabled")
	}
}

func TestDisableLoopDetectionSuppressesLoopEvent(t *testing.T) {
	t.Parallel()
	script := []provider.Response{
		readResponse("sum.go"), readResponse("sum.go"), readResponse("sum.go"),
		finishResponse(),
	}
	manifest, err := config.LoadEmbeddedManifest()
	if err != nil {
		t.Fatal(err)
	}
	_, data := runAblation(t, Config{
		Goal: "inspect", Workspace: testutil.CopyFixture(t, "go-failing-test"),
		Provider: scripted.New(script), Manifest: manifest, DisableLoopDetection: true,
	})
	if strings.Contains(string(data), `"type":"loop.detected"`) {
		t.Fatal("loop detection fired while disabled")
	}
}

func TestDisableVerificationFeedbackOmitsFailureFromHistory(t *testing.T) {
	t.Parallel()
	script := []provider.Response{
		patchResponse("return a - b", "return 0"), finishResponse(),
		readResponse("sum.go"), patchResponse("return 0", "return a + b"), finishResponse(),
	}
	manifest, err := config.LoadEmbeddedManifest()
	if err != nil {
		t.Fatal(err)
	}
	out, _ := runAblation(t, Config{
		Goal: "fix", Workspace: testutil.CopyFixture(t, "go-failing-test"),
		Provider: scripted.New(script), Manifest: manifest,
		DisableVerificationFeedback: true, DisableEscalation: true,
	})
	if out.State != StateDone {
		t.Fatalf("state = %s reason = %s", out.State, out.Reason)
	}
	for _, msg := range out.History {
		if strings.Contains(msg.Content, "verify failed:") {
			t.Fatalf("disabled verification feedback still injected failure: %q", msg.Content)
		}
	}
}

func TestDisableCompactionKeepsHistory(t *testing.T) {
	t.Parallel()
	manifest, err := config.LoadEmbeddedManifest()
	if err != nil {
		t.Fatal(err)
	}
	worker, err := manifest.ResolveModel("m0-worker")
	if err != nil {
		t.Fatal(err)
	}
	worker.Capabilities.ContextWindow = 8192
	history := make([]provider.Message, 0, 20)
	for range 20 {
		history = append(history, provider.Message{Role: "tool", Name: "read", Content: strings.Repeat("x", 400)})
	}
	run := func(disabled bool) int {
		stub := scripted.New([]provider.Response{{Text: "plain reply"}})
		runAblation(t, Config{
			Goal: "inspect", Workspace: testutil.CopyFixture(t, "go-failing-test"),
			Provider: stub, Manifest: manifest, History: history, WorkerModelOverride: "m0-worker",
			DisableCompaction: disabled, DisableEscalation: true,
		})
		requests := stub.Requests()
		if len(requests) == 0 {
			t.Fatalf("no request captured (disabled=%t)", disabled)
		}
		total := 0
		for _, msg := range requests[0].Messages {
			total += len(msg.Content)
		}
		return total
	}
	withCompaction := run(false)
	withoutCompaction := run(true)
	if withoutCompaction <= withCompaction {
		t.Fatalf("compaction did not reduce history bytes: enabled=%d disabled=%d", withCompaction, withoutCompaction)
	}
}

func TestVerificationFeedbackEnabledInjectsFailure(t *testing.T) {
	t.Parallel()
	script := []provider.Response{
		patchResponse("return a - b", "return 0"), finishResponse(),
		readResponse("sum.go"), patchResponse("return 0", "return a + b"), finishResponse(),
	}
	manifest, err := config.LoadEmbeddedManifest()
	if err != nil {
		t.Fatal(err)
	}
	out, _ := runAblation(t, Config{
		Goal: "fix", Workspace: testutil.CopyFixture(t, "go-failing-test"),
		Provider: scripted.New(script), Manifest: manifest, DisableEscalation: true,
	})
	if out.State != StateDone {
		t.Fatalf("state = %s reason = %s", out.State, out.Reason)
	}
	found := false
	for _, msg := range out.History {
		if strings.Contains(msg.Content, "verify failed:") {
			found = true
		}
	}
	if !found {
		t.Fatal("verify failure was not fed back into history")
	}
}

func TestFinishVerifiesAfterRereadingEditedFile(t *testing.T) {
	t.Parallel()
	manifest, err := config.LoadEmbeddedManifest()
	if err != nil {
		t.Fatal(err)
	}
	out, data := runAblation(t, Config{
		Goal: "fix", Workspace: testutil.CopyFixture(t, "go-failing-test"),
		Provider: scripted.New([]provider.Response{
			readResponse("sum.go"),
			patchResponse("return a - b", "return 0"), patchResponse("return 0", "return 1"),
			readResponse("sum.go"), finishResponse(),
			patchResponse("return 1", "return a + b"), readResponse("sum.go"), finishResponse(),
		}),
		Manifest: manifest, DisableEscalation: true,
	})
	if out.State != StateDone || out.Reason != "verified" {
		t.Fatalf("state = %s reason = %s, want done and verified", out.State, out.Reason)
	}
	if runs := strings.Count(string(data), `"type":"verify.run"`); runs != 2 {
		t.Fatalf("verify runs = %d, want the wrong answer rejected, then the right one accepted", runs)
	}
}
