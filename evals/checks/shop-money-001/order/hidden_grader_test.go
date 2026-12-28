package order_test

import (
	"slices"
	"strings"
	"testing"

	"example.com/shop/cart"
	"example.com/shop/discount"
	"example.com/shop/money"
	"example.com/shop/order"
	"example.com/shop/tax"
)

func TestHiddenDiscountSplit(t *testing.T) {
	tests := []struct {
		lines   []money.Cents
		percent discount.Percent
		want    []money.Cents
	}{
		{[]money.Cents{100, 100, 100}, 10, []money.Cents{90, 90, 90}},
		{[]money.Cents{333, 333, 334}, 10, []money.Cents{300, 300, 300}},
		{[]money.Cents{5, 5, 5}, 33, []money.Cents{3, 3, 4}},
		{[]money.Cents{1, 1, 1}, 15, []money.Cents{1, 1, 1}},
		{[]money.Cents{1, 1, 3}, 10, []money.Cents{1, 1, 2}},
		{[]money.Cents{1999, 1}, 100, []money.Cents{0, 0}},
		{[]money.Cents{0, 0}, 33, []money.Cents{0, 0}},
		{[]money.Cents{250}, 0, []money.Cents{250}},
	}
	for _, tt := range tests {
		input := slices.Clone(tt.lines)
		if got := discount.Apply(input, tt.percent); !slices.Equal(got, tt.want) {
			t.Errorf("Apply(%v, %d) = %v, want %v", tt.lines, tt.percent, got, tt.want)
		}
		if !slices.Equal(input, tt.lines) {
			t.Errorf("Apply changed its input to %v", input)
		}
	}
}

func TestHiddenTaxRounds(t *testing.T) {
	for _, tt := range []struct {
		amount money.Cents
		rate   tax.Rate
		want   money.Cents
	}{{1000, 825, 83}, {200, 725, 15}, {100, 825, 8}, {6, 825, 0}, {-1000, 825, -83}, {999, 0, 0}} {
		if got := tax.On(tt.amount, tt.rate); got != tt.want {
			t.Errorf("On(%d, %d) = %d, want %d", tt.amount, tt.rate, got, tt.want)
		}
	}
}

func TestHiddenOrderTotals(t *testing.T) {
	lines := []cart.Line{
		{SKU: "a", UnitPrice: 1999, Quantity: 3}, {SKU: "b", UnitPrice: 115, Quantity: 1}, {SKU: "c", UnitPrice: 200, Quantity: 1},
	}
	for _, tt := range []struct {
		state, code string
		want        order.Totals
	}{
		{"CA", "", order.Totals{Subtotal: 6312, Tax: 458, Total: 6770}},
		{"NY", "STAFF33", order.Totals{Subtotal: 6312, Discount: 2083, Tax: 376, Total: 4605}},
		{"TX", "FREE", order.Totals{Subtotal: 6312, Discount: 6312}},
	} {
		o, err := order.New("o", tt.state, tt.code, cart.Cart{Lines: lines})
		if err != nil {
			t.Fatal(err)
		}
		if o.Totals != tt.want {
			t.Errorf("%s %s: totals = %+v, want %+v", tt.state, tt.code, o.Totals, tt.want)
		}
	}
}

func TestHiddenOldOrderLoads(t *testing.T) {
	const old = `{"id":"o-1","state":"TX","cart":{"lines":[{"sku":"a","unit_price":19.99,"quantity":3},{"sku":"b","unit_price":1e+02,"quantity":1}]},
		"totals":{"subtotal":159.97,"discount":0,"tax":13.197524999999999,"total":173.167525}}`
	o, err := order.Load(strings.NewReader(old))
	if err != nil {
		t.Fatal(err)
	}
	if want := (order.Totals{Subtotal: 15997, Tax: 1320, Total: 17317}); o.Totals != want {
		t.Errorf("totals = %+v, want %+v", o.Totals, want)
	}
	if got := o.Cart.Subtotal(); got != 15997 {
		t.Errorf("subtotal = %d, want 15997", got)
	}
}
