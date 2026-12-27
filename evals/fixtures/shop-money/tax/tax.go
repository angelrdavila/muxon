// Package tax works out sales tax.
package tax

import "fmt"

// Rate is a tax rate in basis points. 825 is 8.25%.
type Rate int

var rates = map[string]Rate{
	"OR": 0,
	"TX": 825,
	"NY": 888,
	"CA": 725,
}

// ForState returns the rate of a state.
func ForState(state string) (Rate, error) {
	r, ok := rates[state]
	if !ok {
		return 0, fmt.Errorf("no tax rate for %q", state)
	}
	return r, nil
}

// On returns the tax on an amount.
func On(amount float64, rate Rate) float64 {
	return amount * float64(rate) / 10000
}
