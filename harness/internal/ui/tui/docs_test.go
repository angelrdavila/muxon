package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/angelrdavila/muxon/harness/internal/app"
)

func TestDocsCommand(t *testing.T) {
	addresses := browser(t, nil)
	var programs []string
	old := openProgram
	openProgram = func(file string) error { programs = append(programs, filepath.Base(file)); return nil }
	t.Cleanup(func() { openProgram = old })
	opt := mockupOptions(t)
	m := NewModel(opt)
	t.Cleanup(m.session.Close)
	run := func(line string) string {
		t.Helper()
		next, cmd := m.submit(line)
		next, _ = next.(Model).Update(cmd())
		m = next.(Model)
		return m.transcriptText()
	}
	if text := run("/docs"); !strings.Contains(text, "no documents yet") {
		t.Errorf("without documents:\n%s", text)
	}
	for name, content := range map[string]string{"plan.md": "# Plan", "zorp.quux": "\x00\x01"} {
		if err := os.WriteFile(filepath.Join(opt.Workspace, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		d, err := app.AddDocument(t.Context(), opt.Workspace, name)
		if err != nil {
			t.Fatal(err)
		}
		if name == "plan.md" {
			if err := app.MoveDocument(t.Context(), d.ID, "Plans"); err != nil {
				t.Fatal(err)
			}
		}
	}
	if text := run("/docs"); !strings.Contains(text, "Plans/\n  1  plan.md · Markdown · plan.md") || !strings.Contains(text, "  2  zorp.quux · File") {
		t.Errorf("the list:\n%s", text)
	}
	if text := run("/docs 1"); !strings.Contains(text, "opened plan.md in your browser") || !strings.HasPrefix(<-addresses, "http://127.0.0.1:") {
		t.Errorf("opened by its number:\n%s", text)
	}
	if text := run("/documents ZORP"); !strings.Contains(text, "opened zorp.quux in its own program") || len(programs) != 1 || len(addresses) > 0 {
		t.Errorf("opened by its name, in %q:\n%s", programs, text)
	}
	if text := run("/docs nothing"); !strings.Contains(text, `[error] could not open the document: no document has the name "nothing"`) {
		t.Errorf("a document that is not there:\n%s", text)
	}
}
