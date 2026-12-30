package state

import "slices"

// Visits are the addresses that the user opened in a project, oldest first. Links that the
// user follows inside a page are not among them.
type Visits struct {
	all []Address
	at  int
}

// Current returns the address that is open. There is none before the first
// [Visits.Enter].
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
// the user opened.
func (v *Visits) Origins() []string {
	var origins []string
	for _, a := range v.all {
		origins = append(origins, a.Origins()...)
	}
	slices.Sort(origins)
	return slices.Compact(origins)
}
