package app

import (
	"context"
	"encoding/json"
	"log/slog"
	"slices"

	"github.com/PLACEHOLDER/muxon/harness/internal/mockup"
	"github.com/PLACEHOLDER/muxon/harness/internal/preview"
	"github.com/PLACEHOLDER/muxon/harness/internal/provider"
)

// PreviewOpened is sent when the model shows a page to the user. The page at URL loads
// again by itself when its files change. Path is relative to the workspace. The URL ends
// with the session and has a secret part, so keep it out of logs. It is empty for a page of
// an earlier session. [Session.OpenPreview] returns one that works.
type PreviewOpened struct {
	Path, URL string
	// Markdown is set for a Markdown file, which an interface may draw itself.
	Markdown bool
}

func (PreviewOpened) sessionEvent() {}

// pages are the files that a session showed.
type pages struct {
	server *preview.Server
	// shown has the paths, the newest last.
	shown []string
	// mockup is the mock-up that the user is working on with the model. It is empty again
	// once a later goal changed the project itself.
	mockup string
	// goal is the number of the goal that showed mockup.
	goal int
}

// note remembers that a page was shown. A Markdown file is something to read, such as the
// design file, so the user is still working on the same mock-up after it.
func (p *pages) note(path string, goal int) {
	p.shown = append(slices.DeleteFunc(p.shown, func(old string) bool { return old == path }), path)
	if preview.IsMarkdown(path) {
		return
	}
	p.mockup, p.goal = "", goal
	if mockup.Named(path) {
		p.mockup = path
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
	if _, err := p.server.Find(p.mockup); err != nil {
		return ""
	}
	return p.mockup
}

// restoreCall takes over what a tool call of an earlier run of the session did. It returns
// the page that the call showed, or "" if it showed none that can still be shown.
func (p *pages) restoreCall(call provider.ToolCall, goal int) string {
	var args toolArgs
	if err := json.Unmarshal(call.Arguments, &args); err != nil {
		return ""
	}
	switch call.Name {
	case "preview":
		if file, err := p.server.Find(args.Path); err == nil {
			p.note(file, goal)
			return file
		}
	case "write", "patch", "delete":
		if !mockup.Named(args.Path) {
			p.projectChanged(goal)
		}
	}
	return ""
}

func (s *Session) showPreview(_ context.Context, path string) (string, error) {
	page, err := s.openPage(path)
	if err != nil {
		return "", err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pages.note(page.Path, s.goals)
	s.emitLocked(page)
	return page.URL, nil
}

// OpenPreview returns a page with an address that works now, because the user wants to see
// it again. From then on it counts as the page that was shown last, so if it is a mock-up,
// the next goal is about that one. It sends no event.
func (s *Session) OpenPreview(path string) (PreviewOpened, error) {
	page, err := s.openPage(path)
	if err != nil {
		return PreviewOpened{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pages.note(page.Path, s.goals)
	return page, nil
}

func (s *Session) openPage(path string) (PreviewOpened, error) {
	file, err := s.pages.server.Find(path)
	if err != nil {
		return PreviewOpened{}, err
	}
	url, err := s.pages.server.Open(file)
	return PreviewOpened{Path: file, URL: url, Markdown: preview.IsMarkdown(file)}, err
}

// LastPreview returns the page that was shown last and can still be shown. It opens it
// again if the session was resumed. It returns false when there is none.
func (s *Session) LastPreview() (PreviewOpened, bool) {
	s.mu.Lock()
	shown := slices.Clone(s.pages.shown)
	s.mu.Unlock()
	for _, path := range slices.Backward(shown) {
		page, err := s.openPage(path)
		if err == nil {
			return page, true
		}
		slog.Warn("could not show a page again", "err", err)
	}
	return PreviewOpened{}, false
}
