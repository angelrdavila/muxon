package app

import (
	"cmp"
	"context"
	"encoding/json"
	"log/slog"
	"path/filepath"
	"slices"
	"strings"

	"github.com/angelrdavila/muxon/harness/internal/mockup"
	"github.com/angelrdavila/muxon/harness/internal/preview"
	"github.com/angelrdavila/muxon/harness/internal/provider"
)

// PreviewOpened is sent when the model shows a file to the user. The page at URL shows the
// file, and loads again by itself when it changes. Path is relative to the workspace. The URL
// ends with the session and has a secret part, so keep it out of logs. It is empty for a file
// of an earlier session. [Session.OpenPreview] returns one that works.
type PreviewOpened struct {
	Path, URL string
	// Kind says what the file is. An interface may draw it itself, and has to offer another
	// program if the page can't show it. See [DocumentKind.HasPage].
	Kind DocumentKind
	// File is the absolute path. It is the same for a file that is shown in two ways.
	File string
}

func (PreviewOpened) sessionEvent() {}

// Root is the folder that Path is relative to.
func (p PreviewOpened) Root() string {
	return strings.TrimSuffix(strings.TrimSuffix(p.File, filepath.FromSlash(p.Path)), string(filepath.Separator))
}

// pages are the files that a session showed.
type pages struct {
	// server has the files of the workspace, and others the documents of the project that are
	// elsewhere.
	server *preview.Server
	others DocumentViewer
	// shown has the paths, the newest last.
	shown []string
	// mockup is the mock-up that the user is working on with the model. It is empty again
	// once a later goal changed the project itself.
	mockup string
	// goal is the number of the goal that showed mockup.
	goal int
}

// note remembers that a file was shown. One that is not HTML is something to read, such as
// the design file, so the user is still working on the same mock-up after it. But if there is
// none yet, a file in the folder of the mock-ups is what will become one.
func (p *pages) note(page PreviewOpened, goal int) {
	p.shown = append(slices.DeleteFunc(p.shown, func(old string) bool { return old == page.Path }), page.Path)
	if page.Kind != preview.HTML && (p.mockup != "" || !mockup.Named(page.Path)) {
		return
	}
	p.mockup, p.goal = "", goal
	if mockup.Named(page.Path) {
		p.mockup = page.Path
	}
}

// projectChanged says that a goal changed files that are not mock-ups. A goal can also show
// a mock-up of what it changed, so only a later one ends the work on it.
func (p *pages) projectChanged(goal int) {
	if goal != p.goal {
		p.mockup = ""
	}
}

// currentMockup returns the mock-up that the next goal is probably about, or "".
func (p *pages) currentMockup() string {
	if p.mockup == "" {
		return ""
	}
	if _, err := p.server.File(p.mockup); err != nil {
		return ""
	}
	return p.mockup
}

// restoreCall takes over what a tool call of an earlier run of the session did. It returns
// the file that the call showed, and false if it showed none that can still be shown.
func (p *pages) restoreCall(call provider.ToolCall, goal int) (PreviewOpened, bool) {
	var args toolArgs
	if err := json.Unmarshal(call.Arguments, &args); err != nil {
		return PreviewOpened{}, false
	}
	switch call.Name {
	case "preview":
		if file, err := p.server.File(args.Path); err == nil {
			page := PreviewOpened{Path: file.Name, Kind: file.Kind, File: file.Path}
			p.note(page, goal)
			return page, true
		}
	case "write", "patch", "delete", "export":
		if !mockup.Named(cmp.Or(args.To, args.Path)) {
			p.projectChanged(goal)
		}
	}
	return PreviewOpened{}, false
}

func (s *Session) showPreview(_ context.Context, path string) (string, error) {
	page, err := openPage(s.pages.server, path)
	if err != nil {
		return "", err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pages.note(page, s.goals)
	s.emitLocked(page)
	return page.URL, nil
}

// OpenPreview returns a page with an address that works now, because the user wants to see
// it again. From then on it counts as the page that was shown last, so if it is a mock-up,
// the next goal is about that one. It sends no event.
func (s *Session) OpenPreview(path string) (PreviewOpened, error) {
	page, err := openPage(s.pages.server, path)
	if err != nil {
		return PreviewOpened{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pages.note(page, s.goals)
	return page, nil
}

func openPage(server *preview.Server, path string) (PreviewOpened, error) {
	file, err := server.File(path)
	if err != nil {
		return PreviewOpened{}, err
	}
	url, err := server.Open(file.Name)
	return PreviewOpened{Path: file.Name, URL: url, Kind: file.Kind, File: file.Path}, err
}

// LastPreview returns the page that was shown last and can still be shown. It opens it
// again if the session was resumed. It returns false when there is none.
func (s *Session) LastPreview() (PreviewOpened, bool) {
	s.mu.Lock()
	shown := slices.Clone(s.pages.shown)
	s.mu.Unlock()
	for _, path := range slices.Backward(shown) {
		page, err := openPage(s.pages.server, path)
		if err == nil {
			return page, true
		}
		slog.Warn("could not show a page again", "err", err)
	}
	return PreviewOpened{}, false
}
