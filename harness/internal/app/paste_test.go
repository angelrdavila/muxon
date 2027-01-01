package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/angelrdavila/muxon/harness/internal/clipboard"
	"github.com/angelrdavila/muxon/harness/internal/director"
	"github.com/angelrdavila/muxon/harness/internal/provider"
	"github.com/angelrdavila/muxon/harness/internal/provider/scripted"
)

// copied is a clipboard with content that counts how often it is read.
func copied(content clipboard.Content, err error) (read func(context.Context) (clipboard.Content, error), times *int) {
	times = new(int)
	return func(context.Context) (clipboard.Content, error) {
		*times++
		return content, err
	}, times
}

func pngOf(t *testing.T, width, height int) []byte {
	t.Helper()
	data, err := os.ReadFile(savePNG(t, "a.png", width, height))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func names(pictures []Attachment) []string {
	var all []string
	for _, each := range pictures {
		all = append(all, each.Name)
	}
	return all
}

func TestPaste(t *testing.T) {
	t.Parallel()
	image, broken := pngOf(t, 30, 20), errors.New("zorp")
	board, second := savePNG(t, "board.png", 30, 20), savePNG(t, "second.png", 3, 2)
	notes := filepath.Join(t.TempDir(), "notes.zorp")
	if err := os.WriteFile(notes, []byte("hello"), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, tt := range map[string]struct {
		text     string
		content  clipboard.Content
		err      error
		want     string
		pictures []string
		problem  string
		unread   bool
	}{
		"text":                       {text: "a\nb", want: "a\nb", unread: true},
		"text and a picture":         {text: "1\t2", content: clipboard.Content{Image: image}, want: "1\t2", unread: true},
		"a picture":                  {content: clipboard.Content{Image: image}, pictures: []string{"Pasted picture 1"}},
		"a picture and blank text":   {text: " \r\n", content: clipboard.Content{Image: image}, pictures: []string{"Pasted picture 1"}},
		"only blank text":            {text: " \n", want: " \n"},
		"files and their names":      {text: "board.png\nsecond.png", content: clipboard.Content{Files: []string{board, second}}, pictures: []string{"board.png", "second.png"}},
		"the name of a picture":      {text: "board.png", want: "board.png"},
		"a name with a picture":      {text: "board.png", content: clipboard.Content{Image: image}, want: "board.png"},
		"a name without a clipboard": {text: "board.png", err: broken, want: "board.png"},
		"a picture and another file": {content: clipboard.Content{Files: []string{notes, board}}, pictures: []string{"board.png"}, problem: "notes.zorp: muxon can't read it as a picture"},
		"another file":               {content: clipboard.Content{Files: []string{notes}}, problem: "notes.zorp: muxon can't read it"},
		"too many files":             {content: clipboard.Content{Files: slices.Repeat([]string{board}, MaxPictures+1)}, pictures: slices.Repeat([]string{"board.png"}, MaxPictures), problem: "at most 8 pictures"},
		"nothing":                    {problem: "no picture on the clipboard"},
		"a damaged picture":          {content: clipboard.Content{Image: image[:50]}, problem: "the copied picture: the picture is damaged"},
		"no picture at all":          {content: clipboard.Content{Image: []byte("zorp")}, problem: "the copied picture: muxon can't read it"},
		"a damaged bitmap":           {content: clipboard.Content{Bitmap: []byte("zorp")}, problem: "the copied picture: muxon can't read it"},
		"no clipboard":               {err: broken, problem: "zorp"},
	} {
		t.Run(name, func(t *testing.T) {
			read, times := copied(tt.content, tt.err)
			s := emptySession(t, SessionOptions{Clipboard: read})
			text, pictures, err := s.Paste(t.Context(), tt.text)
			if text != tt.want || !slices.Equal(names(pictures), tt.pictures) {
				t.Errorf("Paste() = %q, %q", text, names(pictures))
			}
			if tt.problem == "" && err != nil || tt.problem != "" && (err == nil || !strings.Contains(err.Error(), tt.problem)) {
				t.Errorf("Paste() = %v, want %q", err, tt.problem)
			}
			if (*times == 0) != tt.unread || *times > 1 || OnlyText(tt.text) != tt.unread {
				t.Errorf("the clipboard was read %d times", *times)
			}
		})
	}
}

func TestPastePicturesIgnoresText(t *testing.T) {
	t.Parallel()
	read, _ := copied(clipboard.Content{Image: pngOf(t, 30, 20)}, nil)
	s := emptySession(t, SessionOptions{Clipboard: read})
	if pictures, err := s.PastePictures(t.Context()); err != nil || len(pictures) != 1 || pictures[0].Width != 30 {
		t.Errorf("PastePictures() = %+v, %v", pictures, err)
	}
	read, _ = copied(clipboard.Content{}, nil)
	if _, err := emptySession(t, SessionOptions{Clipboard: read}).PastePictures(t.Context()); !errors.Is(err, ErrNoPicture) {
		t.Errorf("without a picture: %v", err)
	}
}

func TestPastedPicturesStayApart(t *testing.T) {
	t.Parallel()
	read, _ := copied(clipboard.Content{Image: pngOf(t, 30, 20)}, nil)
	past := director.PastSession{Messages: []director.PastMessage{{Message: provider.Message{Role: "user", Content: "like this", Images: []provider.Image{{Name: "Pasted picture 4"}, {Name: "board.png"}}}}}}
	s := emptySession(t, SessionOptions{Clipboard: read, Past: &past, Trusted: true})
	events := watch(t, s)
	connect(t, s, scripted.New([]provider.Response{{Text: "Seen."}}))
	var pictures []Attachment
	for range 2 {
		more, err := s.PastePictures(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		pictures = append(pictures, more...)
	}
	if err := s.SendPictures("compare them", pictures); err != nil {
		t.Fatal(err)
	}
	got := taken(t, until(t, events, atEnd))
	var described []string
	for _, each := range got.Images {
		described = append(described, DescribeAttached(each))
	}
	want := []string{"Pasted picture 5 · 30 × 20 pixels", "Pasted picture 6 · 30 × 20 pixels"}
	if !slices.Equal(described, want) || len(got.Problems) != 0 || got.Images[0].Path == got.Images[1].Path {
		t.Errorf("the goal has %+v", got)
	}
}

func TestPastedPicturesFromAnotherSessionStayApart(t *testing.T) {
	t.Parallel()
	read, _ := copied(clipboard.Content{Image: pngOf(t, 30, 20)}, nil)
	s := emptySession(t, SessionOptions{Clipboard: read})
	s.TakeOver([]Attachment{{Name: "Pasted picture 2"}, {Name: "board.png"}, {Name: "Pasted picture 1"}})
	pictures, err := s.PastePictures(t.Context())
	if got := names(pictures); err != nil || !slices.Equal(got, []string{"Pasted picture 3"}) {
		t.Errorf("PastePictures() = %q, %v", got, err)
	}
}

func TestPasteAfterClosing(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	read, _ := copied(clipboard.Content{Files: []string{savePNG(t, "a.png", 3, 3)}}, nil)
	if pictures, err := emptySession(t, SessionOptions{Clipboard: read}).PastePictures(ctx); len(pictures) != 0 || !errors.Is(err, context.Canceled) {
		t.Errorf("PastePictures() = %v, %v", pictures, err)
	}
}
