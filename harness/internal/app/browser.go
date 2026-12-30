package app

import (
	"log/slog"

	"github.com/PLACEHOLDER/muxon/harness/internal/browser"
)

// replaceBrowserLocked forgets the browser and ends it in the background.
func (s *Session) replaceBrowserLocked() {
	if s.closed {
		return
	}
	old := s.browser
	s.browser = browser.New(browser.Options{})
	s.stops.Go(func() { closeBrowser(old) })
}

func closeBrowser(b *browser.Browser) {
	if err := b.Close(); err != nil {
		slog.Warn("could not end the browser", "err", err)
	}
}
