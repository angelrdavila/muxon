package ui

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/wailsapp/wails/v3/pkg/fluidui"

	"github.com/PLACEHOLDER/muxon/harness/internal/checkpoint"
	"github.com/PLACEHOLDER/muxon/harness/internal/provider/scripted"
)

func TestChangesAndUndo(t *testing.T) {
	w := open(t, Options{})
	session, _ := askingSession(t, scripted.FixtureFix()...)
	w.show(session)
	w.layout()
	w.submit("Fix the failing test")
	w.wait("changes", func() bool { return !w.chat.session.Running() && len(w.chat.changes.found.Files) > 0 })
	w.turnTo("changes")
	w.wait("difference", func() bool { return w.chat.changes.diff.ChangeCount() == 1 })
	text := w.text()
	for _, want := range []string{"1 file changed  +1 −1", "sum.go, +1 −1"} {
		if !strings.Contains(text, want) {
			t.Errorf("the changes do not show %q:\n%s", want, text)
		}
	}
	shown := ""
	w.showFile = func(file string) error { shown = file; return nil }
	w.click("changes-reveal")
	w.click("changes-next")
	w.wait("file manager", func() bool { return shown != "" })
	if want := filepath.Join(session.Workspace(), "sum.go"); shown != want {
		t.Errorf("showed %s, want %s", shown, want)
	}

	w.click("changes-undo")
	w.wait("undo", w.shows("Nothing changed since this session started"))
	raw, err := os.ReadFile(filepath.Join(session.Workspace(), "sum.go"))
	if err != nil || !strings.Contains(string(raw), "a - b") {
		t.Errorf("after undo: %s, %v", raw, err)
	}
	if text := w.text(); !strings.Contains(text, "Undid changes to sum.go") || w.chat.changes.diff.ChangeCount() != 0 {
		t.Errorf("after undo:\n%s", text)
	}
	w.click("changes-undo")
	w.wait("second undo", w.shows("Nothing to undo"))
	w.turnTo("chat")
	if text := w.text(); !strings.Contains(text, "Undid changes to sum.go") {
		t.Errorf("the chat does not tell about the undo:\n%s", text)
	}
	if len(w.problems()) > 0 {
		t.Errorf("errors: %v", w.problems())
	}
}

func (w *testWindow) turnTo(tab string) {
	w.t.Helper()
	if err := w.ui.SetTabsValue("tabs", tab); err != nil {
		w.t.Fatal(err)
	}
	w.chat.turnTo(tab)
	w.layout()
}

func TestUndoWhileAGoalRuns(t *testing.T) {
	w := open(t, Options{})
	w.show(newSession(t, endless{scripted.New(nil)}))
	w.layout()
	w.submit("think forever")
	w.wait("goal", func() bool { return w.chat.session.Running() })
	w.turnTo("changes")
	w.click("changes-undo")
	w.wait("refusal", w.shows("Stop the goal before you undo"))
}

func TestParsePatch(t *testing.T) {
	t.Parallel()
	got := parsePatch("diff --git a/x b/x\nindex 1..2 100644\n--- a/x\n+++ b/x\n" +
		"@@ -9,3 +9,4 @@ func before()\n nine\r\n-ten\n+TEN\n+more\n eleven\n" +
		"@@ -40 +41 @@\n--- a dash line\n\\ No newline at end of file\n+++ plus\n\\ No newline at end of file\n")
	want := []fluidui.DiffLine{
		{Text: gapText},
		{Text: "nine\r\n", Before: 9, After: 9}, {Kind: fluidui.DiffDelete, Text: "ten\n", Before: 10},
		{Kind: fluidui.DiffInsert, Text: "TEN\n", After: 10}, {Kind: fluidui.DiffInsert, Text: "more\n", After: 11},
		{Text: "eleven\n", Before: 11, After: 12},
		{Text: gapText},
		{Kind: fluidui.DiffDelete, Text: "-- a dash line\n", Before: 40}, {Kind: fluidui.DiffInsert, Text: "++ plus\n", After: 41},
	}
	if len(got.Lines) != len(want) || got.Insertions != 3 || got.Deletions != 2 {
		t.Fatalf("%d lines, +%d -%d: %+v", len(got.Lines), got.Insertions, got.Deletions, got.Lines)
	}
	for i := range want {
		if got.Lines[i] != want[i] {
			t.Errorf("line %d = %+v, want %+v", i, got.Lines[i], want[i])
		}
	}
	if got := parsePatch("@@ -0,0 +1,2 @@\n+a\n+b\n"); len(got.Lines) != 2 || got.Lines[0].After != 1 {
		t.Errorf("new file: %+v", got.Lines)
	}
	if got := parsePatch(""); len(got.Lines) != 0 {
		t.Errorf("no patch: %+v", got.Lines)
	}
}

func TestPatchNotice(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		kind  checkpoint.ChangeKind
		patch string
		err   error
		want  string
	}{
		{checkpoint.Modified, "@@", nil, ""},
		{checkpoint.Modified, "", checkpoint.ErrBinary, "not text"},
		{checkpoint.Modified, "", checkpoint.ErrTooLarge, "too large"},
		{checkpoint.Modified, "", errors.New("zorp"), "zorp"},
		{checkpoint.Renamed, "", nil, "Only the name"},
		{checkpoint.Modified, "", nil, "Only the permissions"},
		{checkpoint.Added, "", nil, "empty"},
	} {
		got := patchNotice(checkpoint.Change{Kind: tt.kind}, tt.patch, tt.err)
		if !strings.Contains(got, tt.want) || (got == "") != (tt.want == "") {
			t.Errorf("patchNotice(%s, %q, %v) = %q, want %q", tt.kind, tt.patch, tt.err, got, tt.want)
		}
	}
}
