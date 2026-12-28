// Package cart collects what a customer wants to buy.
package cart

import (
	"fmt"

	"example.com/shop/catalog"
)

// Line is one product and how many of it.
type Line struct {
	SKU       string  `json:"sku"`
	UnitPrice float64 `json:"unit_price"`
	Quantity  int     `json:"quantity"`
}

// Total is the price of the whole line.
func (l Line) Total() float64 {
	return l.UnitPrice * float64(l.Quantity)
}

// Cart is an ordered list of lines with one line per product.
type Cart struct {
	Lines []Line `json:"lines"`
}

// Add puts quantity of a product in the cart.
func (c *Cart) Add(p catalog.Product, quantity int) error {
	if quantity <= 0 {
		return fmt.Errorf("quantity of %s must be positive", p.SKU)
	}
	for i := range c.Lines {
		if c.Lines[i].SKU == p.SKU {
			c.Lines[i].Quantity += quantity
			return nil
		}
	}
	c.Lines = append(c.Lines, Line{SKU: p.SKU, UnitPrice: p.Price, Quantity: quantity})
	return nil
}

// Subtotal is the sum of the lines before discount and tax.
func (c Cart) Subtotal() float64 {
	var sum float64
	for _, l := range c.Lines {
		sum += l.Total()
	}
	return sum
}
