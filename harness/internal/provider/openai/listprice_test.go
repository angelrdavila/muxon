package openai

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/angelrdavila/muxon/harness/internal/provider"
)

// listOne returns what a list with one model says about it.
func listOne(t *testing.T, entry string) provider.ModelInfo {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintf(w, `{"data":[%s]}`, entry)
	}))
	t.Cleanup(srv.Close)
	models, err := NewClient(srv.URL, "k").ListModels(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return models[0]
}

func TestPriceInModelList(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, entry string
		want        *provider.Price
	}{
		{"for a million tokens with a cache and a limit", `{"id":"m","cost":{"text":{
			"input":{"price":2,"cache":{"read":0.2,"write":{"5m":2.5,"1h":4}},"overrides":[{"when":{"context":{"gt":200000}},"price":4}]},
			"output":{"price":10}}}}`, &provider.Price{Input: 2, Output: 10, CacheRead: 0.2, CacheWrite: 2.5, UpTo: 200000}},
		{
			"for one token", `{"id":"m","pricing":{"prompt":"0.00000002","completion":"0.00000015","input_cache_read":"0.00000001"}}`,
			&provider.Price{Input: 0.02, Output: 0.15, CacheRead: 0.01},
		},
		{
			"in the metadata", `{"id":"m","metadata":{"pricing":{"input_tokens":0.06,"output_tokens":0.36,"cache_read_tokens":0.01}}}`,
			&provider.Price{Input: 0.06, Output: 0.36, CacheRead: 0.01},
		},
		{"free", `{"id":"m","pricing":{"prompt":"0","completion":"0"}}`, &provider.Price{}},
		{"varies", `{"id":"m","pricing":{"prompt":"-1","completion":"-1"}}`, nil},
		{"half of it", `{"id":"m","pricing":{"prompt":"0.1"}}`, nil},
		{"a form that nobody knows", `{"id":"m","pricing":[1,2],"cost":"cheap"}`, nil},
		{"none", `{"id":"m"}`, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if diff := cmp.Diff(tt.want, listOne(t, tt.entry).Price); diff != "" {
				t.Errorf("price (-want +got):\n%s", diff)
			}
		})
	}
}

func TestToolsInModelList(t *testing.T) {
	t.Parallel()
	yes, no := true, false
	tests := []struct {
		name, entry string
		want        *bool
	}{
		{"capability", `{"id":"m","capabilities":{"tools":{"supported":true}}}`, &yes},
		{"no capability", `{"id":"m","capabilities":{"tools":{"supported":false}}}`, &no},
		{"parameter", `{"id":"m","supported_parameters":["tools","top_p"]}`, &yes},
		{"no parameter", `{"id":"m","supported_parameters":["top_p"]}`, &no},
		{"silent", `{"id":"m","capabilities":["completion"]}`, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if diff := cmp.Diff(tt.want, listOne(t, tt.entry).Tools); diff != "" {
				t.Errorf("tools (-want +got):\n%s", diff)
			}
		})
	}
}

func TestAPIInModelList(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, entry, api, address string
		nonChat                   bool
	}{
		{name: "the recommended one", entry: `{"id":"m","api":{"chat-completions":{"base_url":"https://z/chat"},"messages":{"base_url":"https://z/msg"}},"recommended_api":"messages"}`, api: "anthropic_messages", address: "https://z/msg"},
		{name: "recommends one that muxon does not speak", entry: `{"id":"m","api":{"blip":{},"chat-completions":{"base_url":"https://z/chat"}},"recommended_api":"blip"}`, api: "openai_chat", address: "https://z/chat"},
		{name: "only one that muxon does not speak", entry: `{"id":"m","type":"chat","api":{"blip":{}},"recommended_api":"blip"}`},
		{name: "realtime", entry: `{"id":"m","type":"realtime","api":{"blip":{}},"recommended_api":"blip"}`, nonChat: true},
		{name: "silent", entry: `{"id":"m"}`},
		{name: "another form", entry: `{"id":"m","api":"v2","recommended_api":["x"]}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := listOne(t, tt.entry)
			if got.API != tt.api || got.BaseURL != tt.address || got.NonChat() != tt.nonChat {
				t.Errorf("api %q at %q, non-chat %t, want %q at %q, %t", got.API, got.BaseURL, got.NonChat(), tt.api, tt.address, tt.nonChat)
			}
		})
	}
}
