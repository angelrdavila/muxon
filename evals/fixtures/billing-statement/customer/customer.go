// Package customer holds the customer directory.
package customer

import (
	"fmt"
	"time"
)

// Customer is someone we bill.
type Customer struct {
	ID               string
	Name             string
	UTCOffsetMinutes int
}

// Location returns the customer's time zone.
func (c Customer) Location() *time.Location {
	return time.FixedZone(c.ID, c.UTCOffsetMinutes*60)
}

// Directory looks customers up by id.
type Directory map[string]Customer

// NewDirectory builds a directory from a list.
func NewDirectory(customers ...Customer) Directory {
	d := Directory{}
	for _, c := range customers {
		d[c.ID] = c
	}
	return d
}

// Find returns the customer with the id.
func (d Directory) Find(id string) (Customer, error) {
	c, ok := d[id]
	if !ok {
		return Customer{}, fmt.Errorf("unknown customer %q", id)
	}
	return c, nil
}
