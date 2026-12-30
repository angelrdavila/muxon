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
// with the session and has a secret part, so keep it out of logs.
type PreviewOpened struct{ Path, URL string }

func (PreviewOpened) sessionEvent() {}

// pages are the HTML files that a session showed.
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

func (p *pages) note(path string, goal int) {
	p.shown = append(slices.DeleteFunc(p.shown, func(old string) bool { return old == path }), path)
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

// restoreCall takes over what a tool call of an earlier run of the session did.
func (p *pages) restoreCall(call provider.ToolCall, goal int) {
	var args toolArgs
	if err := json.Unmarshal(call.Arguments, &args); err != nil {
		return
	}
	switch call.Name {
	case "preview":
		if file, err := p.server.Find(args.Path); err == nil {
			p.note(file, goal)
		}
	case "write", "patch", "delete":
		if !mockup.Named(args.Path) {
			p.projectChanged(goal)
		}
	}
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

func (s *Session) openPage(path string) (PreviewOpened, error) {
	file, err := s.pages.server.Find(path)
	if err != nil {
		return PreviewOpened{}, err
	}
	url, err := s.pages.server.Open(file)
	return PreviewOpened{Path: file, URL: url}, err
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
