package tui

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/angelrdavila/muxon/harness/internal/app"
	"github.com/angelrdavila/muxon/harness/internal/config"
	"github.com/angelrdavila/muxon/harness/internal/director"
	"github.com/angelrdavila/muxon/harness/internal/provider"
	"github.com/angelrdavila/muxon/harness/internal/provider/scripted"
	"github.com/angelrdavila/muxon/harness/internal/testutil"
)

const mockupPage = ".muxon/mockups/zorp/index.html"

// browser replaces the user's browser. It returns the addresses that were opened.
func browser(t *testing.T, err error) <-chan string {
	t.Helper()
	opened := make(chan string, 10)
	old := openBrowser
	openBrowser = func(address string) error {
		opened <- address
		return err
	}
	t.Cleanup(func() { openBrowser = old })
	return opened
}

// mockupOptions are those of a session whose model makes a mock-up.
func mockupOptions(t *testing.T) Options {
	t.Helper()
	testutil.HomeWithoutBrowser(t)
	manifest, err := config.LoadEmbeddedManifest()
	if err != nil {
		t.Fatal(err)
	}
	var replies []provider.Response
	for _, call := range []struct {
		name string
		args map[string]string
	}{{"write", map[string]string{"path": mockupPage, "content": "<p>zorp"}}, {"preview", map[string]string{"path": mockupPage}}} {
		args, err := json.Marshal(call.args)
		if err != nil {
			t.Fatal(err)
		}
		replies = append(replies, provider.Response{ToolCalls: []provider.ToolCall{{ID: call.name, Name: call.name, Arguments: args}}, FinishReason: "tool_calls"})
	}
	model := scripted.New(append(replies, provider.Response{Text: "What should change?"}))
	return Options{Workspace: testutil.CopyFixture(t, "go-failing-test"), Trusted: true, Connection: app.Connection{Provider: model, Manifest: manifest}}
}

// runPreview submits /preview and shows its result.
func runPreview(t *testing.T, m Model) Model {
	t.Helper()
	next, cmd := m.submit("/preview")
	if cmd == nil {
		return next.(Model)
	}
	next, _ = next.(Model).Update(cmd())
	return next.(Model)
}

func TestMockupInTheTerminal(t *testing.T) {
	addresses := browser(t, nil)
	m := NewModel(mockupOptions(t))
	t.Cleanup(m.session.Close)
	m = runPreview(t, m)
	if text := m.transcriptText(); !strings.HasSuffix(text, "no page to open yet · ask for a mock-up of a screen") || len(addresses) > 0 {
		t.Errorf("before the first page:\n%s", text)
	}

	next, cmd := m.submit("Mock up the zorp page")
	m = drainGoal(t, next.(Model), cmd)
	page, ok := m.session.LastPreview()
	if !ok || m.LastOutcome().State != director.StateDone {
		t.Fatalf("no page, outcome %+v", m.LastOutcome())
	}
	text := m.transcriptText()
	if strings.Count(text, page.URL) != 1 || !strings.Contains(text, "/preview opens it in your browser") || !strings.Contains(text, "Preview "+mockupPage) {
		t.Errorf("transcript:\n%s\nwant the address %s", text, page.URL)
	}
	if view := renderTranscript(m.transcript, 80, false); !strings.Contains(view, page.URL) || strings.Contains(view, "[preview]") {
		t.Errorf("the address is not in one piece:\n%s", view)
	}

	m = runPreview(t, m)
	if text := m.transcriptText(); <-addresses != page.URL || !strings.Contains(text, "opened "+mockupPage+" in your browser") {
		t.Errorf("transcript:\n%s", text)
	}
	browser(t, errors.New("no display"))
	m = runPreview(t, m)
	if text := m.transcriptText(); !strings.HasSuffix(text, "[error] could not open a browser: no display\n[preview] "+page.URL+"\nopen this address yourself to see "+mockupPage) {
		t.Errorf("without a browser:\n%s", text)
	}
	if m = submitLine(t, m, "/preview it"); !strings.HasSuffix(m.transcriptText(), "usage: /preview") {
		t.Errorf("transcript:\n%s", m.transcriptText())
	}
}

func TestPreviewWhileAQuestionIsOpen(t *testing.T) {
	addresses := browser(t, nil)
	m := NewModel(mockupOptions(t))
	t.Cleanup(m.session.Close)
	next, cmd := m.submit("Mock up the zorp page")
	m = drainGoal(t, next.(Model), cmd)
	m.asking = &askUserMsg{id: "1", question: "Which one?"}
	if m = runPreview(t, m); len(addresses) != 1 || m.asking == nil {
		t.Errorf("%d pages opened, still asking %t:\n%s", len(addresses), m.asking != nil, m.transcriptText())
	}
}

// TestPageEndsWithTheProgram resumes a session with a page, opens it, and quits.
func TestPageEndsWithTheProgram(t *testing.T) {
	addresses := browser(t, nil)
	opt := mockupOptions(t)
	m := NewModel(opt)
	next, cmd := m.submit("Mock up the zorp page")
	drainGoal(t, next.(Model), cmd)
	m.session.Close()
	id, past, err := app.LoadPast(opt.Workspace, m.session.ID())
	if err != nil {
		t.Fatal(err)
	}
	opt.SessionID, opt.Resumed = id, &past

	keys, typed := io.Pipe()
	ended := make(chan error, 1)
	go func() { ended <- run(t.Context(), NewModel(opt), tea.WithInput(keys), tea.WithOutput(io.Discard)) }()
	enter := func(line string) {
		t.Helper()
		for _, text := range []string{line, "\r"} {
			if _, err := io.WriteString(typed, text); err != nil {
				t.Fatal(err)
			}
		}
	}
	enter("/preview")
	var address string
	select {
	case address = <-addresses:
	case <-time.After(time.Minute):
		t.Fatal("no page was opened")
	}
	res, err := http.Get(address) //nolint:gosec // G107: the address of the session's own server
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Errorf("status = %d while the program runs", res.StatusCode)
	}
	enter("/exit")
	select {
	case err := <-ended:
		if err != nil {
			t.Error(err)
		}
	case <-time.After(time.Minute):
		t.Fatal("the program did not end")
	}
	if res, err := http.Get(address); err == nil { //nolint:gosec // G107: see above
		res.Body.Close()
		t.Error("the page is still served after the program ended")
	}
}
