package tui

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/angelrdavila/muxon/harness/internal/app"
	"github.com/angelrdavila/muxon/harness/internal/clipboard"
	"github.com/angelrdavila/muxon/harness/internal/config"
	"github.com/angelrdavila/muxon/harness/internal/provider"
	"github.com/angelrdavila/muxon/harness/internal/provider/scripted"
)

// withClipboard is a session whose clipboard has text and content, which can change.
func withClipboard(t *testing.T) (m Model, text *string, content *clipboard.Content) {
	t.Helper()
	t.Setenv("MUXON_HOME", t.TempDir())
	text, content = new(string), &clipboard.Content{Image: picture(t)}
	old := readClipboard
	t.Cleanup(func() { readClipboard = old })
	readClipboard = func() (string, error) {
		if *text == "" {
			return "zorp", errors.New("no text")
		}
		return *text, nil
	}
	manifest, err := config.LoadEmbeddedManifest()
	if err != nil {
		t.Fatal(err)
	}
	m = NewModel(Options{
		Workspace: t.TempDir(), Permission: "edit", Trusted: true,
		Connection: app.Connection{Model: "m0", Provider: scripted.New([]provider.Response{{Text: "Seen."}}), Manifest: manifest},
		Clipboard:  func(context.Context) (clipboard.Content, error) { return *content, nil },
	})
	t.Cleanup(m.session.Close)
	updated, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	return updated.(Model), text, content
}

func picture(t *testing.T) []byte {
	t.Helper()
	var out bytes.Buffer
	if err := png.Encode(&out, image.NewGray(image.Rect(0, 0, 80, 60))); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

// pasteWith sends a key and the message that it leads to.
func pasteWith(t *testing.T, m Model, key tea.KeyMsg) Model {
	t.Helper()
	updated, cmd := m.Update(key)
	if cmd == nil {
		t.Fatalf("%s does nothing", key)
	}
	updated, _ = updated.Update(cmd())
	return updated.(Model)
}

func TestPasteKeys(t *testing.T) {
	ctrlV, altV := tea.KeyMsg{Type: tea.KeyCtrlV}, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("v"), Alt: true}
	m, text, content := withClipboard(t)
	for _, key := range []tea.KeyMsg{ctrlV, altV, {Type: tea.KeyRunes, Paste: true}} {
		m = pasteWith(t, m, key)
	}
	if names := strings.Join(m.attachedNames(), ", "); names != "Pasted picture 1, Pasted picture 2, Pasted picture 3" {
		t.Errorf("attached %s", names)
	}
	if view := m.View(); !strings.Contains(view, "Pasted picture 1 · 80 × 60 pixels · goes with your next goal") || !strings.Contains(view, "3 pictures go with your next goal") {
		t.Errorf("the pictures are not shown:\n%s", view)
	}

	*text = "make it blue"
	m = pasteWith(t, m, ctrlV)
	if m.input.Value() != "make it blue" || len(m.attached) != 3 {
		t.Errorf("text next to a picture gives %q and %d pictures", m.input.Value(), len(m.attached))
	}
	m = pasteWith(t, m, altV)
	if len(m.attached) != 4 {
		t.Errorf("alt+v did not take the picture next to a text")
	}
	*text, *content = "", clipboard.Content{}
	m = pasteWith(t, m, ctrlV)
	if text := m.transcriptText(); !strings.HasSuffix(text, "[error] there is no picture on the clipboard") {
		t.Errorf("an empty clipboard gives:\n%s", text)
	}
	typed, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("!"), Paste: true})
	if got := typed.(Model); got.input.Value() != "make it blue!" || got.pasting != 0 {
		t.Errorf("text that the terminal pastes gives %q", got.input.Value())
	}
}

func TestPasteCommand(t *testing.T) {
	m, _, content := withClipboard(t)
	paste := func(m Model) Model {
		t.Helper()
		next, cmd := enter(t, m, "/paste")
		updated, _ := next.Update(cmd())
		return updated.(Model)
	}
	last := func(m Model) string { return m.transcript[len(m.transcript)-1].line }

	m, _ = enter(t, m, "/paste drop")
	if last(m) != "no pictures wait for your next goal" {
		t.Errorf("says %q", last(m))
	}
	m = paste(paste(paste(m)))
	m, _ = enter(t, m, "/paste drop Pasted picture 2")
	if names := m.attachedNames(); !slices.Equal(names, []string{"Pasted picture 1", "Pasted picture 3"}) || last(m) != "[harness] dropped Pasted picture 2" {
		t.Errorf("attached %q, says %q", names, last(m))
	}
	m, _ = enter(t, m, "/paste drop zorp")
	if last(m) != "no picture named zorp\nPasted picture 1\nPasted picture 3" {
		t.Errorf("says %q", last(m))
	}
	m, _ = enter(t, m, "/paste zorp")
	if !strings.HasPrefix(last(m), "usage: ") || len(m.attached) != 2 {
		t.Errorf("says %q", last(m))
	}
	m, _ = enter(t, m, "/paste drop")
	if len(m.attached) != 0 || last(m) != "[harness] dropped Pasted picture 1, Pasted picture 3" {
		t.Errorf("says %q", last(m))
	}
	m = paste(m)
	m, _ = enter(t, m, "/clear")
	if len(m.attached) != 0 {
		t.Error("a new chat still has the pictures")
	}

	file := filepath.Join(t.TempDir(), "board.png")
	if err := os.WriteFile(file, picture(t), 0o600); err != nil {
		t.Fatal(err)
	}
	*content = clipboard.Content{Files: slices.Repeat([]string{file}, app.MaxPictures-1)}
	m = paste(paste(m))
	if len(m.attached) != app.MaxPictures || last(m) != "[error] at most 8 pictures go with a goal" {
		t.Errorf("%d pictures, says %q", len(m.attached), last(m))
	}
}

func TestSendPastedPictures(t *testing.T) {
	m, _, _ := withClipboard(t)
	next, read := enter(t, m, "/paste")
	early, _ := enter(t, next, "too early")
	if early.input.Value() != "too early" || !strings.Contains(early.transcriptText(), "still reads the clipboard") || early.events != nil {
		t.Errorf("sending while reading the clipboard gives:\n%s", early.transcriptText())
	}
	updated, _ := next.Update(read())
	m = updated.(Model)

	m.session.SetConnection(app.Connection{})
	m, _ = enter(t, m, "no provider")
	if len(m.attached) != 1 {
		t.Error("a goal that was not sent lost its picture")
	}
	manifest, err := config.LoadEmbeddedManifest()
	if err != nil {
		t.Fatal(err)
	}
	m.session.SetConnection(app.Connection{Model: "m0", Provider: scripted.New([]provider.Response{{Text: "Seen."}}), Manifest: manifest})
	m, cmd := enter(t, m, "make it like this")
	if len(m.attached) != 0 {
		t.Error("the picture also waits for the goal after this one")
	}
	for cmd != nil && m.events != nil {
		updated, cmd = m.Update(cmd())
		m = updated.(Model)
	}
	if text := m.transcriptText(); !strings.Contains(text, "[harness] with the picture Pasted picture 1 · 80 × 60 pixels") {
		t.Errorf("the goal has no picture:\n%s", text)
	}
	if history := m.session.History(); len(history) == 0 || len(history[0].Images) != 1 {
		t.Errorf("the model got %+v", history)
	}
}
