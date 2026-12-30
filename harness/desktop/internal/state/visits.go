package state

import "slices"

// Visits are the addresses that the user opened in a project, and the pages that muxon
// itself served there, oldest first. Links that the user follows inside a page are not
// among them.
type Visits struct {
	all []Address
	at  int
	// server is the site of muxon's own pages. It is empty before the first one.
	server string
}

// Current returns the address that is open. There is none before the first
// [Visits.Enter] or [Visits.Show].
func (v *Visits) Current() (Address, bool) {
	if len(v.all) == 0 {
		return Address{}, false
	}
	return v.all[v.at], true
}

// Enter opens an address after the current one, and forgets those that came after it.
func (v *Visits) Enter(a Address) {
	if now, ok := v.Current(); ok && now.text == a.text {
		return
	}
	if len(v.all) > 0 {
		v.at++
	}
	v.all = append(v.all[:v.at], a)
}

// Show opens a page of muxon's own server after the current address. The user did not ask
// for it, so nothing is forgotten, and a page that is shown again is not listed twice.
func (v *Visits) Show(a Address) {
	v.server = a.site()
	if now, ok := v.Current(); ok && now.text == a.text {
		return
	}
	v.drop(func(other Address) bool { return other.text == a.text })
	if len(v.all) > 0 {
		v.at++
	}
	v.all = slices.Insert(v.all, v.at, a)
}

// Served reports whether a is on muxon's own server.
func (v *Visits) Served(a Address) bool { return v.server != "" && a.site() == v.server }

// EndServer forgets the addresses on muxon's own server, because it stopped. If the
// current one is among them, the one before it is open then.
func (v *Visits) EndServer() {
	v.drop(v.Served)
	v.server = ""
}

// drop forgets addresses. The current one stays open, or gives way to the nearest one
// before it, or else after it.
func (v *Visits) drop(gone func(Address) bool) {
	before := 0
	for _, a := range v.all[:min(v.at+1, len(v.all))] {
		if !gone(a) {
			before++
		}
	}
	v.all = slices.DeleteFunc(v.all, gone)
	v.at = max(0, before-1)
}

// Has reports whether there is an address so many steps after the current one, or before
// it if steps is negative.
func (v *Visits) Has(steps int) bool {
	to := v.at + steps
	return to >= 0 && to < len(v.all)
}

// Go moves so many steps, if [Visits.Has] such an address.
func (v *Visits) Go(steps int) {
	if v.Has(steps) {
		v.at += steps
	}
}

// Origins returns the sites that the current page may lead to: those of every address that
// the user opened, or only muxon's own server if the page is from there.
func (v *Visits) Origins() []string {
	now, _ := v.Current()
	var origins []string
	for _, a := range v.all {
		if v.Served(a) == v.Served(now) {
			origins = append(origins, a.Origins()...)
		}
	}
	slices.Sort(origins)
	return slices.Compact(origins)
}
