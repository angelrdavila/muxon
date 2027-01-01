package tui

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/angelrdavila/muxon/harness/internal/app"
	"github.com/angelrdavila/muxon/harness/internal/config"
	"github.com/angelrdavila/muxon/harness/internal/director"
	"github.com/angelrdavila/muxon/harness/internal/provider"
	"github.com/angelrdavila/muxon/harness/internal/provider/scripted"
)

func savedSession(t *testing.T, dir string, manifest *config.Manifest) Options {
	t.Helper()
	args, err := json.Marshal(map[string]string{"path": "notes.zz", "content": "hello"})
	if err != nil {
		t.Fatal(err)
	}
	opt := Options{Workspace: dir, SessionID: "saved", Trusted: true, Version: "t", Permission: "edit", Connection: app.Connection{Manifest: manifest}}
	out, err := director.Run(context.Background(), director.Config{
		Goal: "write a note", Workspace: dir, Trusted: true, MuxonVersion: "t", SessionID: opt.SessionID,
		Manifest: manifest, Interactive: true, RegisterAllTools: true,
		Provider: scripted.New([]provider.Response{
			{ToolCalls: []provider.ToolCall{{ID: "1", Name: "write", Arguments: args}}, FinishReason: "tool_calls"},
			{Text: "The note is there."},
		}),
	})
	if err != nil {
		t.Fatalf("Run() = %+v, %v", out, err)
	}
	past, err := director.LoadSession(dir, opt.SessionID)
	if err != nil {
		t.Fatal(err)
	}
	opt.Resumed = &past
	return opt
}

func submitLine(t *testing.T, m Model, line string) Model {
	t.Helper()
	next, _ := m.submit(line)
	return next.(Model)
}

func TestResumeUndoAndClear(t *testing.T) {
	t.Setenv("MUXON_HOME", t.TempDir())
	dir := t.TempDir()
	manifest, err := config.LoadEmbeddedManifest()
	if err != nil {
		t.Fatal(err)
	}
	opt := savedSession(t, dir, manifest)
	m := NewModel(opt)
	text := m.transcriptText()
	for _, want := range []string{"write a note", "notes.zz", "The note is there."} {
		if !strings.Contains(text, want) {
			t.Errorf("transcript lacks %q:\n%s", want, text)
		}
	}
	if len(m.session.History()) != 4 {
		t.Errorf("history = %d messages, want 4", len(m.session.History()))
	}

	m = submitLine(t, m, "/undo")
	if _, err := os.Stat(filepath.Join(dir, "notes.zz")); !os.IsNotExist(err) {
		t.Errorf("notes.zz is still there after /undo: %v", err)
	}
	if last := m.session.History()[len(m.session.History())-1]; last.Role != "user" || !strings.Contains(last.Content, "notes.zz") {
		t.Errorf("the model isn't told about the undo: %+v", last)
	}
	m = submitLine(t, m, "/undo")
	if !strings.Contains(m.transcriptText(), "nothing to undo") {
		t.Errorf("transcript = %s", m.transcriptText())
	}

	m = submitLine(t, m, "/clear")
	past, err := director.LoadSession(dir, opt.SessionID)
	if err != nil || len(past.Messages) != 0 || len(m.session.History()) != 0 {
		t.Errorf("after /clear: %d stored, %d in memory, %v", len(past.Messages), len(m.session.History()), err)
	}
	opt.Resumed = &past
	if text := NewModel(opt).transcriptText(); !strings.Contains(text, "no saved conversation") {
		t.Errorf("transcript = %s", text)
	}
}

func TestInterruptedSessionCanContinue(t *testing.T) {
	past := director.PastSession{Messages: []director.PastMessage{{Message: provider.Message{Role: "user", Content: "go"}}}}
	m := NewModel(Options{Workspace: t.TempDir(), Trusted: true, Resumed: &past})
	if got := m.lastOutcome.State; got != director.StatePaused {
		t.Errorf("state = %q, want paused", got)
	}
}

func TestEscalateSaysWhatHappens(t *testing.T) {
	manifest := func(stronger string) *config.Manifest {
		return &config.Manifest{
			Providers: map[string]config.ProviderDef{"zorp": {EscalatedModel: stronger}},
			Models:    []config.ModelDef{{ID: "small", Provider: "zorp", Model: "zorp/small"}, {ID: "big", Provider: "zorp", Model: "zorp/big"}},
			Roles:     map[string]config.RoleDef{"worker": {ModelID: "small"}},
		}
	}
	for stronger, want := range map[string]string{"big": "zorp/big", "": "no stronger model"} {
		m := submitLine(t, NewModel(Options{Workspace: t.TempDir(), Trusted: true, Connection: app.Connection{Manifest: manifest(stronger)}}), "/escalate")
		if text := m.transcriptText(); !strings.Contains(text, want) || (m.session.Escalating() != "") != (stronger != "") {
			t.Errorf("escalated model %q: next %q, transcript %s", stronger, m.session.Escalating(), text)
		}
	}
}

func TestEscalateCanBeStopped(t *testing.T) {
	for _, stop := range []string{"/escalate", "/escalate off", "/model zorp/small", "/clear"} {
		t.Run(stop, func(t *testing.T) {
			t.Setenv("MUXON_HOME", t.TempDir())
			caps := config.Capabilities{ContextWindow: 32768, ToolProtocol: "native", EditFormat: "search_replace", PromptVariant: "compact"}
			m := NewModel(Options{Workspace: t.TempDir(), Trusted: true, Connection: app.Connection{Provider: &stallingProvider{}, ProviderID: "zorp", Model: "zorp/small", Manifest: &config.Manifest{
				Providers: map[string]config.ProviderDef{"zorp": {BaseURL: "https://zorp.example", EscalatedModel: "big"}},
				Models: []config.ModelDef{
					{ID: "small", Provider: "zorp", Model: "zorp/small", Capabilities: caps},
					{ID: "big", Provider: "zorp", Model: "zorp/big", Capabilities: caps},
				},
				Roles: map[string]config.RoleDef{"worker": {ModelID: "small"}},
			}}})
			m = submitLine(t, m, "/escalate")
			if footer := m.footerView(120); !strings.Contains(footer, "next goal: zorp/big") {
				t.Fatalf("footer = %q", footer)
			}
			m = submitLine(t, m, stop)
			if footer := m.footerView(120); m.session.Escalating() != "" || strings.Contains(footer, "zorp/big") {
				t.Errorf("still escalating to %q, footer %q, transcript %s", m.session.Escalating(), footer, m.transcriptText())
			}
		})
	}
}

// stallingProvider calls a tool once, then answers, and records the models asked.
type stallingProvider struct {
	models []string
}

func (p *stallingProvider) Complete(_ context.Context, req provider.Request) (provider.Response, error) {
	p.models = append(p.models, req.ModelID)
	if len(p.models) == 1 {
		return provider.Response{ToolCalls: []provider.ToolCall{{ID: "1", Name: "glob", Arguments: json.RawMessage(`{"pattern":"*"}`)}}}, nil
	}
	return provider.Response{Text: "ok"}, nil
}

func (p *stallingProvider) Stream(context.Context, provider.Request) (provider.Stream, error) {
	return nil, errors.New("not used")
}

func TestEscalateOffReachesTheGoal(t *testing.T) {
	const small, big = "zorp/small", "zorp/big"
	tests := []struct {
		name     string
		commands []string
		want     string
	}{
		{"on by default", nil, big},
		{"off", []string{"/escalate off"}, small},
		{"back on", []string{"/escalate off", "/escalate on"}, big},
		{"a typo changes nothing", []string{"/escalate off", "/escalate maybe"}, small},
		{"asking once wins over off", []string{"/escalate off", "/escalate"}, big},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("MUXON_HOME", home)
			if err := os.WriteFile(filepath.Join(home, "config.toml"), []byte("[session]\nmax_tool_rounds = 2\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			caps := config.Capabilities{ContextWindow: 32768, ToolProtocol: "native", EditFormat: "search_replace", PromptVariant: "compact"}
			prov := &stallingProvider{}
			m := NewModel(Options{Workspace: t.TempDir(), Trusted: true, SessionID: "escalate-off", Connection: app.Connection{Provider: prov, Model: small, Manifest: &config.Manifest{
				Providers: map[string]config.ProviderDef{"zorp": {BaseURL: "https://zorp.example", EscalatedModel: "big"}},
				Models: []config.ModelDef{
					{ID: "small", Provider: "zorp", Model: small, Capabilities: caps},
					{ID: "big", Provider: "zorp", Model: big, Capabilities: caps},
				},
				Roles: map[string]config.RoleDef{"worker": {ModelID: "small"}},
			}}})
			t.Cleanup(m.session.Close)
			for _, line := range tt.commands {
				m = submitLine(t, m, line)
			}
			m = submitLine(t, m, "hello")
			for range m.events {
			}
			if len(prov.models) == 0 {
				t.Fatal("no model call")
			}
			if got := prov.models[len(prov.models)-1]; got != tt.want {
				t.Errorf("models = %v, want the last to be %s", prov.models, tt.want)
			}
		})
	}
}
