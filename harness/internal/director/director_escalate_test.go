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

func TestDirectorVerifyFailEmitsEscalate(t *testing.T) {
	t.Setenv("MUXON_HOME", t.TempDir())
	dir := testutil.CopyFixture(t, "go-failing-test")
	wrongPatch, _ := json.Marshal(map[string]interface{}{
		"path": "sum.go", "format": "search_replace",
		"replacements": []map[string]string{{"search": "return a - b", "replace": "return 0"}},
	})
	goodPatch, _ := json.Marshal(map[string]interface{}{
		"path": "sum.go", "format": "search_replace",
		"replacements": []map[string]string{{"search": "return 1", "replace": "return a + b"}},
	})
	finishArgs, _ := json.Marshal(map[string]string{"summary": "done"})
	wrongPatch2, _ := json.Marshal(map[string]interface{}{
		"path": "sum.go", "format": "search_replace",
		"replacements": []map[string]string{{"search": "return 0", "replace": "return 1"}},
	})
	script := []provider.Response{
		{ToolCalls: []provider.ToolCall{{ID: "1", Name: "patch", Arguments: wrongPatch}}, FinishReason: "tool_calls"},
		{ToolCalls: []provider.ToolCall{{ID: "2", Name: "finish", Arguments: finishArgs}}, FinishReason: "tool_calls"},
		{ToolCalls: []provider.ToolCall{{ID: "3", Name: "patch", Arguments: wrongPatch2}}, FinishReason: "tool_calls"},
		{ToolCalls: []provider.ToolCall{{ID: "4", Name: "finish", Arguments: finishArgs}}, FinishReason: "tool_calls"},
		{ToolCalls: []provider.ToolCall{{ID: "5", Name: "patch", Arguments: goodPatch}}, FinishReason: "tool_calls"},
		{ToolCalls: []provider.ToolCall{{ID: "6", Name: "finish", Arguments: finishArgs}}, FinishReason: "tool_calls"},
	}
	tracePath := filepath.Join(t.TempDir(), "trace.jsonl")
	manifest := escalateTestManifest()
	_, err := Run(context.Background(), Config{
		Goal:         "fix test",
		Workspace:    dir,
		Trusted:      true,
		MuxonVersion: "test",
		Provider:     scripted.New(script),
		Manifest:     manifest,
		TracePath:    tracePath,
		MaxRounds:    30,
		Caps: SessionCaps{
			MaxToolRounds:            30,
			MaxVerifyAttempts:        6,
			EscalateAfterVerifyFails: 2,
			MaxEscalations:           1,
		},
	})
	if err != nil && !strings.Contains(err.Error(), "queue exhausted") {
		t.Fatal(err)
	}
	data, err := os.ReadFile(tracePath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"type":"escalate"`) {
		t.Fatalf("missing escalate event: %s", data)
	}
}

func TestDirectorProviderFailureEscalates(t *testing.T) {
	t.Setenv("MUXON_HOME", t.TempDir())
	finishArgs, _ := json.Marshal(map[string]string{"summary": "done"})
	script := []provider.Response{
		{},
		{ToolCalls: []provider.ToolCall{{ID: "1", Name: "finish", Arguments: finishArgs}}, FinishReason: "tool_calls"},
	}
	prov := scripted.New(script)
	flaky := &failureProvider{Provider: prov, failures: []error{
		&provider.APIError{StatusCode: 502, Message: `openai chat: 502: {"error":"structured_output_failed"}`},
	}}
	tracePath := filepath.Join(t.TempDir(), "trace.jsonl")
	manifest := escalateTestManifest()
	out, err := Run(context.Background(), Config{
		Goal: "say done", Workspace: t.TempDir(), Trusted: true, MuxonVersion: "test",
		Provider: flaky, Manifest: manifest, TracePath: tracePath, MaxRounds: 30,
		Caps: SessionCaps{MaxToolRounds: 30, MaxEscalations: 1},
	})
	data, _ := os.ReadFile(tracePath)
	if err != nil || out.State != StateDone {
		t.Fatalf("Run() = %+v, %v\ntrace: %s", out, err, data)
	}
	if !strings.Contains(string(data), `"reason":"provider_error"`) {
		t.Fatalf("missing provider_error escalation: %s", data)
	}
}

func TestDirectorRefusalDoesNotEscalate(t *testing.T) {
	t.Setenv("MUXON_HOME", t.TempDir())
	prov := scripted.New(nil)
	flaky := &failureProvider{Provider: prov, failures: []error{
		&provider.APIError{Kind: provider.APIErrorRefused, StatusCode: 429, Message: "the plan is used up"},
	}}
	manifest := escalateTestManifest()
	out, err := Run(context.Background(), Config{
		Goal: "say done", Workspace: t.TempDir(), Trusted: true, MuxonVersion: "test",
		Provider: flaky, Manifest: manifest, TracePath: filepath.Join(t.TempDir(), "trace.jsonl"), MaxRounds: 30,
		Caps: SessionCaps{MaxToolRounds: 30, MaxEscalations: 1},
	})
	if err == nil || out.State != StateFailed || out.Reason != "model_error" {
		t.Fatalf("Run() = %+v, %v, want model_error without escalation", out, err)
	}
}

type failureProvider struct {
	provider.Provider
	failures []error
}

func (p *failureProvider) Complete(ctx context.Context, req provider.Request) (provider.Response, error) {
	if len(p.failures) > 0 {
		err := p.failures[0]
		p.failures = p.failures[1:]
		return provider.Response{}, err
	}
	return p.Provider.Complete(ctx, req)
}

func escalateTestManifest() *config.Manifest {
	m, err := config.LoadEmbeddedManifest()
	if err != nil {
		panic(err)
	}
	m.Roles["escalated"] = config.RoleDef{ModelID: "m0-escalated"}
	m.Models = append(m.Models, config.ModelDef{
		ID:       "m0-escalated",
		Provider: "deepinfra",
		Model:    "test/escalated",
		Capabilities: config.Capabilities{
			ContextWindow: 32768,
			ToolProtocol:  "native",
			EditFormat:    "search_replace",
			PromptVariant: "compact",
		},
	})
	return m
}
