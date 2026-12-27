package api_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"example.com/shop/api"
	"example.com/shop/catalog"
	"example.com/shop/money"
)

func TestHiddenQuote(t *testing.T) {
	c, err := catalog.New(catalog.Product{SKU: "a", Price: money.Cents(1999)}, catalog.Product{SKU: "b", Price: 5})
	if err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	body := `{"state":"TX","code":"SPRING15","items":[{"sku":"a","quantity":3},{"sku":"b","quantity":1}]}`
	api.Handler(c).ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/quote", strings.NewReader(body)))
	want := `{"totals":{"subtotal":60.02,"discount":9.00,"tax":4.21,"total":55.23},"display":"$55.23"}`
	if got := strings.TrimSpace(w.Body.String()); got != want {
		t.Errorf("quote = %s, want %s", got, want)
	}
	if _, err := catalog.New(catalog.Product{SKU: "x", Price: -1}); err == nil {
		t.Error("negative price accepted")
	}
}
