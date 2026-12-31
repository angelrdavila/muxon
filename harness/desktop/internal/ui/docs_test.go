package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/wailsapp/wails/v3/pkg/fluidui"

	"github.com/PLACEHOLDER/muxon/harness/internal/provider"
)

const zorpDoc = "docs/zorp.md"

// document returns a window in which the model showed a Markdown file with that text.
func document(t *testing.T, text string) (*testWindow, *systemView) {
	t.Helper()
	w, system := openSketching(t,
		calling(t, "preview", map[string]string{"path": zorpDoc}),
		provider.Response{Text: "There it is."})
	write(t, w.chat.session.Workspace(), zorpDoc, text)
	w.submit("Show me the notes")
	w.ends(1)
	return w, system
}

// reads waits until the document on the screen has a text.
func (w *testWindow) reads(want string) {
	w.t.Helper()
	w.wait("text "+want, func() bool { v := w.docs(); return v.hasText.Get() && strings.Contains(v.text.Text(), want) })
}

func TestMarkdownIsDrawnWithoutAWebView(t *testing.T) {
	w, system := document(t, "# Zorp notes\n\nAll about quux.")
	w.reads("All about quux.")
	system.draw()
	if w.turnedTo() != "Docs" || system.made != 0 || !strings.Contains(w.text(), "Zorp notes") {
		t.Errorf("the panel is at %s with %d web views:\n%s", w.turnedTo(), system.made, w.text())
	}
	var opened string
	w.openURL = func(address string) error { opened = address; return nil }
	w.click("docs-outside")
	if page, _ := w.chat.session.LastPreview(); opened == "" || opened != page.URL {
		t.Errorf("opened %q outside", opened)
	}
	w.noProblems()
}

func TestMarkdownFollowsItsFile(t *testing.T) {
	w, _ := document(t, "# First\n\n"+strings.Repeat("A line of the document.\n\n", 200))
	w.reads("# First")
	if err := w.ui.ScrollTo(w.docs().textID, 0, 300); err != nil {
		t.Fatal(err)
	}
	w.layout()
	write(t, w.chat.session.Workspace(), zorpDoc, "# Second\n\n"+strings.Repeat("Another line of the document.\n\n", 200))
	w.reads("# Second")
	w.layout()
	if at := w.docs().text.Root().ScrollY; at != 300 {
		t.Errorf("a change scrolls from 300 to %v", at)
	}

	file := filepath.Join(w.chat.session.Workspace(), filepath.FromSlash(zorpDoc))
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	w.wait("message", func() bool { return strings.Contains(w.docs().notice.text.Get(), "This file is gone.") })
	write(t, w.chat.session.Workspace(), zorpDoc, "# Third")
	w.reads("# Third")
	if w.docs().notice.shown.Get() {
		t.Error("the message stays after the file came back")
	}

	w.turnToTab("Changes")
	write(t, w.chat.session.Workspace(), zorpDoc, "# Fourth and last")
	w.turnToTab("Docs")
	w.reads("# Fourth")
	w.noProblems()
}

func TestMarkdownNextToAMockup(t *testing.T) {
	w, system := openSketching(t, append([]provider.Response{
		calling(t, "write", map[string]string{"path": zorpDoc, "content": "# Zorp notes"}),
		calling(t, "preview", map[string]string{"path": zorpDoc}),
	}, mocksUp(t, zorpPage)...)...)
	if err := w.chat.session.Send("Write notes and a mock-up"); err != nil {
		t.Fatal(err)
	}
	system.showsFile(zorpPage)
	w.click("docs-back")
	w.reads("Zorp notes")
	system.until("end of the page", func() bool { return system.page == "" })
	w.click("docs-next")
	system.showsFile(zorpPage)
	if w.docs().hasText.Get() {
		t.Error("the document is still on the screen")
	}
	w.noProblems()
}

func TestDocumentThatCannotBeShown(t *testing.T) {
	for want, text := range map[string]string{
		"This file is empty.":    " \n",
		"larger than 1 MB":       strings.Repeat("zorp quux\n", maxDoc/9),
		"This file is not text.": "zorp\x00quux",
	} {
		t.Run(want, func(t *testing.T) {
			w, _ := document(t, text)
			w.wait("message", w.docs().notice.shown.Get)
			if got := w.docs().notice.text.Get(); !strings.Contains(got, want) {
				t.Errorf("the tab says %q", got)
			}
			w.noProblems()
		})
	}
}

func TestLinksOfADocument(t *testing.T) {
	w, system := document(t, "# Zorp")
	root := w.chat.session.Workspace()
	write(t, root, "docs/more/rest.md", "# The rest")
	write(t, root, "page.html", "<p>page.html")
	write(t, root, "main.zz", "zorp")
	w.reads("# Zorp")
	var opened string
	w.openURL = func(address string) error { opened = address; return nil }

	w.docs().follows("https://example.com/a")
	if opened != "https://example.com/a" {
		t.Errorf("a web link opened %q", opened)
	}
	for link, want := range map[string]string{"#zorp": "can't jump", "../../out.zz": "out of the project"} {
		w.docs().follows(link)
		if got := w.docs().notice.text.Get(); !strings.Contains(got, want) {
			t.Errorf("%s: the tab says %q", link, got)
		}
	}
	w.docs().follows("more/rest.md#part")
	w.reads("# The rest")
	w.docs().follows("../../page.html")
	system.showsFile("page.html")
	w.click("docs-back")
	w.reads("# The rest")
	w.click("docs-back")
	w.reads("# Zorp")
	w.docs().follows("../main.zz")
	w.wait("file", func() bool { return w.turnedTo() == "Files" && strings.Contains(w.text(), "main.zz") })
	w.noProblems()
}

func TestTabsWithAndWithoutTheirNames(t *testing.T) {
	w := open(t, Options{})
	w.click("panel-toggle")
	expect := func(all bool, open string) {
		t.Helper()
		w.layout()
		w.layout()
		read := map[string]string{}
		for _, node := range w.ui.AccessibilityTree() {
			read[node.WidgetID] = node.Name
		}
		for _, tab := range w.panel.tabs {
			name, _ := tab.label()
			id := "panel-tabs::tab:" + name
			text, tooltip := name, ""
			if !all && name != open {
				text, tooltip = "", name
			}
			if trigger := w.widget(id); trigger.Text != text || trigger.Tooltip != tooltip || read[id] != name {
				t.Errorf("%s shows %q with the tooltip %q, and is called %q", id, trigger.Text, trigger.Tooltip, read[id])
			}
		}
	}
	expect(false, "Changes")
	w.resize(sidebarWidth + minChat + divider + minPanel)
	expect(false, "Changes")
	if err := w.ui.SetTabsValue("panel-tabs", "Files"); err != nil {
		t.Fatal(err)
	}
	expect(false, "Files")
	w.panel.width = minNames
	w.resize(1280)
	expect(true, "")
	w.noProblems()
}

func TestNamesOfTheTabsFit(t *testing.T) {
	r, err := fluidui.NewRenderer(1, 1, 1, fluidui.Theme{})
	if err != nil {
		t.Skip("this system can't measure text:", err)
	}
	const besidePanel, aroundRow, aroundName, icon = 24, 6, 18, 16 + 6
	icons, names, longest := float64(besidePanel+aroundRow), 0.0, 0.0
	for _, tab := range NewWindow(Options{}).panel.tabs {
		name, _ := tab.label()
		width, _ := r.Measure(name, 14, 500)
		icons += aroundName + icon
		names += width
		longest = max(longest, width)
	}
	if need := icons + names; need > minNames {
		t.Errorf("the names of the tabs need %.0f, but are shown from %d", need, minNames)
	}
	if need := icons + longest; need > minPanel {
		t.Errorf("the tabs need %.0f with one name, but the panel can have %d", need, minPanel)
	}
}
