package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/angelrdavila/muxon/harness/internal/browser"
	"github.com/angelrdavila/muxon/harness/internal/director"
	"github.com/angelrdavila/muxon/harness/internal/provider"
	"github.com/angelrdavila/muxon/harness/internal/session"
	"github.com/angelrdavila/muxon/harness/internal/testutil"
)

func TestPicturesOfAConversation(t *testing.T) {
	t.Parallel()
	testutil.NeedBrowser(t, browser.Find)
	opened := testutil.FakeOpener(t, "")
	page := testutil.NewLivePage(t, "<h1>Hello</h1>")
	s := testSession(t)
	if len(s.Pictures()) != 0 {
		t.Errorf("a new conversation has the pictures %+v", s.Pictures())
	}
	events := watch(t, s)
	browse(t, s, events, map[string]any{"action": "open", "url": page.URL})
	var taken []provider.Image
	for range 2 {
		act := browse(t, s, events, map[string]any{"action": "screenshot"})
		if !act.OK || len(act.Images) != 1 || !strings.Contains(act.Output, act.Images[0].Path) {
			t.Fatalf("screenshot: %+v", act)
		}
		taken = append(taken, act.Images[0])
	}
	all := s.Pictures()
	if len(all) != 2 || all[0].Path != taken[1].Path || all[1].Path != taken[0].Path || PictureName(all[0]) == PictureName(all[1]) {
		t.Errorf("Pictures() = %+v, want the newest of %+v first", all, taken)
	}
	if err := s.OpenPicture(all[1]); err != nil || opened() != filepath.Join(s.Workspace(), filepath.FromSlash(all[1].Path)) {
		t.Errorf("OpenPicture() = %v and opened %q", err, opened())
	}

	id, past, err := LoadPast(s.Workspace(), s.ID())
	if err != nil {
		t.Fatal(err)
	}
	s.Close()
	again := emptySession(t, SessionOptions{Workspace: s.Workspace(), ID: id, Past: &past, Trusted: true})
	if resumed := again.Pictures(); len(resumed) != 2 || resumed[0].Path != all[0].Path || resumed[0].Width != all[0].Width {
		t.Errorf("after resuming, Pictures() = %+v, want %+v", resumed, all)
	}
	if err := os.Remove(filepath.Join(s.Workspace(), filepath.FromSlash(all[0].Path))); err != nil {
		t.Fatal(err)
	}
	if err := again.OpenPicture(all[0]); err == nil || !strings.Contains(err.Error(), all[0].Path+" is gone") {
		t.Errorf("opening a picture that is gone: %v", err)
	}
	if err := again.Clear(); err != nil || len(again.Pictures()) != 0 {
		t.Errorf("after Clear() = %v, the pictures are %+v", err, again.Pictures())
	}
}

func TestOpenPictureSaysWhyNot(t *testing.T) {
	s := emptySession(t, SessionOptions{Trusted: true})
	name, err := session.SavePicture(s.Workspace(), s.ID(), []byte("x"))
	if err != nil {
		t.Fatal(err)
	}
	picture := provider.Image{Path: name}
	opener := "xdg-open"
	if runtime.GOOS == "darwin" {
		opener = "open"
	}
	testutil.FakeOpener(t, "exit 3")
	if err := s.OpenPicture(picture); err == nil || !strings.Contains(err.Error(), filepath.Base(name)+": "+opener+": exit status 3") {
		t.Errorf("with a program that fails: %v", err)
	}
	t.Setenv("PATH", t.TempDir())
	if err := s.OpenPicture(picture); err == nil || !strings.Contains(err.Error(), "could not open the picture") {
		t.Errorf("without a program: %v", err)
	}
	outside := filepath.Join(t.TempDir(), "secret.png")
	if err := os.WriteFile(outside, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	opened := testutil.FakeOpener(t, "")
	if err := s.OpenPicture(provider.Image{Path: outside}); err == nil || opened() != "" {
		t.Errorf("a file outside of the workspace: %v, opened %q", err, opened())
	}
}

func TestDescribePictures(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		args   string
		unseen bool
		title  string
		want   string
	}{
		{`{"action":"screenshot"}`, false, "Take a picture of the page", "800 × 600 pixels"},
		{`{"action":"screenshot","ref":"e3"}`, true, "Take a picture of the page at e3", "800 × 600 pixels · not shown to the model, because its vision is off"},
	} {
		act := director.ToolActivity{Name: "browser", Args: json.RawMessage(tt.args), Unseen: tt.unseen, Images: []provider.Image{{Path: "a.png", Width: 800, Height: 600}}}
		if call, _ := DescribeTool(act); call.Title != tt.title {
			t.Errorf("a running call has the title %q, want %q", call.Title, tt.title)
		}
		act.Done, act.OK, act.Output = true, true, "Took a picture of the page."
		if call, shown := DescribeTool(act); !shown || call.Title != tt.title || call.Summary != tt.want {
			t.Errorf("%s: %q, %q, want %q, %q", tt.args, call.Title, call.Summary, tt.title, tt.want)
		}
	}
	for unseen, want := range map[bool]string{false: "shown", true: "shown · not shown to the model, because its vision is off"} {
		act := director.ToolActivity{Name: "preview", Args: json.RawMessage(`{"path":"zorp.html"}`), Done: true, OK: true, Unseen: unseen, Images: []provider.Image{{Path: "a.png"}, {Path: "b.png"}}}
		if call, _ := DescribeTool(act); call.Summary != want {
			t.Errorf("a preview has the summary %q, want %q", call.Summary, want)
		}
	}
}
