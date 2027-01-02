package ui

import (
	"context"
	"errors"
	"os"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/wailsapp/wails/v3/pkg/fluidui"

	"github.com/angelrdavila/muxon/harness/internal/app"
	"github.com/angelrdavila/muxon/harness/internal/clipboard"
	"github.com/angelrdavila/muxon/harness/internal/testutil"
)

// slowClipboard answers after the frame that asks, as on Linux.
type slowClipboard struct{ *memoryClipboard }

func (c slowClipboard) ReadTextAsync(done func(string, error)) {
	go func() {
		if c.text == "" {
			done("", errors.New("no text"))
			return
		}
		done(c.text, nil)
	}()
}

// withClipboard is a window with a session whose clipboard has content, and with the
// keyboard in the prompt. reads counts how often the system was asked for pictures.
func withClipboard(t *testing.T) (w *testWindow, content *clipboard.Content, reads *atomic.Int32) {
	t.Helper()
	data, err := os.ReadFile(savePNG(t, "a.png"))
	if err != nil {
		t.Fatal(err)
	}
	content, reads = &clipboard.Content{Image: data}, new(atomic.Int32)
	w = open(t, Options{})
	w.show(app.NewSession(app.SessionOptions{
		Workspace: testutil.CopyFixture(t, "go-failing-test"), Version: "test", Trusted: true,
		Clipboard: func(context.Context) (clipboard.Content, error) {
			reads.Add(1)
			return *content, nil
		},
	}))
	w.layout()
	if err := w.chat.prompt.Focus(); err != nil {
		t.Fatal(err)
	}
	w.layout()
	return w, content, reads
}

func (w *testWindow) paste(mods fluidui.Modifiers) {
	w.t.Helper()
	w.pressKey(fluidui.KeyV, mods)
	w.layout()
	w.wait("end of the paste", func() bool { return w.chat.attachments.reading == 0 })
}

func TestPasteInThePrompt(t *testing.T) {
	control, meta := fluidui.Modifiers{Control: true}, fluidui.Modifiers{Meta: true}
	for _, slow := range []bool{false, true} {
		w, content, reads := withClipboard(t)
		if slow {
			w.ui.Clipboard = slowClipboard{w.clipboard}
		}
		count := func(n int) func() bool { return func() bool { return len(w.chat.attachments.items) == n } }
		w.paste(control)
		w.wait("first picture", count(1))
		w.paste(meta)
		w.wait("second picture", count(2))
		for id, want := range map[string]string{
			"attachment-1::name": "Pasted picture 1", "attachment-2::name": "Pasted picture 2", "attachment-2::description": "80 × 60 pixels",
		} {
			if got := w.widget(id); got.Text != want || got.Hidden || got.Bounds.W == 0 {
				t.Errorf("%s shows %q, want %q", id, got.Text, want)
			}
		}

		before := reads.Load()
		w.clipboard.text = "make it\nblue"
		w.paste(control)
		w.wait("text", func() bool { return w.chat.prompt.Value() == "make it\nblue" })
		if reads.Load() != before || len(w.chat.attachments.items) != 2 {
			t.Error("text next to a picture was not pasted as only text")
		}

		w.clipboard.text = "zorp.png"
		w.paste(control)
		w.wait("name", func() bool { return w.chat.prompt.Value() == "make it\nbluezorp.png" })
		*content = clipboard.Content{Files: slices.Repeat([]string{savePNG(t, "zorp.png")}, app.MaxPictures)}
		w.paste(control)
		w.wait("files", count(app.MaxPictures))
		w.wait("problem", func() bool { return len(w.problems()) > 0 })
		if problems := w.problems(); len(problems) != 1 || !strings.Contains(problems[0], "at most 8 pictures") || w.chat.prompt.Value() != "make it\nbluezorp.png" {
			t.Errorf("the window says %q, and the prompt has %q", problems, w.chat.prompt.Value())
		}
		w.clipboard.text, *content = "", clipboard.Content{}
		w.paste(control)
		w.wait("problem", func() bool { return strings.Contains(strings.Join(w.problems(), "\n"), "no picture on the clipboard") })
	}
}

func TestPasteElsewhere(t *testing.T) {
	w, _, reads := withClipboard(t)
	w.clipboard.text = "x"
	w.paste(fluidui.Modifiers{Control: true, Alt: true})
	if err := w.ui.Focus("attach"); err != nil {
		t.Fatal(err)
	}
	w.clipboard.text = ""
	w.paste(fluidui.Modifiers{Control: true})
	if reads.Load() != 0 || len(w.chat.attachments.items) != 0 || w.chat.prompt.Value() != "" {
		t.Errorf("pasting outside of the prompt read the clipboard %d times", reads.Load())
	}
}
