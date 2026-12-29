package openai

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

func TestPing(t *testing.T) {
	tests := []struct {
		name    string
		status  int
		body    string
		wantErr string
	}{
		{name: "ok", status: 200, body: `{"choices":[{"message":{"content":"OK"}}]}`},
		{name: "bad key", status: 401, body: `{"error":{"message":"Invalid API key."}}`, wantErr: "Invalid API key."},
		{name: "plain body", status: 500, body: `upstream down`, wantErr: "upstream down"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var gotAuth, gotSession string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				gotAuth = r.Header.Get("Authorization")
				gotSession = r.Header.Get("x-opencode-session")
				w.WriteHeader(tt.status)
				_, _ = w.Write([]byte(tt.body))
			}))
			defer srv.Close()
			c := NewClient(srv.URL, "sk-test")
			c.Headers = map[string]string{"x-opencode-session": "s1"}
			err := c.Ping(context.Background(), "kimi-k2.7-code")
			if tt.wantErr == "" && err != nil {
				t.Fatalf("Ping() = %v, want nil", err)
			}
			if tt.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tt.wantErr)) {
				t.Fatalf("Ping() = %v, want error containing %q", err, tt.wantErr)
			}
			if gotAuth != "Bearer sk-test" || gotSession != "s1" {
				t.Errorf("Ping() headers auth=%q session=%q, want Bearer sk-test and s1", gotAuth, gotSession)
			}
		})
	}
}

func TestPingFitsTheModel(t *testing.T) {
	for _, tt := range []struct {
		name, model string
		wantPaths   []string
	}{
		{name: "refuses max_tokens", model: "strict", wantPaths: []string{"/chat/completions", "/chat/completions"}},
		{name: "responses only", model: "new-1", wantPaths: []string{"/responses"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var paths []string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				paths = append(paths, r.URL.Path)
				body, _ := io.ReadAll(r.Body)
				if strings.Contains(string(body), `"max_tokens"`) {
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				_, _ = w.Write([]byte(`{"output":[{"type":"message","content":[{"type":"output_text","text":"OK"}]}]}`))
			}))
			defer srv.Close()
			c := NewClient(srv.URL, "k")
			c.ResponsesModels = []string{"new-*"}
			if err := c.Ping(context.Background(), tt.model); err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(paths, tt.wantPaths) {
				t.Errorf("paths = %q, want %q", paths, tt.wantPaths)
			}
		})
	}
}
