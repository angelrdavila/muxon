package state

import (
	"slices"

	"github.com/angelrdavila/muxon/harness/internal/app"
)

// Pages are the files that were shown to the user in one place, in the order in which they
// were shown first.
type Pages struct {
	all []app.PreviewOpened
	at  int
}

// Show makes a page the current one.
func (p *Pages) Show(page app.PreviewOpened) {
	if i := slices.IndexFunc(p.all, func(other app.PreviewOpened) bool { return other.File == page.File }); i >= 0 {
		p.all[i], p.at = page, i
		return
	}
	p.all = append(p.all, page)
	p.at = len(p.all) - 1
}

// Beside returns the page so many steps after the current one, or before it if steps is
// negative.
func (p *Pages) Beside(steps int) (app.PreviewOpened, bool) {
	to := p.at + steps
	if to < 0 || to >= len(p.all) {
		return app.PreviewOpened{}, false
	}
	return p.all[to], true
}
