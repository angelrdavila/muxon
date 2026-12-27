// Package discount applies percentage discounts.
package discount

import "fmt"

// Percent is a discount from 0 to 100.
type Percent int

var codes = map[string]Percent{
	"WELCOME10": 10,
	"SPRING15":  15,
	"STAFF33":   33,
	"FREE":      100,
}

// ForCode returns the discount of a code. An empty code is no discount.
func ForCode(code string) (Percent, error) {
	if code == "" {
		return 0, nil
	}
	p, ok := codes[code]
	if !ok {
		return 0, fmt.Errorf("unknown discount code %q", code)
	}
	return p, nil
}

// Apply returns the lines after a discount.
func Apply(lines []float64, percent Percent) []float64 {
	out := make([]float64, len(lines))
	for i, amount := range lines {
		out[i] = amount * float64(100-percent) / 100
	}
	return out
}
