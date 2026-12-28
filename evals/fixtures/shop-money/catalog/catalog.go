// Package catalog holds the products that we sell.
package catalog

import (
	"encoding/json"
	"fmt"
	"io"
)

// Product is one thing that we sell.
type Product struct {
	SKU   string  `json:"sku"`
	Name  string  `json:"name"`
	Price float64 `json:"price"`
}

// Catalog finds products by SKU.
type Catalog struct {
	products map[string]Product
}

// New builds a catalog. SKUs must be unique and prices must not be negative.
func New(products ...Product) (*Catalog, error) {
	c := &Catalog{products: map[string]Product{}}
	for _, p := range products {
		if _, exists := c.products[p.SKU]; exists {
			return nil, fmt.Errorf("product %s is listed twice", p.SKU)
		}
		if p.Price < 0 {
			return nil, fmt.Errorf("product %s has a negative price", p.SKU)
		}
		c.products[p.SKU] = p
	}
	return c, nil
}

// Load reads a JSON list of products.
func Load(r io.Reader) (*Catalog, error) {
	var products []Product
	if err := json.NewDecoder(r).Decode(&products); err != nil {
		return nil, fmt.Errorf("load catalog: %w", err)
	}
	return New(products...)
}

// Find returns the product with the SKU.
func (c *Catalog) Find(sku string) (Product, error) {
	p, ok := c.products[sku]
	if !ok {
		return Product{}, fmt.Errorf("no product %q", sku)
	}
	return p, nil
}
