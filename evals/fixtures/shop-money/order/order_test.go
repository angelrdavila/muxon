package order

import (
	"bytes"
	"testing"

	"example.com/shop/cart"
	"example.com/shop/money"
)

func TestNew(t *testing.T) {
	c := cart.Cart{Lines: []cart.Line{
		{SKU: "mug", UnitPrice: 1250, Quantity: 2},
		{SKU: "pen", UnitPrice: 200, Quantity: 5},
	}}
	o, err := New("o-1", "TX", "WELCOME10", c)
	if err != nil {
		t.Fatal(err)
	}
	want := Totals{Subtotal: 3500, Discount: 350, Tax: 260, Total: 3410}
	if o.Totals != want {
		t.Errorf("totals = %+v, want %+v", o.Totals, want)
	}
	var buf bytes.Buffer
	if err := Save(&buf, o); err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(buf.Bytes(), []byte(`"total":34.10}`)) {
		t.Errorf("saved order: %s", buf.String())
	}
	loaded, err := Load(&buf)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Totals != o.Totals || loaded.Cart.Subtotal() != money.Cents(3500) {
		t.Errorf("loaded = %+v", loaded)
	}
}

func TestNewRejects(t *testing.T) {
	line := cart.Cart{Lines: []cart.Line{{SKU: "pen", UnitPrice: 200, Quantity: 1}}}
	for _, tt := range []struct {
		state, code string
		cart        cart.Cart
	}{{"TX", "", cart.Cart{}}, {"ZZ", "", line}, {"TX", "NOPE", line}} {
		if _, err := New("o", tt.state, tt.code, tt.cart); err == nil {
			t.Errorf("New(%q, %q) succeeded", tt.state, tt.code)
		}
	}
}
