package ui

import (
	"strings"
	"testing"

	"github.com/wailsapp/wails/v3/pkg/fluidui"

	"github.com/angelrdavila/muxon/harness/internal/provider"
)

func TestCopyFromATable(t *testing.T) {
	w := open(t, Options{})
	session, _ := askingSession(t, provider.Response{Text: "Look:\n\n| Input | Got |\n|---|---|\n| one | zorp |\n"})
	w.show(session)
	w.layout()
	w.submit("show a table")
	w.wait("table", func() bool { return !w.chat.session.Running() && len(w.chat.views) == 1 && !w.chat.prompt.Busy() })
	table := ""
	for id, view := range w.chat.views {
		view.SelectAll()
		for _, node := range w.ui.AccessibilityTree() {
			if strings.HasPrefix(node.WidgetID, id+"::table:") {
				table = node.WidgetID
				break
			}
		}
	}
	if table == "" || w.ui.Focus(table) != nil {
		t.Fatalf("no table to focus: %q", table)
	}
	for name, mods := range map[string]fluidui.Modifiers{"Ctrl": {Control: true}, "Cmd": {Meta: true}} {
		w.clipboard.text = ""
		if !w.key(fluidui.KeyC, mods) || !strings.Contains(w.clipboard.text, "zorp") {
			t.Errorf("%s+C copied %q", name, w.clipboard.text)
		}
	}
	w.clipboard.text = ""
	if w.key(fluidui.KeyC, fluidui.Modifiers{}) || w.clipboard.text != "" {
		t.Errorf("C alone copied %q", w.clipboard.text)
	}
}
