package statement

import (
	"fmt"
	"strings"

	"example.com/billing/event"
)

// Format renders a statement as plain text.
func Format(s Statement) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s: %s %d\n", s.Customer.Name, s.Month, s.Year)
	fmt.Fprintf(&b, "%-28s %12s\n", "Opening balance", dollars(s.Opening))
	for _, e := range s.Lines {
		day := e.At.In(s.Customer.Location()).Format("Jan 02")
		amount := dollars(e.Cents)
		if e.Kind == event.Refund {
			amount = "-" + amount
		}
		fmt.Fprintf(&b, "%-7s%-9s%-12s %12s\n", day, e.Kind, e.Invoice, amount)
	}
	fmt.Fprintf(&b, "%-28s %12s\n", "Closing balance", dollars(s.Closing))
	return b.String()
}

func dollars(cents int64) string {
	sign := ""
	if cents < 0 {
		sign, cents = "-", -cents
	}
	return fmt.Sprintf("%s%d.%02d", sign, cents/100, cents%100)
}
