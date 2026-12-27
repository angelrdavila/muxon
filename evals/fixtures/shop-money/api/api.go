// Package api serves quotes over HTTP.
package api

import (
	"encoding/json"
	"fmt"
	"net/http"

	"example.com/shop/cart"
	"example.com/shop/catalog"
	"example.com/shop/order"
)

type quoteRequest struct {
	State string `json:"state"`
	Code  string `json:"code"`
	Items []struct {
		SKU      string `json:"sku"`
		Quantity int    `json:"quantity"`
	} `json:"items"`
}

type quoteResponse struct {
	Totals  order.Totals `json:"totals"`
	Display string       `json:"display"`
}

// Handler answers POST /quote with the price of a list of items.
func Handler(c *catalog.Catalog) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /quote", func(w http.ResponseWriter, r *http.Request) {
		var req quoteRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		o, err := price(c, req)
		if err != nil {
			http.Error(w, err.Error(), http.StatusUnprocessableEntity)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(quoteResponse{
			Totals:  o.Totals,
			Display: fmt.Sprintf("$%.2f", o.Totals.Total),
		})
	})
	return mux
}

func price(c *catalog.Catalog, req quoteRequest) (order.Order, error) {
	var basket cart.Cart
	for _, item := range req.Items {
		p, err := c.Find(item.SKU)
		if err != nil {
			return order.Order{}, err
		}
		if err := basket.Add(p, item.Quantity); err != nil {
			return order.Order{}, err
		}
	}
	return order.New("quote", req.State, req.Code, basket)
}
