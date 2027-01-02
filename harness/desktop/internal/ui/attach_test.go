package ui

import (
	"image"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/angelrdavila/muxon/harness/internal/app"
	"github.com/angelrdavila/muxon/harness/internal/observability"
	"github.com/angelrdavila/muxon/harness/internal/provider"
	"github.com/angelrdavila/muxon/harness/internal/provider/scripted"
	"github.com/angelrdavila/muxon/harness/internal/testutil"
)

func savePNG(t *testing.T, name string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(file, image.NewGray(image.Rect(0, 0, 80, 60))); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	return path
}

// takes waits for what the window makes of dropped files.
func (w *testWindow) takes(files ...string) error {
	done := make(chan error)
	go func() { done <- w.take(files) }()
	return <-done
}

func (w *testWindow) drop(files ...string) {
	w.t.Helper()
	if err := w.takes(files...); err != nil {
		w.t.Fatal(err)
	}
	w.layout()
	w.wait("end of reading", func() bool { return w.chat == nil || w.chat.attachments.reading == 0 })
}

func TestDropPicturesOnTheWindow(t *testing.T) {
	opened := testutil.FakeOpener(t, "")
	w := open(t, Options{})
	board, second, picked := savePNG(t, "board.png"), savePNG(t, "second.png"), savePNG(t, "picked.png")
	w.drop(board)
	if problems := strings.Join(w.problems(), "\n"); !strings.Contains(problems, "open a project first") {
		t.Errorf("without a project the window says %q", problems)
	}

	w.show(newSession(t, scripted.New([]provider.Response{{Text: "Seen."}})))
	w.layout()
	w.settings.show()
	w.drop(board, second)
	if w.settings.open.Get() {
		t.Error("the settings still cover the prompt")
	}
	w.pickFiles = func() ([]string, error) { return []string{picked}, nil }
	w.click("attach")
	w.clickNamed("Add pictures")
	w.wait("picked picture", w.shows("picked.png"))
	if text := w.text(); !strings.Contains(text, "board.png") || !strings.Contains(text, "80 × 60 pixels") {
		t.Errorf("the dropped pictures are not shown:\n%s", text)
	}
	w.click("attachment-2::action:1")
	if strings.Contains(w.text(), "second.png") {
		t.Errorf("a removed picture is still shown:\n%s", w.text())
	}

	w.chat.send("make it like this")
	w.wait("end of the goal", func() bool { return !w.chat.session.Running() })
	w.wait("pictures of the goal", w.shows("Open the picture board.png · 80 × 60 pixels"))
	if left := w.chat.attachments; len(left.items) != 0 || left.any.Get() || strings.Contains(w.text(), "Remove") {
		t.Errorf("after sending, %d pictures wait for the next goal", len(left.items))
	}
	history := w.chat.session.History()
	if len(history) == 0 || len(history[0].Images) != 2 || history[0].Images[1].Name != "picked.png" {
		t.Fatalf("the goal has %+v", history)
	}
	goal := w.chat.chat.Rows()[0].ID
	w.click(goal + "-picture-0")
	w.wait("picture", func() bool {
		return opened() == filepath.Join(w.chat.session.Workspace(), filepath.FromSlash(history[0].Images[0].Path))
	})
}

func TestDropWhatIsNoPicture(t *testing.T) {
	w := open(t, Options{})
	w.show(newSession(t, nil))
	w.layout()
	notes := filepath.Join(t.TempDir(), "notes.zorp")
	if err := os.WriteFile(notes, []byte("hello"), 0o600); err != nil {
		t.Fatal(err)
	}
	good := savePNG(t, "good.png")
	w.drop(notes, good)
	if problems := strings.Join(w.problems(), "\n"); !strings.Contains(problems, "notes.zorp: muxon can't read it as a picture") || len(w.chat.attachments.items) != 1 {
		t.Errorf("the window says %q and has %d pictures", problems, len(w.chat.attachments.items))
	}
	if err := w.takes(good, t.TempDir()); err == nil {
		t.Error("a picture and a folder were accepted together")
	}
	w.drop(slices.Repeat([]string{good}, app.MaxPictures)...)
	if problems := strings.Join(w.problems(), "\n"); !strings.Contains(problems, "at most 8 pictures") || len(w.chat.attachments.items) != app.MaxPictures {
		t.Errorf("the window says %q and has %d pictures", problems, len(w.chat.attachments.items))
	}
	w.chat.send("no provider")
	if len(w.chat.attachments.items) != app.MaxPictures || w.chat.prompt.Value() != "no provider" {
		t.Errorf("a goal that was not sent lost its pictures or text: %d, %q", len(w.chat.attachments.items), w.chat.prompt.Value())
	}
	w.chat.attachments.reading++
	w.chat.send("too early")
	w.layout()
	if problems := strings.Join(w.problems(), "\n"); !strings.Contains(problems, "not ready yet") || w.chat.prompt.Value() != "too early" {
		t.Errorf("the window says %q", problems)
	}
	w.chat.attachments.reading--
	w.feed(app.GoalStarted{Text: "x"}, app.GoalPictures{Problems: []string{"a.heic: zorp"}}, app.EngineEvent{Event: observability.VisionOffEvent("zorp")})
	if text := w.text(); !strings.Contains(text, "Picture left out: a.heic: zorp") || !strings.Contains(text, app.PicturesUnseen) {
		t.Errorf("the chat does not say what went wrong:\n%s", text)
	}
}
