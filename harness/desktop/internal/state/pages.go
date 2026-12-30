package state

import "slices"

// Pages are the files that a session showed to the user, in the order in which they were
// shown first. Each is a path relative to the project.
type Pages struct {
	all []string
	at  int
}

// Show makes a file the current one.
func (p *Pages) Show(path string) {
	if i := slices.Index(p.all, path); i >= 0 {
		p.at = i
		return
	}
	p.all = append(p.all, path)
	p.at = len(p.all) - 1
}

// Beside returns the file so many steps after the current one, or before it if steps is
// negative.
func (p *Pages) Beside(steps int) (string, bool) {
	to := p.at + steps
	if to < 0 || to >= len(p.all) {
		return "", false
	}
	return p.all[to], true
}
