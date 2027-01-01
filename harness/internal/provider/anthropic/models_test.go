package anthropic

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/angelrdavila/muxon/harness/internal/provider"
)

func TestListModels(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" || r.Header.Get("x-api-key") != "k" {
			http.Error(w, "no", http.StatusNotFound)
			return
		}
		if r.URL.Query().Get("after_id") == "" {
			fmt.Fprint(w, `{"data":[{"id":"zorp-2","max_input_tokens":200000,"capabilities":{"image_input":{"supported":true}}}],"has_more":true,"last_id":"zorp-2"}`)
			return
		}
		fmt.Fprint(w, `{"data":[{"id":"zorp-1"}],"has_more":false,"last_id":"zorp-1"}`)
	}))
	defer srv.Close()
	got, err := NewClient(srv.URL, "k").ListModels(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	want := []provider.ModelInfo{
		{ID: "zorp-1", Kind: provider.KindChat, Position: 1},
		{ID: "zorp-2", Kind: provider.KindChat, Vision: true, Window: provider.Window{Usable: 200000}},
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("ListModels (-want +got):\n%s", diff)
	}
}

func TestListModelsFails(t *testing.T) {
	t.Parallel()
	for name, answer := range map[string]http.HandlerFunc{
		"refused": func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusUnauthorized) },
		"empty":   func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, `{"data":[]}`) },
		"no list": func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, `<html>`) },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			srv := httptest.NewServer(answer)
			defer srv.Close()
			if models, err := NewClient(srv.URL, "k").ListModels(t.Context()); err == nil {
				t.Errorf("ListModels = %+v, want an error", models)
			}
		})
	}
}
