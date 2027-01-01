package openai

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/angelrdavila/muxon/harness/internal/provider"
)

func TestListModels(t *testing.T) {
	tests := []struct {
		name    string
		status  int
		body    string
		want    string
		wantErr string
	}{
		{
			name:   "data",
			status: 200,
			body:   `{"data":[{"id":"qwen3-coder"},{"id":"kimi-k2.7-code"},{"id":"kimi-k2.7-code"}]}`,
			want:   "kimi-k2.7-code,qwen3-coder",
		},
		{
			name:   "models",
			status: 200,
			body:   `{"models":[{"name":"glm-5"}]}`,
			want:   "glm-5",
		},
		{
			name:   "type field",
			status: 200,
			body:   `{"data":[{"id":"a","type":"chat"},{"id":"b","type":"embedding"},{"id":"c","type":"model"},{"id":"d","type":"decision"}]}`,
			want:   "a:chat,b:embedding,c,d:decision",
		},
		{
			name:   "metadata tags",
			status: 200,
			body:   `{"data":[{"id":"a","metadata":{"tags":["reasoning","chat"]}},{"id":"b","metadata":{"tags":["embed"]}},{"id":"c","metadata":{"tags":["image-gen"]}},{"id":"d","metadata":null},{"id":"e","metadata":{"tags":["other"]}}]}`,
			want:   "a:chat,b:embedding,c:image,d,e",
		},
		{
			name:    "unauthorized",
			status:  401,
			body:    `{"error":{"message":"bad key"}}`,
			wantErr: "bad key",
		},
		{
			name:    "empty",
			status:  200,
			body:    `{"data":[]}`,
			wantErr: "empty",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var gotAuth string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				gotAuth = r.Header.Get("Authorization")
				if r.URL.Path != "/models" {
					t.Errorf("path = %s, want /models", r.URL.Path)
				}
				w.WriteHeader(tt.status)
				_, _ = w.Write([]byte(tt.body))
			}))
			defer srv.Close()
			c := NewClient(srv.URL, "sk-test")
			models, err := c.ListModels(context.Background())
			if tt.wantErr == "" && err != nil {
				t.Fatalf("ListModels() = %v, want nil", err)
			}
			if tt.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tt.wantErr)) {
				t.Fatalf("ListModels() = %v, want error containing %q", err, tt.wantErr)
			}
			got := make([]string, len(models))
			for i, info := range models {
				got[i] = info.ID
				if info.Kind != "" {
					got[i] += ":" + info.Kind
				}
			}
			if strings.Join(got, ",") != tt.want {
				t.Errorf("ListModels() = %v, want %v", got, tt.want)
			}
			if gotAuth != "Bearer sk-test" {
				t.Errorf("Authorization = %q, want Bearer sk-test", gotAuth)
			}
		})
	}
}

func TestWindowInModelList(t *testing.T) {
	t.Parallel()
	for entry, want := range map[string]provider.Window{
		`"max_model_len":40960`:   {Usable: 40960},
		`"context_window":8192`:   {Usable: 8192},
		`"context_length":131072`: {Usable: 131072},
		`"context_length":1000000,"top_provider":{"context_length":262144}`: {Usable: 262144},
		`"metadata":{"context_length":1000000,"tags":["chat"]}`:             {Usable: 1000000},
		`"limit":{"context":1000000,"output":384000}`:                       {Usable: 1000000},
		`"meta":{"n_ctx":8192,"n_ctx_train":131072}`:                        {Usable: 8192, Max: 131072},
		`"meta":{"n_ctx_train":131072}`:                                     {Max: 131072},
		`"max_context_length":262144,"loaded_context_length":4096`:          {Usable: 4096, Max: 262144},
		`"max_context_length":32768`:                                        {Max: 32768},
		`"zorp_tokens":5000`:                                                {},
		`"context_length":null,"max_model_len":0,"context_window":-1`:       {},
		`"context_length":"long","limit":7,"meta":[1],"top_provider":null`:  {},
		`"context_length":"8192","max_model_len":4096`:                      {Usable: 4096},
	} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = io.WriteString(w, `{"data":[{"id":"other","context_length":1},{"id":"zorp-1",`+entry+`}]}`)
		}))
		got, err := NewClient(server.URL, "k").ContextWindow(t.Context(), "zorp-1")
		if err != nil || got != want {
			t.Errorf("ContextWindow() = %+v, %v for %s, want %+v", got, err, entry, want)
		}
		if got, err := NewClient(server.URL, "k").ContextWindow(t.Context(), "unlisted"); err != nil || got != (provider.Window{}) {
			t.Errorf("ContextWindow() = %+v, %v for a model that is not listed", got, err)
		}
		server.Close()
	}
}
