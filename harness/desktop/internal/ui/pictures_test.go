package ui

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/angelrdavila/muxon/harness/internal/app"
	"github.com/angelrdavila/muxon/harness/internal/director"
	"github.com/angelrdavila/muxon/harness/internal/observability"
	"github.com/angelrdavila/muxon/harness/internal/provider"
	"github.com/angelrdavila/muxon/harness/internal/session"
	"github.com/angelrdavila/muxon/harness/internal/testutil"
)

func TestOpenAPictureOfTheChat(t *testing.T) {
	opened := testutil.FakeOpener(t, "")
	w := open(t, Options{})
	s := newSession(t, nil)
	w.show(s)
	w.layout()
	name, err := session.SavePicture(s.Workspace(), s.ID(), []byte("x"))
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(s.Workspace(), filepath.FromSlash(name))
	act := director.ToolActivity{ID: "1", Name: "browser", Args: json.RawMessage(`{"action":"screenshot"}`)}
	button := func() bool { return strings.Contains(w.text(), "Open the picture") }

	w.feed(app.GoalStarted{Text: "look"}, app.ToolActivity{ToolActivity: act})
	if text := w.text(); button() || !strings.Contains(text, "Take a picture of the page") {
		t.Errorf("while the call runs:\n%s", text)
	}
	act.Done, act.OK, act.Output, act.Unseen = true, true, "Took a picture.", true
	act.Images = []provider.Image{{Path: name, Width: 800, Height: 600}}
	w.feed(app.ToolActivity{ToolActivity: act}, reading("2", "a.zz", true))
	if text := w.text(); !button() || !strings.Contains(text, app.PictureName(act.Images[0])) || !strings.Contains(text, "800 × 600 pixels · not shown to the model, because its vision is off") {
		t.Errorf("after the call:\n%s", text)
	}
	if _, ok := w.ui.Lookup("call-2-picture"); ok && strings.Count(w.text(), "Open the picture") != 1 {
		t.Errorf("a call without a picture has a button:\n%s", w.text())
	}
	w.click("call-1-picture")
	w.wait("picture", func() bool { return opened() == file })

	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	w.click("call-1-picture")
	w.wait("word about the picture", func() bool { return len(w.problems()) > 0 })
	if problems := strings.Join(w.problems(), "\n"); !strings.Contains(problems, name+" is gone") {
		t.Errorf("the window says %q", problems)
	}
	w.feed(app.EngineEvent{Event: observability.VisionRefusedEvent("zorp")})
	if !strings.Contains(w.text(), app.PicturesRefused) {
		t.Errorf("no word about the server:\n%s", w.text())
	}
}
