package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"example.com/shop/catalog"
)

func TestQuote(t *testing.T) {
	c, err := catalog.Load(strings.NewReader(`[{"sku":"mug","name":"Mug","price":12.5},{"sku":"pen","name":"Pen","price":2}]`))
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		body, want string
		status     int
	}{
		{`{"state":"OR","items":[{"sku":"mug","quantity":3}]}`, `"display":"$37.50"`, http.StatusOK},
		{`{"state":"OR","items":[{"sku":"mug","quantity":1}]}`, `"subtotal":12.50,`, http.StatusOK},
		{`{"state":"OR","items":[{"sku":"cup","quantity":1}]}`, "no product", http.StatusUnprocessableEntity},
		{`{"state":`, "", http.StatusBadRequest},
	} {
		w := httptest.NewRecorder()
		Handler(c).ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/quote", strings.NewReader(tt.body)))
		if w.Code != tt.status || !strings.Contains(w.Body.String(), tt.want) {
			t.Errorf("%s: %d %s", tt.body, w.Code, w.Body)
		}
	}
}
