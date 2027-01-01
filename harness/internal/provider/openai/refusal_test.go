package openai

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/angelrdavila/muxon/harness/internal/provider"
)

func TestServerRefusalIsNotRetried(t *testing.T) {
	tests := []struct {
		name, body string
		status     int
		calls      int
		refused    bool
	}{
		{"limit used up", `{"error":{"type":"muxon_server_error","message":"Your limit is used up."}}`, 429, 1, true},
		{"server's database is down", `{"error":{"type":"muxon_server_error","message":"x"}}`, 503, 3, false},
		{"busy model", `{"error":{"message":"overloaded"}}`, 429, 3, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			calls := 0
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				calls++
				w.WriteHeader(tt.status)
				_, _ = w.Write([]byte(tt.body))
			}))
			defer srv.Close()
			c := NewClient(srv.URL, "k")
			c.retryBackoff = time.Millisecond
			_, err := c.Complete(context.Background(), provider.Request{ModelID: "m"})
			var apiErr *provider.APIError
			refused := errors.As(err, &apiErr) && apiErr.Kind == provider.APIErrorRefused
			if err == nil || refused != tt.refused || calls != tt.calls {
				t.Errorf("Complete() = %v after %d calls, want refused %t after %d", err, calls, tt.refused, tt.calls)
			}
			if tt.refused && err.Error() != "Your limit is used up." {
				t.Errorf("message = %q", err)
			}
		})
	}
}
