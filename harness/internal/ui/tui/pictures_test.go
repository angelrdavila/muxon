package tui

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/angelrdavila/muxon/harness/internal/app"
	"github.com/angelrdavila/muxon/harness/internal/director"
	"github.com/angelrdavila/muxon/harness/internal/observability"
	"github.com/angelrdavila/muxon/harness/internal/provider"
	"github.com/angelrdavila/muxon/harness/internal/session"
	"github.com/angelrdavila/muxon/harness/internal/testutil"
)

// withPictures is a chat that was resumed and in which the model took two pictures.
func withPictures(t *testing.T) (m Model, older, newer provider.Image) {
	t.Helper()
	dir := t.TempDir()
	past := director.PastSession{Messages: []director.PastMessage{{Message: provider.Message{Role: "user", Content: "look"}}}}
	var taken []provider.Image
	for _, id := range []string{"1", "2"} {
		name, err := session.SavePicture(dir, "s1", []byte(id))
		if err != nil {
			t.Fatal(err)
		}
		picture := provider.Image{Path: name, MediaType: "image/png", Width: 800, Height: 600}
		taken = append(taken, picture)
		call := provider.ToolCall{ID: id, Name: "browser", Arguments: json.RawMessage(`{"action":"screenshot"}`)}
		past.Messages = append(past.Messages,
			director.PastMessage{Message: provider.Message{Role: "assistant", ToolCalls: []provider.ToolCall{call}}},
			director.PastMessage{Message: provider.Message{Role: "tool", ToolCallID: id, Name: "browser", Content: "Took a picture.", Images: []provider.Image{picture}}},
			director.PastMessage{Message: provider.Message{Role: "assistant", Content: "Seen " + id}})
	}
	m = NewModel(Options{Workspace: dir, SessionID: "s1", Trusted: true, Resumed: &past})
	t.Cleanup(m.session.Close)
	return m, taken[0], taken[1]
}

func TestPictureCommand(t *testing.T) {
	t.Parallel()
	opened := testutil.FakeOpener(t, "")
	m, older, newer := withPictures(t)
	wide, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	if text := wide.View(); !strings.Contains(text, "Take a picture of the page") || !strings.Contains(text, "800 × 600 pixels · /picture opens it") {
		t.Errorf("a picture is shown as:\n%s", text)
	}
	for line, want := range map[string]provider.Image{
		"/picture": newer, "/screenshot": newer, "/picture " + app.PictureName(older): older,
	} {
		next, open := enter(t, m, line)
		updated, _ := next.Update(open())
		if text := updated.(Model).transcriptText(); !strings.HasSuffix(text, "opened "+app.PictureName(want)) || opened() != filepath.Join(m.session.Workspace(), filepath.FromSlash(want.Path)) {
			t.Errorf("%s opened %q and says:\n%s", line, opened(), text)
		}
	}
	next, open := enter(t, m, "/picture zorp")
	if text := next.transcriptText(); open != nil || !strings.Contains(text, "no screenshot named zorp\n"+app.PictureName(newer)+"\n"+app.PictureName(older)) {
		t.Errorf("a wrong name gives:\n%s", text)
	}
	testutil.FakeOpener(t, "exit 1")
	next, open = enter(t, m, "/picture")
	updated, _ := next.Update(open())
	if text := updated.(Model).transcriptText(); !strings.Contains(text, "[error] could not open the picture") || !strings.Contains(text, "exit status 1") {
		t.Errorf("a failure gives:\n%s", text)
	}

	list, _ := m.pictureSuggestions("/picture ")
	if len(list) != 2 || list[0].insert != "/picture "+app.PictureName(newer) || list[0].desc != "the last one" || list[1].desc != "" {
		t.Errorf("suggestions = %+v", list)
	}
	if list, _ := m.pictureSuggestions("/picture " + app.PictureName(older)); len(list) != 1 {
		t.Errorf("suggestions for a whole name = %+v", list)
	}
	if _, ok := m.pictureSuggestions("/picture"); ok {
		t.Error("the command itself is completed as a name")
	}
}

func TestPictureCommandWithoutPictures(t *testing.T) {
	t.Parallel()
	m, open := enter(t, sessionModel(t.TempDir()), "/picture")
	if text := m.transcriptText(); text != "no screenshot to open yet · ask the model to look at a page" || open != nil {
		t.Errorf("transcript = %q", text)
	}
}

func TestRefusedPictureInTheTranscript(t *testing.T) {
	t.Parallel()
	if line, ok := FormatEvent(observability.VisionRefusedEvent("zorp")); !ok || line != "[harness] "+app.PicturesRefused {
		t.Errorf("FormatEvent() = %q, %t", line, ok)
	}
}

func TestDroppedPictureInTheTranscript(t *testing.T) {
	t.Parallel()
	picture := provider.Image{Path: "x.png", Name: "board.jpg", Width: 80, Height: 60}
	past := director.PastSession{Messages: []director.PastMessage{{Message: provider.Message{Role: "user", Content: "like this", Images: []provider.Image{picture}}}}}
	m := NewModel(Options{Workspace: t.TempDir(), SessionID: "s1", Trusted: true, Resumed: &past})
	t.Cleanup(m.session.Close)
	if text := m.transcriptText(); !strings.HasPrefix(text, "> like this\n[harness] with the picture board.jpg · 80 × 60 pixels") {
		t.Errorf("a resumed goal with a picture is shown as:\n%s", text)
	}
	updated, _ := m.Update(eventMsg(app.GoalPictures{Problems: []string{"a.heic: zorp"}}))
	if text := updated.(Model).transcriptText(); !strings.HasSuffix(text, "[error] picture left out: a.heic: zorp") {
		t.Errorf("a picture that was left out is shown as:\n%s", text)
	}
	if line, ok := FormatEvent(observability.VisionOffEvent("zorp")); !ok || line != "[harness] "+app.PicturesUnseen {
		t.Errorf("FormatEvent() = %q, %t", line, ok)
	}
}
