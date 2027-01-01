package director

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/angelrdavila/muxon/harness/internal/config"
	"github.com/angelrdavila/muxon/harness/internal/observability"
	"github.com/angelrdavila/muxon/harness/internal/provider"
	"github.com/angelrdavila/muxon/harness/internal/provider/scripted"
	"github.com/angelrdavila/muxon/harness/internal/testutil"
)

func TestTwoStepAccountsEveryCall(t *testing.T) {
	t.Setenv("MUXON_HOME", t.TempDir())
	manifest, err := config.LoadEmbeddedManifest()
	if err != nil {
		t.Fatal(err)
	}
	model, err := manifest.ResolveModel("m0-worker")
	if err != nil {
		t.Fatal(err)
	}
	model.Capabilities.ToolProtocol = "two_step"
	model.InputPerM = 1
	model.OutputPerM = 2
	responses := []provider.Response{
		{Text: `{"tool":"read"}`, Usage: provider.Usage{InputTokens: 10, OutputTokens: 1}},
		{Text: `{"path":"sum.go","start_line":1,"end_line":10}`, Usage: provider.Usage{InputTokens: 20, OutputTokens: 2}},
		{Text: `{"tool":"patch"}`, Usage: provider.Usage{InputTokens: 30, OutputTokens: 3}},
		{Text: `{"path":"sum.go","format":"search_replace","replacements":[{"search":"return a - b","replace":"return a + b"}]}`, Usage: provider.Usage{InputTokens: 40, OutputTokens: 4}},
		{Text: `{"tool":"finish"}`, Usage: provider.Usage{InputTokens: 50, OutputTokens: 5}},
		{Text: `{"summary":"done"}`, Usage: provider.Usage{InputTokens: 60, OutputTokens: 6}},
	}
	trace := filepath.Join(t.TempDir(), "trace.jsonl")
	out, err := Run(context.Background(), Config{
		Goal: "fix the sum", Workspace: testutil.CopyFixture(t, "go-failing-test"), Trusted: true,
		MuxonVersion: "test", Provider: scripted.New(responses), Manifest: manifest, TracePath: trace, WorkerModelOverride: "m0-worker",
	})
	if err != nil {
		t.Fatal(err)
	}
	if out.State != StateDone {
		t.Fatalf("Run() state = %s, reason = %s", out.State, out.Reason)
	}
	checkTwoStepSummary(t, trace)

	roles, attempts := readCallLedger(t, trace)
	if roles["two_step_step_1"] != 3 || roles["two_step_step_2"] != 3 {
		t.Errorf("recorded roles = %+v, want three calls per step", roles)
	}
	if attempts != 6 {
		t.Errorf("unique call-ledger attempts = %d, want 6", attempts)
	}
}

func checkTwoStepSummary(t *testing.T, trace string) {
	t.Helper()
	summary, _, err := observability.ReadSessionCost(trace)
	if err != nil {
		t.Fatal(err)
	}
	if summary.InputTokens != 210 || summary.OutputTokens != 21 {
		t.Errorf("two-step tokens = %d/%d, want 210/21", summary.InputTokens, summary.OutputTokens)
	}
	wantCost := float64(210*1+21*2) / 1e6
	if summary.TotalCostUSD != wantCost || summary.EnforcementCostUSD != wantCost {
		t.Errorf("two-step costs = list %.6f enforcement %.6f, want %.6f", summary.TotalCostUSD, summary.EnforcementCostUSD, wantCost)
	}
	if summary.CallCount != 6 || summary.CompleteUsageCalls != 6 || summary.ListCostCalls != 6 || summary.EnforcementCostCalls != 6 {
		t.Errorf("two-step call coverage = %+v, want six complete calls", summary)
	}
}

func readCallLedger(t *testing.T, trace string) (roles map[string]int, unique int) {
	t.Helper()
	data, err := os.ReadFile(trace)
	if err != nil {
		t.Fatal(err)
	}
	roles = map[string]int{}
	attempts := map[string]bool{}
	scanner := bufio.NewScanner(bytes.NewReader(data))
	for scanner.Scan() {
		var event observability.Event
		if err := json.Unmarshal(scanner.Bytes(), &event); err != nil {
			t.Fatal(err)
		}
		if event.Type != "model.call" {
			continue
		}
		roles[event.Role]++
		key := fmt.Sprintf("%s/%d", event.CallID, event.Attempt)
		if event.CallID == "" || attempts[key] {
			t.Errorf("duplicate or empty call-ledger identity %q", key)
		}
		attempts[key] = true
	}
	if err := scanner.Err(); err != nil {
		t.Fatal(err)
	}
	return roles, len(attempts)
}
