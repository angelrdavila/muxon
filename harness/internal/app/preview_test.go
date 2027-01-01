package app

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/angelrdavila/muxon/harness/internal/config"
	"github.com/angelrdavila/muxon/harness/internal/director"
	"github.com/angelrdavila/muxon/harness/internal/preview"
	"github.com/angelrdavila/muxon/harness/internal/provider"
	"github.com/angelrdavila/muxon/harness/internal/provider/scripted"
	"github.com/angelrdavila/muxon/harness/internal/testutil"
)

const (
	zorpPage   = ".muxon/mockups/zorp/index.html"
	zorpStyle  = ".muxon/mockups/zorp/style.css"
	otherPage  = ".muxon/mockups/other/index.html"
	mockupNote = "The user is looking at your mock-up "
)

// step is one tool call of a scripted model, or its last text if there is no tool.
type step struct {
	tool string
	args map[string]any
	text string
}

func writeStep(path, content string) step {
	return step{tool: "write", args: map[string]any{"path": path, "content": content}}
}

func previewStep(path string) step { return step{tool: "preview", args: map[string]any{"path": path}} }

func finishStep(text string) step {
	return step{tool: "finish", args: map[string]any{"summary": text}}
}

// speak returns the replies of a model that takes steps in the given protocol.
func speak(t *testing.T, protocol string, steps ...step) *scripted.Provider {
	t.Helper()
	var replies []provider.Response
	for i, s := range steps {
		raw, err := json.Marshal(s.args)
		if err != nil {
			t.Fatal(err)
		}
		switch {
		case s.tool == "":
			replies = append(replies, provider.Response{Text: s.text})
		case protocol == "native":
			replies = append(replies, provider.Response{
				ToolCalls: []provider.ToolCall{{ID: fmt.Sprint(i), Name: s.tool, Arguments: raw}}, FinishReason: "tool_calls",
			})
		default:
			replies = append(replies, provider.Response{Text: fmt.Sprintf(`{"tool":%q}`, s.tool)}, provider.Response{Text: string(raw)})
		}
	}
	return scripted.New(replies)
}

// goal runs a goal with a scripted model and answers its questions in turn. It returns
// the events and what the model was sent.
func goal(t *testing.T, s *Session, events <-chan Event, protocol, text string, answers []string, steps ...step) ([]Event, []provider.Request) {
	t.Helper()
	model := speak(t, protocol, steps...)
	manifest, err := config.LoadEmbeddedManifest()
	if err != nil {
		t.Fatal(err)
	}
	worker, err := manifest.ResolveRole("worker")
	if err != nil {
		t.Fatal(err)
	}
	worker.Capabilities.ToolProtocol = protocol
	s.SetConnection(Connection{Provider: model, Manifest: manifest})
	if err := s.Send(text); err != nil {
		t.Fatal(err)
	}
	var seen []Event
	for {
		seen = append(seen, until(t, events, func(ev Event) bool { return isKind[QuestionAsked](ev) || isKind[GoalFinished](ev) })...)
		question, asked := seen[len(seen)-1].(QuestionAsked)
		if !asked {
			break
		}
		if len(answers) == 0 {
			t.Fatalf("a question that nobody expects: %+v", question)
		}
		if err := s.Answer(question.ID, answers[0]); err != nil {
			t.Fatal(err)
		}
		answers = answers[1:]
	}
	if done := seen[len(seen)-1].(GoalFinished); done.Outcome.State != director.StateDone || done.Error != "" || len(answers) > 0 {
		t.Fatalf("goal %q ended as %+v, %q with %d answers left", text, done.Outcome, done.Error, len(answers))
	}
	return seen, model.Requests()
}

func opened(seen []Event) []PreviewOpened {
	var pages []PreviewOpened
	for _, ev := range seen {
		if page, ok := ev.(PreviewOpened); ok {
			pages = append(pages, page)
		}
	}
	return pages
}

func get(t *testing.T, address string) (string, error) {
	t.Helper()
	res, err := http.Get(address) //nolint:gosec // G107: the address of the session's own server
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	body, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	if res.StatusCode != http.StatusOK {
		return "", fmt.Errorf("status %d", res.StatusCode)
	}
	return string(body), nil
}

// wantPage checks that an address leads to a page, and that the page has a text.
func wantPage(t *testing.T, page PreviewOpened, path, text string) {
	t.Helper()
	if page.Path != path {
		t.Errorf("page = %q, want %q", page.Path, path)
	}
	if frame, err := get(t, page.URL); err != nil || !strings.Contains(frame, "<iframe") {
		t.Errorf("the address of %s leads to %q, %v", path, frame, err)
	}
	if got, err := get(t, page.URL+"files/index.html"); err != nil || !strings.Contains(got, text) {
		t.Errorf("%s = %q, %v, want %q in it", path, got, err, text)
	}
}

func mockupSession(t *testing.T) (*Session, <-chan Event) {
	t.Helper()
	testutil.HomeWithoutBrowser(t)
	s := testSession(t)
	writeFile(t, s, ".gitignore", ".muxon/\n")
	writeFile(t, s, "muxon.toml", "[verify]\ncommand = \"go zorp\"\n")
	return s, watch(t, s)
}

// TestMockupFromTheGoalToThePage also shows that no check runs, because it would fail.
func TestMockupFromTheGoalToThePage(t *testing.T) {
	for _, protocol := range []string{"native", "two_step"} {
		t.Run(protocol, func(t *testing.T) {
			s, events := mockupSession(t)
			if _, ok := s.LastPreview(); ok {
				t.Error("a new session has a page")
			}
			load := step{tool: "skill", args: map[string]any{"name": "mockup"}}

			seen, sent := goal(t, s, events, protocol, "Mock up the zorp page", nil,
				load, writeStep(zorpPage, "<link rel=stylesheet href=style.css><button>small</button>"), writeStep(zorpStyle, "button { font-size: 1rem }"),
				previewStep(zorpPage), finishStep("It shows the zorp page. What should change?"))
			first := opened(seen)
			if len(first) != 1 {
				t.Fatalf("pages = %+v, want one", first)
			}
			wantPage(t, first[0], zorpPage, "small")
			if last, ok := s.LastPreview(); !ok || last != first[0] {
				t.Errorf("LastPreview() = %+v, %t, want %+v", last, ok, first[0])
			}
			if got := prompt(sent[0]); strings.Contains(got, mockupNote) || strings.Contains(got, "# Make or change a mock-up") || !strings.Contains(got, "mockup: Make or change a mock-up") {
				t.Errorf("the first prompt should only name the skill:\n%s", got)
			}
			if got := prompt(sent[len(sent)-1]); !strings.Contains(got, "# Make or change a mock-up") || !strings.Contains(got, first[0].URL) {
				t.Errorf("the model did not get the skill and the address:\n%s", got)
			}

			seen, sent = goal(t, s, events, protocol, "Make the button bigger", nil,
				load, step{tool: "patch", args: map[string]any{"path": zorpStyle, "replacements": []map[string]string{{"search": "1rem", "replace": "2rem"}}}},
				previewStep(".muxon/mockups/zorp"), finishStep("The button is bigger."))
			if got := prompt(sent[0]); strings.Count(got, mockupNote+zorpPage) != 1 || strings.Contains(got, "# Make or change a mock-up") {
				t.Errorf("the next goal should start with the name of the mock-up:\n%s", got)
			}
			if again := opened(seen); len(again) != 1 || again[0] != first[0] {
				t.Errorf("the changed mock-up = %+v, want the same page %+v", again, first[0])
			}
			if css, err := get(t, first[0].URL+"files/style.css"); err != nil || !strings.Contains(css, "2rem") {
				t.Errorf("the open page still has %q, %v", css, err)
			}

			seen, _ = goal(t, s, events, protocol, "And a second one", nil,
				writeStep(otherPage, "<p>second"), previewStep(otherPage), finishStep("There are two now."))
			second := opened(seen)
			if len(second) != 1 || second[0].URL == first[0].URL {
				t.Fatalf("pages = %+v, want another address than %+v", second, first[0])
			}
			wantPage(t, second[0], otherPage, "second")
			wantPage(t, first[0], zorpPage, "small")
			if last, ok := s.LastPreview(); !ok || last != second[0] {
				t.Errorf("LastPreview() = %+v, %t, want %+v", last, ok, second[0])
			}
		})
	}
}

// TestOfferToWriteTheDesignFile plays a model that follows the skill. It shows that the
// goal goes on after each answer.
func TestOfferToWriteTheDesignFile(t *testing.T) {
	ask := step{tool: "ask_user", args: map[string]any{
		"question": "There is no design file yet. Write it first, so that mock-ups fit your app?",
		"choices":  []string{"Yes, write it first", "No, only the mock-up"},
	}}
	load := func(name string) step { return step{tool: "skill", args: map[string]any{"name": name}} }
	mockUp := []step{writeStep(zorpPage, "<p>zorp"), previewStep(zorpPage), finishStep("There it is.")}
	for _, protocol := range []string{"native", "two_step"} {
		for _, tt := range []struct {
			name, answer string
			before       []step
			skills       []string
			design       bool
		}{
			{"yes", "Yes, write it first", []step{load("design-file"), writeStep("DESIGN.md", "# Zorp\n")}, []string{"mockup", "design-file"}, true},
			{"no", "No, only the mock-up", nil, []string{"mockup"}, false},
			{"no answer", "", nil, []string{"mockup"}, false},
		} {
			t.Run(protocol+" "+tt.name, func(t *testing.T) {
				s, events := mockupSession(t)
				writeFile(t, s, "muxon.toml", "[verify]\ncommand = \"go version\"\n")
				steps := slices.Concat([]step{load("mockup"), ask}, tt.before, mockUp)
				seen, sent := goal(t, s, events, protocol, "Mock up the zorp page", []string{tt.answer}, steps...)
				if len(opened(seen)) != 1 {
					t.Errorf("pages = %+v, want one", opened(seen))
				}
				if got := seen[len(seen)-1].(GoalFinished).Outcome; !slices.Equal(got.Skills, tt.skills) || got.Changed != tt.design {
					t.Errorf("skills = %q, Changed %t, want %q, %t", got.Skills, got.Changed, tt.skills, tt.design)
				}
				if got := prompt(sent[len(sent)-1]); !strings.Contains(got, "# Make or change a mock-up") || strings.Contains(got, "# Write or update the design file") != tt.design {
					t.Errorf("the last prompt lacks a skill:\n%s", got)
				}

				_, sent = goal(t, s, events, protocol, "Make it green", nil, finishStep("Nothing to do."))
				got := prompt(sent[0])
				if !strings.Contains(got, mockupNote+zorpPage) || strings.Contains(got, "DESIGN.md"+designNote) != tt.design {
					t.Errorf("the next goal should know the mock-up, and the design file %t:\n%s", tt.design, got)
				}
			})
		}
	}
}

func TestMockupOfAnEarlierGoalIsForgottenOnceTheProjectChanged(t *testing.T) {
	s, events := mockupSession(t)
	writeFile(t, s, "muxon.toml", "[verify]\ncommand = \"go version\"\n")
	goal(t, s, events, "native", "Mock up the zorp page", nil, writeStep(zorpPage, "<p>zorp"), previewStep(zorpPage), step{text: "There it is."})
	for _, tt := range []struct {
		text  string
		steps []step
		want  bool
	}{
		{"What is a zorp?", []step{{text: "A sound."}}, true},
		{"Build it", []step{writeStep("zorp.zz", "zorp"), {text: "Built."}}, true},
		{"Make it bigger", []step{{text: "Done."}}, false},
	} {
		_, sent := goal(t, s, events, "native", tt.text, nil, tt.steps...)
		if got := strings.Contains(prompt(sent[0]), mockupNote); got != tt.want {
			t.Errorf("goal %q knows the mock-up: %t, want %t", tt.text, got, tt.want)
		}
	}
	if page, ok := s.LastPreview(); !ok || page.Path != zorpPage {
		t.Errorf("LastPreview() = %+v, %t, want the mock-up", page, ok)
	}
}

func TestPreviewOfOtherPages(t *testing.T) {
	s, events := mockupSession(t)
	writeFile(t, s, "docs/index.html", "<p>docs")
	writeFile(t, s, "notes.txt", "zorp")
	seen, sent := goal(t, s, events, "native", "Show me the docs", nil,
		previewStep("gone.html"), previewStep("../zorp.html"), previewStep("notes.txt"), previewStep("docs"), step{text: "There."})
	pages := opened(seen)
	if len(pages) != 2 || pages[0].Path != "notes.txt" {
		t.Fatalf("pages = %+v, want the notes and the docs", pages)
	}
	wantPage(t, pages[1], "docs/index.html", "docs")
	last := prompt(sent[len(sent)-1])
	for _, want := range []string{`preview "gone.html"`, "inside it"} {
		if !strings.Contains(last, want) {
			t.Errorf("the model did not learn %q:\n%s", want, last)
		}
	}
	if _, sent := goal(t, s, events, "native", "Thanks", nil, step{text: "Sure."}); strings.Contains(prompt(sent[0]), mockupNote) {
		t.Error("a page of the project counts as a mock-up")
	}
}

// TestMarkdownIsShownNextToAMockup shows a document while the user works on a mock-up, by the
// model and by the user. The next goal is still about the mock-up.
func TestMarkdownIsShownNextToAMockup(t *testing.T) {
	s, events := mockupSession(t)
	writeFile(t, s, "docs/zorp.md", "# Zorp notes")
	seen, _ := goal(t, s, events, "native", "Mock up the zorp page", nil,
		writeStep(zorpPage, "<p>zorp"), previewStep(zorpPage), previewStep("docs/zorp.md"), step{text: "There."})
	pages := opened(seen)
	if len(pages) != 2 || pages[0].Kind == DocumentMarkdown || pages[1].Kind != DocumentMarkdown || pages[1].Path != "docs/zorp.md" {
		t.Fatalf("pages = %+v", pages)
	}
	if text, err := get(t, pages[1].URL+"files/zorp.md"); err != nil || !strings.Contains(text, ">Zorp notes</h1>") {
		t.Errorf("the document is shown as %q, %v", text, err)
	}
	if last, ok := s.LastPreview(); !ok || last != pages[1] {
		t.Errorf("the last page is %+v, want %+v", last, pages[1])
	}
	if again, err := s.OpenPreview("docs/zorp.md"); err != nil || again != pages[1] {
		t.Errorf("OpenPreview = %+v, %v", again, err)
	}
	_, sent := goal(t, s, events, "native", "Make it bigger", nil, step{text: "Done."})
	if !strings.Contains(prompt(sent[0]), mockupNote+zorpPage) {
		t.Error("the mock-up is forgotten after a document was shown")
	}
}

func TestUndoTakesBackAMockup(t *testing.T) {
	s, events := mockupSession(t)
	goal(t, s, events, "native", "Mock up the zorp page", nil, writeStep(zorpPage, "<p>one"), previewStep(zorpPage), step{text: "There."})
	goal(t, s, events, "native", "Change it", nil, writeStep(zorpPage, "<p>two"), previewStep(zorpPage), step{text: "Changed."})
	for _, want := range []string{"<p>one", ""} {
		if res, err := s.Undo(); err != nil || !slices.Contains(res.Restored, zorpPage) {
			t.Fatalf("Undo() = %+v, %v", res, err)
		}
		if text, _ := os.ReadFile(filepath.Join(s.Workspace(), filepath.FromSlash(zorpPage))); string(text) != want {
			t.Errorf("the page is %q, want %q", text, want)
		}
	}
	if page, ok := s.LastPreview(); ok {
		t.Errorf("LastPreview() = %+v for a page that is gone", page)
	}
	if _, sent := goal(t, s, events, "native", "Hello", nil, step{text: "Hi."}); strings.Contains(prompt(sent[0]), mockupNote) {
		t.Error("the next goal is told about a mock-up that is gone")
	}
}

func TestResumedSessionOpensItsPageAgain(t *testing.T) {
	s, events := mockupSession(t)
	seen, _ := goal(t, s, events, "native", "Mock up the zorp page", nil,
		writeStep(zorpPage, "<p>zorp"), previewStep(zorpPage), writeStep(otherPage, "<p>other"), previewStep(otherPage), step{text: "There."})
	old := opened(seen)
	s.Close()
	for _, page := range old {
		if _, err := get(t, page.URL); err == nil {
			t.Errorf("%s is still served after the end of the session", page.Path)
		}
	}
	if page, ok := s.LastPreview(); ok {
		t.Errorf("LastPreview() after Close = %+v", page)
	}

	resume := func() (*Session, <-chan Event) {
		t.Helper()
		id, past, err := LoadPast(s.Workspace(), s.ID())
		if err != nil {
			t.Fatal(err)
		}
		next := NewSession(SessionOptions{Workspace: s.Workspace(), ID: id, Past: &past, Trusted: true})
		t.Cleanup(next.Close)
		return next, watch(t, next)
	}
	next, events := resume()
	page, ok := next.LastPreview()
	if !ok || page.URL == old[1].URL {
		t.Fatalf("LastPreview() = %+v, %t, want a new address", page, ok)
	}
	wantPage(t, page, otherPage, "other")
	if _, sent := goal(t, next, events, "native", "Make it bigger", nil, step{text: "Done."}); !strings.Contains(prompt(sent[0]), mockupNote+otherPage) {
		t.Errorf("the resumed session forgot the mock-up:\n%s", prompt(sent[0]))
	}
	next.Close()

	if err := os.Remove(filepath.Join(s.Workspace(), filepath.FromSlash(otherPage))); err != nil {
		t.Fatal(err)
	}
	next, _ = resume()
	if page, ok := next.LastPreview(); !ok || page.Path != zorpPage {
		t.Errorf("LastPreview() without the last page = %+v, %t, want the one before", page, ok)
	}
	if err := next.Clear(); err != nil {
		t.Fatal(err)
	}
	if page, ok := next.LastPreview(); ok {
		t.Errorf("LastPreview() after Clear = %+v", page)
	}
}

// TestMockupThatStartsAsADocument has a model that writes down its idea before it makes the
// page. The user is already working on the mock-up then.
func TestMockupThatStartsAsADocument(t *testing.T) {
	const idea = ".muxon/mockups/zorp.md"
	s, events := mockupSession(t)
	goal(t, s, events, "native", "Mock up the zorp page", nil,
		writeStep(idea, "# Zorp"), previewStep(idea), step{text: "There."})
	if _, sent := goal(t, s, events, "native", "Go on", nil, step{text: "Done."}); !strings.Contains(prompt(sent[0]), mockupNote+idea) {
		t.Error("the idea of a mock-up does not count as one in work")
	}
	s = reopen(t, s)
	events = watch(t, s)
	_, sent := goal(t, s, events, "native", "Go on", nil,
		writeStep(zorpPage, "<p>zorp"), previewStep(zorpPage), previewStep(idea), step{text: "There."})
	if !strings.Contains(prompt(sent[0]), mockupNote+idea) {
		t.Error("the resumed session forgot the mock-up")
	}
	if _, sent := goal(t, s, events, "native", "Make it bigger", nil, step{text: "Done."}); !strings.Contains(prompt(sent[0]), mockupNote+zorpPage) {
		t.Error("the page is not the mock-up in work, although it was shown")
	}
}

func TestOpenPreviewAgain(t *testing.T) {
	s, events := mockupSession(t)
	seen, _ := goal(t, s, events, "native", "Mock up two pages", nil,
		writeStep(zorpPage, "<p>zorp"), previewStep(zorpPage), writeStep(otherPage, "<p>other"), previewStep(otherPage), step{text: "There."})
	first := opened(seen)[0]
	page, err := s.OpenPreview(zorpPage)
	if err != nil || page != first {
		t.Errorf("OpenPreview() = %+v, %v, want the address %+v", page, err, first)
	}
	if last, ok := s.LastPreview(); !ok || last != first {
		t.Errorf("LastPreview() = %+v, %t, want the page that the user opened", last, ok)
	}
	seen, sent := goal(t, s, events, "native", "Make it bigger", nil, step{text: "Done."})
	if got := prompt(sent[0]); !strings.Contains(got, mockupNote+zorpPage) {
		t.Errorf("the goal is about another mock-up than the one that the user opened:\n%s", got)
	}
	if again := opened(seen); len(again) > 0 {
		t.Errorf("OpenPreview sent %+v", again)
	}

	if err := os.Remove(filepath.Join(s.Workspace(), filepath.FromSlash(zorpPage))); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{zorpPage, "../zorp.html", "gone.toml", ""} {
		if page, err := s.OpenPreview(path); err == nil {
			t.Errorf("OpenPreview(%q) = %+v, want an error", path, page)
		}
	}
	if last, ok := s.LastPreview(); !ok || last.Path != otherPage {
		t.Errorf("LastPreview() = %+v, %t, want the page that is still there", last, ok)
	}
	s.Close()
	if page, err := s.OpenPreview(otherPage); err == nil {
		t.Errorf("OpenPreview() after Close = %+v", page)
	}
}

// TestPagesInTheHistoryOfAResumedSession shows that a page has no address until the user
// wants to see it.
func TestPagesInTheHistoryOfAResumedSession(t *testing.T) {
	s, events := mockupSession(t)
	writeFile(t, s, "gone.html", "<p>gone")
	goal(t, s, events, "native", "Mock it up", nil,
		writeStep(zorpPage, "<p>zorp"), previewStep(".muxon/mockups/zorp"), previewStep("gone.html"), previewStep("never.html"), step{text: "There."})
	s.Close()
	if err := os.Remove(filepath.Join(s.Workspace(), "gone.html")); err != nil {
		t.Fatal(err)
	}
	id, past, err := LoadPast(s.Workspace(), s.ID())
	if err != nil {
		t.Fatal(err)
	}
	next := NewSession(SessionOptions{Workspace: s.Workspace(), ID: id, Past: &past, Trusted: true})
	t.Cleanup(next.Close)
	snapshot, stop := next.Subscribe(func(Event) {})
	defer stop()
	file := filepath.Join(s.Workspace(), filepath.FromSlash(zorpPage))
	if got := opened(snapshot.Events); !slices.Equal(got, []PreviewOpened{{Path: zorpPage, Kind: preview.HTML, File: file}}) {
		t.Fatalf("the history has %+v, want the page that is still there, without an address", got)
	}
	page, err := next.OpenPreview(zorpPage)
	if err != nil {
		t.Fatal(err)
	}
	wantPage(t, page, zorpPage, "zorp")
}

func TestResumedSessionAfterTheProjectChanged(t *testing.T) {
	s, events := mockupSession(t)
	writeFile(t, s, "muxon.toml", "[verify]\ncommand = \"go version\"\n")
	goal(t, s, events, "native", "Mock up the zorp page", nil, writeStep("DESIGN.md", "# Zorp"), writeStep(zorpPage, "<p>zorp"), previewStep(zorpPage), step{text: "There."})
	for _, want := range []bool{true, false} {
		_, past, err := LoadPast(s.Workspace(), s.ID())
		if err != nil {
			t.Fatal(err)
		}
		next := NewSession(SessionOptions{Workspace: s.Workspace(), ID: s.ID(), Past: &past, Trusted: true})
		t.Cleanup(next.Close)
		if got := next.pages.currentMockup() != ""; got != want {
			t.Errorf("the resumed session works on the mock-up: %t, want %t", got, want)
		}
		goal(t, s, events, "native", "Build it", nil, writeStep("zorp.zz", "zorp"), step{text: "Built."})
	}
}

// TestAddressStaysOutOfLogsAndTraces checks what muxon writes for whoever looks into a
// problem. The conversation itself has the address, because the model reads it.
func TestAddressStaysOutOfLogsAndTraces(t *testing.T) {
	var logged bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logged, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(old) })
	s, events := mockupSession(t)
	seen, _ := goal(t, s, events, "native", "Mock up the zorp page", nil, writeStep(zorpPage, "<p>zorp"), previewStep(zorpPage), step{text: "There."})
	page := opened(seen)[0]
	wantPage(t, page, zorpPage, "zorp")
	s.Close()
	parts := strings.Split(strings.Trim(page.URL, "/"), "/")
	secret := parts[len(parts)-1]
	trace, err := os.ReadFile(s.TracePath())
	if err != nil {
		t.Fatal(err)
	}
	if len(secret) < 20 || strings.Contains(string(trace), secret) || strings.Contains(logged.String(), secret) {
		t.Errorf("the secret part %q is in the trace or the log:\n%s\n%s", secret, trace, logged.String())
	}
	for _, ev := range seen {
		if engine, ok := ev.(EngineEvent); ok && strings.Contains(fmt.Sprintf("%+v", engine), secret) {
			t.Errorf("an engine event has the secret part: %+v", engine)
		}
	}
}

func TestTwoSessionsDontShareAServer(t *testing.T) {
	one, oneEvents := mockupSession(t)
	other := NewSession(SessionOptions{Workspace: one.Workspace(), Trusted: true})
	t.Cleanup(other.Close)
	otherEvents := watch(t, other)
	steps := []step{writeStep(zorpPage, "<p>zorp"), previewStep(zorpPage), {text: "There."}}
	first, _ := goal(t, one, oneEvents, "native", "Mock it up", nil, steps...)
	second, _ := goal(t, other, otherEvents, "native", "Mock it up", nil, steps...)
	other.Close()
	if _, err := get(t, opened(second)[0].URL); err == nil {
		t.Error("the page of the closed session is still served")
	}
	wantPage(t, opened(first)[0], zorpPage, "zorp")
}
