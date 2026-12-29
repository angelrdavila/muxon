package tui

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/PLACEHOLDER/muxon/harness/internal/config"
	"github.com/PLACEHOLDER/muxon/harness/internal/director"
	"github.com/PLACEHOLDER/muxon/harness/internal/provider"
	"github.com/PLACEHOLDER/muxon/harness/internal/provider/scripted"
)

func savedSession(t *testing.T, dir string, manifest *config.Manifest) Options {
	t.Helper()
	args, err := json.Marshal(map[string]string{"path": "notes.zz", "content": "hello"})
	if err != nil {
		t.Fatal(err)
	}
	opt := Options{Workspace: dir, SessionID: "saved", Trusted: true, Manifest: manifest, Version: "t", Permission: "edit"}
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
	if len(m.history) != 4 {
		t.Errorf("history = %d messages, want 4", len(m.history))
	}

	m = submitLine(t, m, "/undo")
	if _, err := os.Stat(filepath.Join(dir, "notes.zz")); !os.IsNotExist(err) {
		t.Errorf("notes.zz is still there after /undo: %v", err)
	}
	if last := m.history[len(m.history)-1]; last.Role != "user" || !strings.Contains(last.Content, "notes.zz") {
		t.Errorf("the model isn't told about the undo: %+v", last)
	}
	m = submitLine(t, m, "/undo")
	if !strings.Contains(m.transcriptText(), "nothing to undo") {
		t.Errorf("transcript = %s", m.transcriptText())
	}

	m = submitLine(t, m, "/clear")
	past, err := director.LoadSession(dir, opt.SessionID)
	if err != nil || len(past.Messages) != 0 || len(m.history) != 0 {
		t.Errorf("after /clear: %d stored, %d in memory, %v", len(past.Messages), len(m.history), err)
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
		m := submitLine(t, NewModel(Options{Workspace: t.TempDir(), Trusted: true, Manifest: manifest(stronger)}), "/escalate")
		if text := m.transcriptText(); !strings.Contains(text, want) || m.forceEscalate != (stronger != "") {
			t.Errorf("escalated model %q: force %t, transcript %s", stronger, m.forceEscalate, text)
		}
	}
}
