package director

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/PLACEHOLDER/muxon/harness/internal/checkpoint"
	"github.com/PLACEHOLDER/muxon/harness/internal/config"
	"github.com/PLACEHOLDER/muxon/harness/internal/observability"
	"github.com/PLACEHOLDER/muxon/harness/internal/provider"
	"github.com/PLACEHOLDER/muxon/harness/internal/provider/scripted"
	"github.com/PLACEHOLDER/muxon/harness/internal/testutil"
)

// step is one reply of a stepProvider.
type step struct {
	resp provider.Response
	err  error
}

// stepProvider replies with responses and errors in order.
type stepProvider struct {
	scripted.Provider
	steps    []step
	requests []provider.Request
}

func (p *stepProvider) Complete(ctx context.Context, req provider.Request) (provider.Response, error) {
	if err := ctx.Err(); err != nil {
		return provider.Response{}, err
	}
	p.requests = append(p.requests, req)
	if len(p.requests) > len(p.steps) {
		return provider.Response{}, fmt.Errorf("no step %d", len(p.requests))
	}
	s := p.steps[len(p.requests)-1]
	return s.resp, s.err
}

func call(t *testing.T, id, name string, args map[string]any) provider.Response {
	t.Helper()
	raw, err := json.Marshal(args)
	if err != nil {
		t.Fatal(err)
	}
	return provider.Response{ToolCalls: []provider.ToolCall{{ID: id, Name: name, Arguments: raw}}, FinishReason: "tool_calls"}
}

func embeddedManifest(t *testing.T) *config.Manifest {
	t.Helper()
	m, err := config.LoadEmbeddedManifest()
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func sessionConfig(t *testing.T, dir string, prov provider.Provider) Config {
	t.Helper()
	return Config{
		Goal: "write the notes", Workspace: dir, Trusted: true, MuxonVersion: "t",
		Provider: prov, Manifest: embeddedManifest(t), SessionID: "s1",
		Interactive: true, RegisterAllTools: true, Permission: permissionFull,
		TracePath: filepath.Join(t.TempDir(), "trace.jsonl"),
	}
}

func readText(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return "(absent)"
	}
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestUndoAndResumeASession(t *testing.T) {
	t.Setenv("MUXON_HOME", t.TempDir())
	dir := t.TempDir()
	notes := filepath.Join(dir, "docs", "notes.zz")
	prov := &stepProvider{steps: []step{
		{resp: call(t, "1", "write", map[string]any{"path": "docs/notes.zz", "content": "first"})},
		{resp: call(t, "2", "write", map[string]any{"path": "docs/notes.zz", "content": "second"})},
		{resp: provider.Response{Text: "Both notes are written."}},
	}}
	out, err := Run(context.Background(), sessionConfig(t, dir, prov))
	if err != nil {
		t.Fatalf("Run() = %+v, %v", out, err)
	}
	if got := readText(t, notes); got != "second" {
		t.Fatalf("notes = %q before undo", got)
	}
	for _, want := range []string{"first", "(absent)"} {
		res, err := Undo(dir, "s1")
		if err != nil || !slices.Equal(res.Restored, []string{"docs/notes.zz"}) {
			t.Fatalf("Undo() = %+v, %v", res, err)
		}
		if got := readText(t, notes); got != want {
			t.Errorf("notes = %q after undo, want %q", got, want)
		}
	}
	if _, err := Undo(dir, "s1"); !errors.Is(err, checkpoint.ErrNone) {
		t.Errorf("third Undo() error = %v, want ErrNone", err)
	}

	past, err := LoadSession(dir, "s1")
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, msg := range past.Messages {
		kind := msg.Role
		if msg.FromHarness {
			kind = "harness"
		}
		if msg.Role == "user" && msg.Name != "" {
			t.Errorf("message keeps the stored marker: %+v", msg)
		}
		got = append(got, kind)
	}
	if want := []string{"user", "assistant", "tool", "assistant", "tool", "assistant", "harness", "harness"}; !slices.Equal(got, want) {
		t.Errorf("loaded roles = %v, want %v", got, want)
	}
	if past.State != out.State {
		t.Errorf("State = %q, want %q", past.State, out.State)
	}
	if calls := past.Messages[1].ToolCalls; len(calls) != 1 || !strings.Contains(string(calls[0].Arguments), "first") {
		t.Errorf("tool calls = %+v", calls)
	}

	if err := ClearSession(dir, "s1"); err != nil {
		t.Fatal(err)
	}
	if past, err = LoadSession(dir, "s1"); err != nil || len(past.Messages) != 0 {
		t.Errorf("after clear LoadSession() = %+v, %v, want no messages", past, err)
	}
	if past, err = LoadSession(dir, "never-stored"); err != nil || len(past.Messages) != 0 {
		t.Errorf("unknown session = %+v, %v, want no messages", past, err)
	}
}

func TestAnswerOpenCalls(t *testing.T) {
	msgs := []PastMessage{
		{Message: provider.Message{Role: "assistant", ToolCalls: []provider.ToolCall{{ID: "a"}, {ID: "b"}}}},
		{Message: provider.Message{Role: "tool", ToolCallID: "a", Content: "ok"}},
		{Message: provider.Message{Role: "user", Content: "go on"}},
	}
	got := answerOpenCalls(msgs)
	if len(got) != 4 || got[1].Content != "ok" || got[2].ToolCallID != "b" || got[2].Role != "tool" || got[3].Content != "go on" {
		t.Errorf("answerOpenCalls() = %+v", got)
	}
}

func TestStoredArgsSurviveResume(t *testing.T) {
	for _, args := range []string{`{"path":"a"}`, `{"path":`} {
		if got := originalArgs(storableArgs(json.RawMessage(args))); string(got) != args {
			t.Errorf("args %s came back as %s", args, got)
		}
	}
}

func overflow() error {
	return &provider.APIError{Kind: provider.APIErrorContextLength, StatusCode: 400, Message: "prompt is too long"}
}

func TestOverflowShortensAndRetries(t *testing.T) {
	t.Setenv("MUXON_HOME", t.TempDir())
	prov := &stepProvider{steps: []step{
		{err: overflow()},
		{resp: provider.Response{Text: "Fits now."}},
	}}
	cfg := sessionConfig(t, t.TempDir(), prov)
	cfg.History = []provider.Message{{Role: "user", Content: "read it"}, {
		Role: "assistant", ToolCalls: []provider.ToolCall{{ID: "1", Name: "read", Arguments: json.RawMessage(`{"path":"a"}`)}},
	}, {Role: "tool", ToolCallID: "1", Name: "read", Content: strings.Repeat("some words here ", 3000)}}
	out, err := Run(context.Background(), cfg)
	if err != nil || out.State == StateFailed {
		t.Fatalf("Run() = %+v, %v", out, err)
	}
	if len(prov.requests) != 2 {
		t.Fatalf("requests = %d, want 2", len(prov.requests))
	}
	size := func(req provider.Request) (n int) {
		for _, msg := range req.Messages {
			n += len(msg.Content)
		}
		return n
	}
	if first, second := size(prov.requests[0]), size(prov.requests[1]); second > first*2/3 {
		t.Errorf("retry sent %d bytes after %d", second, first)
	}
}

func TestOverflowGivesUp(t *testing.T) {
	t.Setenv("MUXON_HOME", t.TempDir())
	prov := &stepProvider{steps: slices.Repeat([]step{{err: overflow()}}, 10)}
	out, err := Run(context.Background(), sessionConfig(t, t.TempDir(), prov))
	if out.State != StateFailed || err == nil || !strings.Contains(err.Error(), "too long") {
		t.Errorf("Run() = %+v, %v, want the provider's error", out, err)
	}
	if len(prov.requests) != 1+maxOverflowRetries {
		t.Errorf("requests = %d, want %d", len(prov.requests), 1+maxOverflowRetries)
	}
}

func TestCutOffReplyRaisesTheLimit(t *testing.T) {
	refused := &provider.APIError{StatusCode: 400, Message: "max_tokens above 5000"}
	cutOffReply := provider.Response{FinishReason: "length"}
	tests := []struct {
		name  string
		steps []step
		// want is each request's limit as a multiple of the first.
		want []int
	}{
		{"raised", []step{{resp: cutOffReply}, {resp: provider.Response{Text: "ok"}}}, []int{1, 4}},
		{"higher limit refused", []step{{resp: cutOffReply}, {err: refused}, {resp: provider.Response{Text: "ok"}}}, []int{1, 4, 1}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("MUXON_HOME", t.TempDir())
			prov := &stepProvider{steps: tt.steps}
			cfg := sessionConfig(t, t.TempDir(), prov)
			for i := range cfg.Manifest.Models {
				cfg.Manifest.Models[i].Capabilities.MaxOutput = 1000
			}
			if out, err := Run(context.Background(), cfg); err != nil || out.State == StateFailed {
				t.Fatalf("Run() = %+v, %v", out, err)
			}
			var got []int
			for _, req := range prov.requests {
				got = append(got, req.MaxOutputTokens/1000)
			}
			if !slices.Equal(got, tt.want) {
				t.Errorf("limits = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestCutOffReplyStaysInBudget(t *testing.T) {
	t.Setenv("MUXON_HOME", t.TempDir())
	prov := &stepProvider{steps: []step{{resp: provider.Response{FinishReason: "length"}}, {resp: provider.Response{Text: "ok"}}}}
	cfg := sessionConfig(t, t.TempDir(), prov)
	cfg.Caps = DefaultCaps()
	cfg.Caps.CostBudgetUSD = 0.05
	for i := range cfg.Manifest.Models {
		cfg.Manifest.Models[i].Capabilities.MaxOutput = 1000
		cfg.Manifest.Models[i].InputPerM, cfg.Manifest.Models[i].OutputPerM = 0.1, 20
	}
	if out, err := Run(context.Background(), cfg); err != nil || out.State == StateFailed {
		t.Fatalf("Run() = %+v, %v", out, err)
	}
	if len(prov.requests) != 2 || prov.requests[1].MaxOutputTokens != 1000 {
		t.Errorf("requests = %d, want a second one with the normal limit", len(prov.requests))
	}
}

func TestForcedEscalation(t *testing.T) {
	const stronger = "zorp/big"
	tests := []struct {
		name       string
		escalated  string
		config     string
		wantModel  string
		wantReason string
	}{
		{"uses the stronger model", "zorp-big", "", stronger, ""},
		{"even when automatic escalation is off", "zorp-big", "[session]\nmax_escalations = 0\n", stronger, ""},
		{"says why it can't", "", "", "zorp/small", "no stronger model"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("MUXON_HOME", home)
			if err := os.WriteFile(filepath.Join(home, "config.toml"), []byte(tt.config), 0o600); err != nil {
				t.Fatal(err)
			}
			prov := &stepProvider{steps: []step{{resp: provider.Response{Text: "ok"}}}}
			cfg := sessionConfig(t, t.TempDir(), prov)
			caps := config.Capabilities{ContextWindow: 32768, ToolProtocol: "native", EditFormat: "search_replace", PromptVariant: "compact"}
			cfg.Manifest = &config.Manifest{
				Providers: map[string]config.ProviderDef{"zorp": {BaseURL: "https://zorp.example", EscalatedModel: tt.escalated}},
				Models: []config.ModelDef{
					{ID: "zorp-small", Provider: "zorp", Model: "zorp/small", Capabilities: caps, InputPerM: 1, OutputPerM: 1},
					{ID: "zorp-big", Provider: "zorp", Model: stronger, Capabilities: caps, InputPerM: 2, OutputPerM: 2},
				},
				Roles: map[string]config.RoleDef{"worker": {ModelID: "zorp-small"}},
			}
			cfg.ForceEscalate = true
			var skipped string
			cfg.OnEvent = func(ev observability.Event) {
				if ev.Type == "escalate.skipped" {
					skipped = ev.Reason
				}
			}
			if out, err := Run(context.Background(), cfg); err != nil {
				t.Fatalf("Run() = %+v, %v", out, err)
			}
			if got := prov.requests[0].ModelID; got != tt.wantModel {
				t.Errorf("model = %s, want %s", got, tt.wantModel)
			}
			if (tt.wantReason == "") != (skipped == "") || !strings.Contains(skipped, tt.wantReason) {
				t.Errorf("skip reason = %q, want %q", skipped, tt.wantReason)
			}
		})
	}
}

// TestHangingVerify is the check that TestHangingCheckEndsTheRun runs.
func TestHangingVerify(t *testing.T) {
	if os.Getenv("MUXON_TEST_HANG") == "" {
		t.Skip("only runs as a subprocess")
	}
	time.Sleep(time.Minute)
}

func TestHangingCheckEndsTheRun(t *testing.T) {
	t.Setenv("MUXON_HOME", t.TempDir())
	t.Setenv("MUXON_TEST_HANG", "1")
	dir := testutil.CopyFixture(t, "go-failing-test")
	if err := os.WriteFile(filepath.Join(dir, "muxon.toml"), []byte("[verify]\ntimeout = \"1s\"\nbaseline = false\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	finish := func(id string) step { return step{resp: call(t, id, "finish", map[string]any{"summary": "done"})} }
	prov := &stepProvider{steps: []step{
		{resp: call(t, "1", "write", map[string]any{"path": "a.txt", "content": "1"})}, finish("2"),
		{resp: call(t, "3", "write", map[string]any{"path": "a.txt", "content": "2"})}, finish("4"),
	}}
	cfg := sessionConfig(t, dir, prov)
	cfg.Interactive = false
	cfg.VerifyArgv = []string{os.Args[0], "-test.run=^TestHangingVerify$"}
	started := time.Now()
	out, err := Run(context.Background(), cfg)
	if err != nil || out.Reason != "verify_timeout" {
		t.Errorf("Run() = %+v, %v, want verify_timeout", out, err)
	}
	if took := time.Since(started); took > 30*time.Second {
		t.Errorf("took %v", took)
	}
}
