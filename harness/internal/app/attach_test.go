package app

import (
	"image"
	"image/png"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/angelrdavila/muxon/harness/internal/provider"
	"github.com/angelrdavila/muxon/harness/internal/provider/scripted"
)

func savePNG(t *testing.T, name string, width, height int) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(file, image.NewGray(image.Rect(0, 0, width, height))); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestSplitWords(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		text    string
		escapes bool
		want    []string
	}{
		{"", true, nil},
		{"  make it\n\tblue ", true, []string{"make", "it", "blue"}},
		{"don't touch the user's file", true, []string{"don't", "touch", "the", "user's", "file"}},
		{`like '/a b/c.png' and "/d e.png" `, true, []string{"like", "/a b/c.png", "and", "/d e.png"}},
		{`'/a/it'\''s.png'`, true, []string{"/a/it's.png"}},
		{`/a/My\ Shot\ \(1\).png`, true, []string{"/a/My Shot (1).png"}},
		{`"C:\a b\c.png" C:\d\e.png`, false, []string{`C:\a b\c.png`, `C:\d\e.png`}},
		{`'open`, true, []string{"'open"}},
		{"/a/3.04\u202fPM.png", true, []string{"/a/3.04\u202fPM.png"}},
		{`end\`, true, []string{`end\`}},
	} {
		if got := splitWords(tt.text, tt.escapes); !slices.Equal(got, tt.want) {
			t.Errorf("splitWords(%q) = %q, want %q", tt.text, got, tt.want)
		}
	}
}

func TestPicturesInText(t *testing.T) {
	t.Parallel()
	plain, spaced := savePNG(t, "a.png", 30, 20), savePNG(t, "it (1) b.zorp", 30, 20)
	known := savePNG(t, "known.png", 3, 3)
	fake := filepath.Join(t.TempDir(), "fake.png")
	notes := filepath.Join(t.TempDir(), "notes.zorp")
	for _, file := range []string{fake, notes} {
		if err := os.WriteFile(file, []byte("hello"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	address := url.URL{Scheme: "file", Path: "/" + strings.TrimPrefix(filepath.ToSlash(spaced), "/")}
	for name, tt := range map[string]struct {
		text    string
		want    []string
		problem string
	}{
		"plain":             {"make it like " + plain, []string{"a.png"}, ""},
		"quoted":            {`"` + spaced + `" please`, []string{"it (1) b.zorp"}, ""},
		"in a sentence":     {"like this (" + plain + "), but blue", []string{"a.png"}, ""},
		"an address":        {address.String(), []string{"it (1) b.zorp"}, ""},
		"twice":             {plain + " " + plain, []string{"a.png"}, ""},
		"no picture":        {"read " + notes, nil, ""},
		"only a name":       {"move a.png to b", nil, ""},
		"not there":         {"write " + plain + "x.png", nil, ""},
		"a folder":          {filepath.Dir(plain), nil, ""},
		"not what it says":  {"like " + fake, nil, "fake.png: muxon can't read it as a picture"},
		"one of each":       {fake + " " + plain, []string{"a.png"}, "fake.png"},
		"attached as well":  {"like " + known, nil, ""},
		"nothing to see in": {"/ // '' \"\" . -", nil, ""},
	} {
		found, problems := picturesIn(tt.text, []Attachment{{File: known}})
		var names []string
		for _, each := range found {
			names = append(names, each.Name)
		}
		if !slices.Equal(names, tt.want) || (tt.problem == "") != (len(problems) == 0) || !strings.Contains(strings.Join(problems, "\n"), tt.problem) {
			t.Errorf("%s: %q, %q, want %q, %q", name, names, problems, tt.want, tt.problem)
		}
	}
}

func TestPicturesOnAnotherComputer(t *testing.T) {
	t.Parallel()
	if runtime.GOOS != "windows" {
		t.Skip("only Windows connects to a server for a path")
	}
	found, problems := picturesIn(`\\zorp.invalid\share\a.png and \\zorp.invalid\share\notes`, nil)
	if len(found) != 0 || len(problems) != 1 || !strings.Contains(problems[0], "another computer") {
		t.Errorf("picturesIn() = %v, %q", found, problems)
	}
}

func atEnd(ev Event) bool { _, ok := ev.(GoalFinished); return ok }

func taken(t *testing.T, events []Event) GoalPictures {
	t.Helper()
	for i, ev := range events {
		if got, ok := ev.(GoalPictures); ok {
			if _, after := events[i-1].(GoalStarted); !after {
				t.Errorf("the pictures come after %T", events[i-1])
			}
			return got
		}
	}
	t.Fatalf("no word about pictures: %#v", events)
	return GoalPictures{}
}

func TestSendPictures(t *testing.T) {
	t.Parallel()
	s := testSession(t)
	events := watch(t, s)
	connect(t, s, scripted.New([]provider.Response{{Text: "Seen."}}))
	attached, err := ReadAttachment(savePNG(t, "white board.png", 3000, 1000))
	if err != nil {
		t.Fatal(err)
	}
	text := "make it like this and " + savePNG(t, "second.png", 40, 30)
	if err := s.SendPictures(text, []Attachment{attached}); err != nil {
		t.Fatal(err)
	}
	got := taken(t, until(t, events, atEnd))
	if len(got.Images) != 2 || len(got.Problems) != 0 || DescribeAttached(got.Images[0]) != "white board.png · 1500 × 500 pixels" || got.Images[1].Name != "second.png" {
		t.Fatalf("the goal has %+v", got)
	}
	for _, picture := range got.Images {
		if _, err := os.Stat(filepath.Join(s.Workspace(), filepath.FromSlash(picture.Path))); err != nil {
			t.Error(err)
		}
	}

	id, past, err := LoadPast(s.Workspace(), s.ID())
	if err != nil {
		t.Fatal(err)
	}
	s.Close()
	again := emptySession(t, SessionOptions{Workspace: s.Workspace(), ID: id, Past: &past, Trusted: true})
	snapshot, stop := again.Subscribe(func(Event) {})
	stop()
	if resumed := taken(t, snapshot.Events); !slices.EqualFunc(resumed.Images, got.Images, func(a, b provider.Image) bool { return a.Path == b.Path && a.Name == b.Name }) {
		t.Errorf("after resuming the goal has %+v, want %+v", resumed.Images, got.Images)
	}
	if started, ok := snapshot.Events[0].(GoalStarted); !ok || started.Text != text {
		t.Errorf("after resuming the goal is %+v", snapshot.Events[0])
	}
}

func TestTooManyPictures(t *testing.T) {
	t.Parallel()
	s := testSession(t)
	events := watch(t, s)
	connect(t, s, scripted.New([]provider.Response{{Text: "Seen."}}))
	one, err := ReadAttachment(savePNG(t, "a.png", 4, 4))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SendPictures("look", slices.Repeat([]Attachment{one}, MaxPictures+2)); err != nil {
		t.Fatal(err)
	}
	got := taken(t, until(t, events, atEnd))
	if len(got.Images) != MaxPictures || len(got.Problems) != 1 || !strings.Contains(got.Problems[0], "only the first 8 of 10") {
		t.Errorf("the goal has %d pictures and says %q", len(got.Images), got.Problems)
	}
}
