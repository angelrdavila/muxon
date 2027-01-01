package tui

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/angelrdavila/muxon/harness/internal/app"
	"github.com/angelrdavila/muxon/harness/internal/config"
	"github.com/angelrdavila/muxon/harness/internal/director"
	"github.com/angelrdavila/muxon/harness/internal/provider"
	"github.com/angelrdavila/muxon/harness/internal/provider/scripted"
	"github.com/angelrdavila/muxon/harness/internal/testutil"
)

// endlessProvider answers only when the goal is cancelled.
type endlessProvider struct{ provider.Provider }

func (endlessProvider) Complete(ctx context.Context, _ provider.Request) (provider.Response, error) {
	<-ctx.Done()
	return provider.Response{}, ctx.Err()
}

// designModel returns an interface whose model writes DESIGN.md.
func designModel(t *testing.T, trusted bool) (Model, *scripted.Provider) {
	t.Helper()
	t.Setenv("MUXON_HOME", t.TempDir())
	t.Setenv("MUXON_TRUST", "")
	manifest, err := config.LoadEmbeddedManifest()
	if err != nil {
		t.Fatal(err)
	}
	args, err := json.Marshal(map[string]string{"path": "DESIGN.md", "content": "# Zorp\n"})
	if err != nil {
		t.Fatal(err)
	}
	dir := testutil.CopyFixture(t, "go-failing-test")
	if err := os.WriteFile(filepath.Join(dir, "muxon.toml"), []byte("[verify]\ncommand = \"go version\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	model := scripted.New([]provider.Response{
		{ToolCalls: []provider.ToolCall{{ID: "1", Name: "write", Arguments: args}}, FinishReason: "tool_calls"},
		{Text: "It covers the output."},
	})
	m := NewModel(Options{Workspace: dir, Trusted: trusted, Connection: app.Connection{Provider: model, Manifest: manifest}})
	t.Cleanup(m.session.Close)
	return m, model
}

func TestDesignCommand(t *testing.T) {
	m, model := designModel(t, true)
	next, cmd := m.submit("/design")
	m = drainGoal(t, next.(Model), cmd)
	if text := m.transcriptText(); m.LastOutcome().State != director.StateDone || !strings.Contains(text, "> Write DESIGN.md") {
		t.Fatalf("outcome %+v, transcript:\n%s", m.LastOutcome(), text)
	}
	var sent strings.Builder
	for _, msg := range model.Requests()[0].Messages {
		sent.WriteString(msg.Content + "\n")
	}
	if !strings.Contains(sent.String(), "# Write or update the design file") {
		t.Errorf("the goal started without the skill:\n%s", sent.String())
	}
	m = submitLine(t, m, "/design")
	if text := m.transcriptText(); !strings.Contains(text, "> Update DESIGN.md") {
		t.Errorf("transcript:\n%s", text)
	}
}

func TestDesignCommandAsksForTrustFirst(t *testing.T) {
	m, _ := designModel(t, false)
	next, _ := m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	next, cmd := next.(Model).submit("/design")
	if m = next.(Model); cmd != nil || m.modal == nil || strings.Contains(m.transcriptText(), "> Write") {
		t.Fatalf("the goal started in an untrusted workspace:\n%s", m.transcriptText())
	}
	next, cmd = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("o")})
	if m = drainGoal(t, next.(Model), cmd); m.LastOutcome().State != director.StateDone || !strings.Contains(m.transcriptText(), "> Write DESIGN.md") {
		t.Errorf("outcome %+v, transcript:\n%s", m.LastOutcome(), m.transcriptText())
	}
}

func TestDesignCommandSaysWhyNothingStarts(t *testing.T) {
	for _, tt := range []struct {
		name, line, want string
		prepare          func(t *testing.T, m *Model)
	}{
		{"no provider", "/design", "No provider connected · run /providers", func(_ *testing.T, m *Model) {
			setConn(*m, func(c *app.Connection) { c.Provider = nil })
		}},
		{"a goal runs", "/design", "a goal is running · /abort it before /design", func(t *testing.T, m *Model) {
			setConn(*m, func(c *app.Connection) { c.Provider = endlessProvider{} })
			if err := m.session.Send("wait"); err != nil {
				t.Fatal(err)
			}
		}},
		{"words after the command", "/design make it blue", "usage: /design", func(*testing.T, *Model) {}},
		{"a path that leads out", "/design", "[error] not sent: [design] file: path escapes workspace: ../zorp.md", func(t *testing.T, m *Model) {
			if err := os.WriteFile(filepath.Join(m.opt.Workspace, "muxon.toml"), []byte("[design]\nfile = '../zorp.md'\n"), 0o600); err != nil {
				t.Fatal(err)
			}
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			m, model := designModel(t, true)
			tt.prepare(t, &m)
			m = submitLine(t, m, tt.line)
			if text := m.transcriptText(); !strings.HasSuffix(text, tt.want) || len(model.Requests()) > 0 {
				t.Errorf("%d requests, transcript:\n%s\nwant %q at the end", len(model.Requests()), text, tt.want)
			}
		})
	}
}
