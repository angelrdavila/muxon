package tui

import (
	"context"
	"encoding/json"
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/PLACEHOLDER/muxon/harness/internal/app"
	"github.com/PLACEHOLDER/muxon/harness/internal/config"
	"github.com/PLACEHOLDER/muxon/harness/internal/provider"
	"github.com/PLACEHOLDER/muxon/harness/internal/provider/scripted"
	"github.com/PLACEHOLDER/muxon/harness/internal/testutil"
)

// serverModel returns a model whose session keeps web servers with these names running,
// and the addresses of the servers.
func serverModel(t *testing.T, names ...string) (Model, []string) {
	t.Helper()
	manifest, err := config.LoadEmbeddedManifest()
	if err != nil {
		t.Fatal(err)
	}
	m := sessionModel(t.TempDir())
	t.Cleanup(m.session.Close)
	var script []provider.Response
	for _, name := range names {
		args, err := json.Marshal(map[string]any{"action": "start", "name": name, "argv": testutil.Program(t, "serve", "wait")})
		if err != nil {
			t.Fatal(err)
		}
		script = append(script, provider.Response{
			ToolCalls: []provider.ToolCall{{ID: name, Name: "process", Arguments: args}}, FinishReason: "tool_calls",
		})
	}
	setConn(m, func(c *app.Connection) {
		c.Manifest, c.Provider = manifest, scripted.New(append(script, provider.Response{Text: "They run."}))
	})
	if err := m.session.SetAuto(true); err != nil {
		t.Fatal(err)
	}
	var urls []string
	done := make(chan struct{})
	_, stop := m.session.Subscribe(func(ev app.Event) {
		switch ev := ev.(type) {
		case app.ToolActivity:
			for _, field := range strings.Fields(ev.Output) {
				if strings.HasPrefix(field, "http://") {
					urls = append(urls, field)
				}
			}
		case app.GoalFinished:
			close(done)
		}
	})
	defer stop()
	if err := m.session.Send("start them"); err != nil {
		t.Fatal(err)
	}
	<-done
	if len(urls) != len(names) {
		t.Fatalf("%d servers were started, want %d", len(urls), len(names))
	}
	return m, urls
}

func command(t *testing.T, m Model, line string) Model {
	t.Helper()
	m.input.SetValue(line)
	m.completeDismissed = true
	return pressKey(t, m, tea.KeyMsg{Type: tea.KeyEnter})
}

func TestProcessesCommand(t *testing.T) {
	m, urls := serverModel(t, "web2", "web")
	if view := m.View(); !strings.Contains(view, "2 processes running") {
		t.Errorf("the footer does not say what runs:\n%s", view)
	}
	m = command(t, m, "/processes")
	for _, want := range []string{"2 processes running", "web2  ", "web   ", "serve wait · in the project folder"} {
		if !strings.Contains(m.transcriptText(), want) {
			t.Errorf("/processes does not show %q:\n%s", want, m.transcriptText())
		}
	}
	for line, want := range map[string]string{
		"/processes ": "", "/processes s": "stop web2,stop web", "/processes stop web": "", "/processes stop web2": "", "/processes stop x": "",
	} {
		m.completeDismissed = false
		m.input.SetValue(line)
		if got := strings.Join(labels(m.currentSuggestions()), ","); got != want {
			t.Errorf("suggestions for %q = %q, want %q", line, got, want)
		}
	}

	m = command(t, m, "/processes stop web")
	for deadline := time.Now().Add(10 * time.Second); len(m.session.Processes()) > 1; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("still running: %+v", m.session.Processes())
		}
	}
	if !testutil.Answers(urls[0]) || testutil.Answers(urls[1]) {
		t.Error("another process than web was stopped")
	}
	if view := m.View(); !strings.Contains(view, "1 process running") {
		t.Errorf("the footer does not say that one is left:\n%s", view)
	}
	for line, want := range map[string]string{
		"/processes stop web": `[error] no process named "web" is running`, "/processes restart": "usage: /processes",
	} {
		if m = command(t, m, line); !strings.Contains(m.transcriptText(), want) {
			t.Errorf("%s does not say %q:\n%s", line, want, m.transcriptText())
		}
	}
}

func TestNoProcesses(t *testing.T) {
	m := command(t, sessionModel(t.TempDir()), "/processes")
	if !strings.Contains(m.transcriptText(), "no processes running") {
		t.Errorf("transcript:\n%s", m.transcriptText())
	}
	if strings.Contains(m.footerView(m.contentWidth()), "process") {
		t.Error("the footer speaks of processes although none run")
	}
}

func TestQuittingStopsProcesses(t *testing.T) {
	for name, quit := range map[string]func(keys io.Writer, cancel func()){
		"/exit": func(keys io.Writer, _ func()) {
			_, _ = io.WriteString(keys, "/exit")
			time.Sleep(100 * time.Millisecond)
			_, _ = io.WriteString(keys, "\r")
		},
		"signal": func(_ io.Writer, cancel func()) { cancel() },
	} {
		t.Run(name, func(t *testing.T) {
			m, urls := serverModel(t, "web")
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			screen, keys := io.Pipe()
			defer screen.Close()
			ended := make(chan error, 1)
			go func() { ended <- run(ctx, m, tea.WithInput(screen), tea.WithOutput(io.Discard)) }()
			quit(keys, cancel)
			select {
			case err := <-ended:
				if err != nil {
					t.Errorf("run() = %v", err)
				}
			case <-time.After(20 * time.Second):
				t.Fatal("the program did not end")
			}
			if testutil.Answers(urls[0]) {
				t.Error("the server still answers")
			}
		})
	}
}

func TestScreenFollowsProcesses(t *testing.T) {
	m, _ := serverModel(t, "web")
	screen, keys := io.Pipe()
	defer keys.Close()
	drawn := &screenText{}
	ctx, cancel := context.WithCancel(t.Context())
	ended := make(chan error, 1)
	go func() { ended <- run(ctx, m, tea.WithInput(screen), tea.WithOutput(drawn)) }()
	drawn.waitFor(t, "1 process running")
	drawn.reset()
	if err := m.session.StopProcess("web"); err != nil {
		t.Fatal(err)
	}
	drawn.waitFor(t, "muxon")
	if text := drawn.text(); strings.Contains(text, "running") {
		t.Errorf("the footer was drawn as %q", text)
	}
	cancel()
	if err := <-ended; err != nil {
		t.Error(err)
	}
}

// screenText is what a program drew.
type screenText struct {
	mu   sync.Mutex
	data []byte
}

func (s *screenText) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.data = append(s.data, p...)
	return len(p), nil
}

func (s *screenText) text() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return string(s.data)
}

func (s *screenText) reset() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.data = nil
}

func (s *screenText) waitFor(t *testing.T, want string) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); !strings.Contains(s.text(), want); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("the screen shows %q, want %q", s.text(), want)
		}
	}
}
