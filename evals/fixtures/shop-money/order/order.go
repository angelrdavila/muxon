// Package order turns carts into orders.
package order

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"

	"example.com/shop/cart"
	"example.com/shop/discount"
	"example.com/shop/tax"
)

// Totals are the amounts of an order.
type Totals struct {
	Subtotal float64 `json:"subtotal"`
	Discount float64 `json:"discount"`
	Tax      float64 `json:"tax"`
	Total    float64 `json:"total"`
}

// Order is a priced cart.
type Order struct {
	ID     string    `json:"id"`
	State  string    `json:"state"`
	Code   string    `json:"code,omitempty"`
	Cart   cart.Cart `json:"cart"`
	Totals Totals    `json:"totals"`
}

// New prices a cart for a state and an optional discount code.
func New(id, state, code string, c cart.Cart) (Order, error) {
	if len(c.Lines) == 0 {
		return Order{}, errors.New("the cart is empty")
	}
	percent, err := discount.ForCode(code)
	if err != nil {
		return Order{}, err
	}
	rate, err := tax.ForState(state)
	if err != nil {
		return Order{}, err
	}
	totals := Totals{Subtotal: c.Subtotal()}
	totals.Discount = totals.Subtotal * float64(percent) / 100
	discounted := totals.Subtotal - totals.Discount
	totals.Tax = tax.On(discounted, rate)
	totals.Total = discounted + totals.Tax
	return Order{ID: id, State: state, Code: code, Cart: c, Totals: totals}, nil
}

// Save writes an order as JSON.
func Save(w io.Writer, o Order) error {
	return json.NewEncoder(w).Encode(o)
}

// Load reads an order that Save wrote.
func Load(r io.Reader) (Order, error) {
	var o Order
	if err := json.NewDecoder(r).Decode(&o); err != nil {
		return Order{}, fmt.Errorf("load order: %w", err)
	}
	return o, nil
}
