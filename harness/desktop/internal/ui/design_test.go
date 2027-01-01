package ui

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/wailsapp/wails/v3/pkg/fluidui"

	"github.com/angelrdavila/muxon/harness/internal/provider"
	"github.com/angelrdavila/muxon/harness/internal/provider/scripted"
)

// designSkillText is a line that only the skill of the design file has.
const designSkillText = "# Write or update the design file"

// quickCheck is a config with a check that passes in every project.
const quickCheck = "[verify]\ncommand = \"go version\"\n"

// writes are the replies of a model that writes one file and ends.
func writes(t *testing.T, path string) []provider.Response {
	t.Helper()
	args, err := json.Marshal(map[string]string{"path": path, "content": "# Zorp\n"})
	if err != nil {
		t.Fatal(err)
	}
	return []provider.Response{
		{ToolCalls: []provider.ToolCall{{ID: "1", Name: "write", Arguments: args}}},
		{Text: "It covers the output of zorp."},
	}
}

// asked reports whether a request for the model has text in it.
func asked(req provider.Request, text string) bool {
	return slices.ContainsFunc(req.Messages, func(m provider.Message) bool { return strings.Contains(m.Content, text) })
}

func (w *testWindow) hasDesignLabel(want string) {
	w.t.Helper()
	w.wait(want+" on the button", func() bool { return w.widget("design").Text == want })
}

func TestDesignButton(t *testing.T) {
	w := open(t, Options{})
	model := scripted.New(writes(t, "DESIGN.md"))
	session := newSession(t, model)
	write(t, session.Workspace(), "muxon.toml", quickCheck)
	w.show(session)
	w.layout()
	w.hasDesignLabel("Write DESIGN.md")
	w.chat.prompt.SetValue("a draft")

	w.click("design")
	w.wait("result", w.shows("It covers the output of zorp."))
	w.hasDesignLabel("Update DESIGN.md")
	if !strings.Contains(w.text(), "Write DESIGN.md") {
		t.Errorf("the chat does not show the goal:\n%s", w.text())
	}
	if !asked(model.Requests()[0], designSkillText) {
		t.Error("the goal does not start with the skill")
	}
	if got := w.chat.prompt.Value(); got != "a draft" || w.ui.Focused() != "prompt::input" {
		t.Errorf("prompt %q, focus on %q", got, w.ui.Focused())
	}
	w.noProblems()
}

func TestDesignButtonWhileAGoalRuns(t *testing.T) {
	w := open(t, Options{})
	w.show(newSession(t, endless{scripted.New(nil)}))
	w.layout()
	if !w.enabled("design") {
		t.Fatal("the button is off before the first goal")
	}
	w.click("design")
	w.wait("goal", func() bool { return w.chat.prompt.Busy() })
	if w.enabled("design") {
		t.Error("the button is on while a goal runs")
	}
	w.click("prompt::stop")
	w.wait("end", func() bool { return !w.chat.prompt.Busy() })
	if !w.enabled("design") {
		t.Error("the button is off after the goal")
	}
	w.noProblems()
}

func TestDesignButtonWithoutAProvider(t *testing.T) {
	w := open(t, Options{})
	w.show(newSession(t, nil))
	w.layout()
	w.click("design")
	w.wait("error", func() bool { return len(w.problems()) == 1 })
	if got := w.problems()[0]; !strings.Contains(got, "Write DESIGN.md") || !w.enabled("design") {
		t.Errorf("error %q, button on %t", got, w.enabled("design"))
	}
}

func TestDesignButtonAsksForTrust(t *testing.T) {
	const question = "Trust this workspace?"
	folder := t.TempDir()
	write(t, folder, "muxon.toml", quickCheck+"[design]\nfile = \"docs/look.md\"\n")
	w := openProjects(t, Options{Folder: folder})
	w.wait("question", w.shows(question))
	w.click("ask-0")
	w.hasDesignLabel("Write DESIGN.md")
	model := scripted.New(writes(t, "docs/look.md"))
	conn := w.chat.session.Connection()
	conn.Provider = model
	w.chat.session.SetConnection(conn)

	w.click("design")
	w.wait("question again", w.shows(question))
	if len(model.Requests()) > 0 {
		t.Fatal("a goal started in a project that is not trusted")
	}
	w.click("ask-1")
	w.wait("result", w.shows("It covers the output of zorp."))
	if !strings.Contains(w.text(), "Write docs/look.md") {
		t.Errorf("the goal does not name the file of the project:\n%s", w.text())
	}
	w.hasDesignLabel("Update docs/look.md")
	w.noProblems()
}

func TestDesignLabelFollowsTheProject(t *testing.T) {
	w := open(t, Options{})
	session := newSession(t, nil)
	w.show(session)
	w.layout()
	w.hasDesignLabel("Write DESIGN.md")
	write(t, session.Workspace(), "DESIGN.md", "# Zorp\n")
	w.focused()
	w.hasDesignLabel("Update DESIGN.md")
}

// TestPromptControlsFit lays the window out with letters of about their real width.
func TestPromptControlsFit(t *testing.T) {
	w := openChat(t, serveAll(t), nil)
	w.ui.MeasureWidget = func(widget *fluidui.Widget) (width, height float64) {
		switch widget.Kind {
		case fluidui.SwitchKind:
			return 32, 18
		case fluidui.ButtonKind:
			return float64(len(widget.Text))*8 + 48, 32
		default:
			return float64(len(widget.Text)) * 8, 20
		}
	}
	for _, label := range []string{"Write DESIGN.md", "Update docs/interface/look-and-feel/DESIGN.md"} {
		w.chat.design.label.Set(label)
		for _, width := range []float64{1280, 900, minWindow} {
			w.resize(width)
			box, _ := w.ui.Bounds("prompt")
			var placed []fluidui.Rect
			for _, id := range []string{"model", "design", "auto", "prompt::submit"} {
				at, ok := w.ui.Bounds(id)
				if !ok || at.W < 30 || at.X < box.X || at.X+at.W > box.X+box.W || at.Y < box.Y || at.Y+at.H > box.Y+box.H {
					t.Errorf("%q in a window of %v: %s is at %+v, outside of the prompt at %+v", label, width, id, at, box)
				}
				for _, other := range placed {
					if at.X < other.X+other.W && other.X < at.X+at.W && at.Y < other.Y+other.H && other.Y < at.Y+at.H {
						t.Errorf("%q in a window of %v: %s at %+v covers what is at %+v", label, width, id, at, other)
					}
				}
				placed = append(placed, at)
			}
		}
	}
}
