// Package app ties importing and statements together.
package app

import (
	"fmt"
	"os"
	"time"

	"example.com/billing/customer"
	"example.com/billing/importer"
	"example.com/billing/statement"
	"example.com/billing/store"
)

// App answers billing questions from a store and a customer directory.
type App struct {
	Store     *store.Store
	Customers customer.Directory
}

// ImportFile adds one export to the store and returns how many events were new.
func (a *App) ImportFile(path string) (int, error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	events, err := importer.ReadCSV(f)
	if err != nil {
		return 0, fmt.Errorf("%s: %w", path, err)
	}
	return a.Store.Add(events...), nil
}

// Statement builds one customer's statement for a month.
func (a *App) Statement(customerID string, year int, month time.Month) (statement.Statement, error) {
	c, err := a.Customers.Find(customerID)
	if err != nil {
		return statement.Statement{}, err
	}
	return statement.Build(c, year, month, a.Store.ForCustomer(customerID)), nil
}
