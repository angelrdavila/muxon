package tui

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/angelrdavila/muxon/harness/internal/app"
	"github.com/angelrdavila/muxon/harness/internal/config"
	"github.com/angelrdavila/muxon/harness/internal/provider"
	"github.com/angelrdavila/muxon/harness/internal/provider/scripted"
)

const backgroundKey = "MUXON_TEST_BACKGROUND"

// TestBackgroundProgram is the program that process tests run.
func TestBackgroundProgram(t *testing.T) {
	t.Parallel()
	end := os.Getenv(backgroundKey)
	if end == "" {
		t.Skip("only runs as a subprocess")
	}
	fmt.Println("ready")
	for {
		if _, err := os.Stat(end); err == nil {
			os.Exit(3)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// withProcess is a session whose first goal started the process "web". Writing the file
// end ends that process.
func withProcess(t *testing.T) (m Model, end string) {
	t.Helper()
	end = t.TempDir() + "/end"
	t.Setenv(backgroundKey, end)
	args, err := json.Marshal(map[string]any{"action": "start", "name": "web", "argv": []string{os.Args[0], "-test.run=^TestBackgroundProgram$"}})
	if err != nil {
		t.Fatal(err)
	}
	manifest, err := config.LoadEmbeddedManifest()
	if err != nil {
		t.Fatal(err)
	}
	m = NewModel(Options{
		Workspace: t.TempDir(), Trusted: true, Permission: "full",
		Connection: app.Connection{Model: "m0", Manifest: manifest, Provider: scripted.New([]provider.Response{
			{ToolCalls: []provider.ToolCall{{ID: "1", Name: "process", Arguments: args}}, FinishReason: "tool_calls"},
			{Text: "It runs."},
		})},
	})
	t.Cleanup(m.session.Close)
	updated, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m = updated.(Model)
	cmd := m.start(func() error { return m.session.Send("run it") })
	return drainGoal(t, m, cmd), end
}

func enter(t *testing.T, m Model, line string) (Model, tea.Cmd) {
	t.Helper()
	updated, cmd := m.submit(line)
	return updated.(Model), cmd
}

func TestProcessesCommand(t *testing.T) {
	m, _ := withProcess(t)
	if view := m.View(); !strings.Contains(view, "1 running") {
		t.Errorf("the footer does not say what runs:\n%s", view)
	}
	m, _ = enter(t, m, "/processes")
	if text := m.transcriptText(); !strings.Contains(text, "web · running · ") {
		t.Errorf("no list of processes:\n%s", text)
	}
	m, _ = enter(t, m, "/ps web")
	if text := m.transcriptText(); !strings.HasSuffix(text, "\nready") {
		t.Errorf("no output of the process:\n%s", text)
	}
	m, _ = enter(t, m, "/processes zorp")
	if text := m.transcriptText(); !strings.Contains(text, `no process named "zorp"`) {
		t.Errorf("no word about a wrong name:\n%s", text)
	}
	list, _ := m.processSuggestions("/processes st")
	if len(list) != 1 || list[0].insert != "/processes stop web" {
		t.Errorf("suggestions = %+v, want to stop web", list)
	}
	m, stop := enter(t, m, "/processes stop web")
	updated, _ := m.Update(stop())
	m = updated.(Model)
	if text := m.transcriptText(); !strings.HasSuffix(text, "stopped web") || len(m.session.LiveProcesses()) != 0 {
		t.Errorf("the process was not stopped:\n%s", text)
	}
	if view := m.View(); strings.Contains(view, "1 running") {
		t.Errorf("the footer still says that it runs:\n%s", view)
	}
}

func TestProcessesCommandWithoutProcesses(t *testing.T) {
	t.Parallel()
	m, _ := enter(t, sessionModel(t.TempDir()), "/processes stop")
	if text := m.transcriptText(); text != "nothing runs in the background" {
		t.Errorf("transcript = %q", text)
	}
}

func TestProcessThatEndsBetweenGoals(t *testing.T) {
	m, end := withProcess(t)
	updated, _ := m.Update(m.processes.next())
	m = updated.(Model)
	if err := os.WriteFile(end, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	updated, _ = m.Update(m.processes.next())
	if text := updated.(Model).transcriptText(); !strings.Contains(text, "web ended with exit code 3 · /processes web") {
		t.Errorf("no word about the end:\n%s", text)
	}
}
