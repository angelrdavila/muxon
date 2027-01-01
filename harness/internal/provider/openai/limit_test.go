package openai

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"github.com/angelrdavila/muxon/harness/internal/provider"
)

const chatOK = `{"choices":[{"message":{"content":"hi"},"finish_reason":"stop"}]}`

type chatServer struct {
	bodies []map[string]any
	reply  func(n int, body map[string]any) (code int, text string)
	header http.Header
}

func (s *chatServer) client(t *testing.T) *Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		s.bodies = append(s.bodies, body)
		code, text := s.reply(len(s.bodies), body)
		for k, v := range s.header {
			w.Header()[k] = v
		}
		w.WriteHeader(code)
		_, _ = w.Write([]byte(text))
	}))
	t.Cleanup(srv.Close)
	c := NewClient(srv.URL, "k")
	c.retryBackoff = time.Millisecond
	return c
}

func (s *chatServer) limits() []string {
	var out []string
	for _, body := range s.bodies {
		name := "none"
		for _, field := range []string{"max_tokens", "max_completion_tokens"} {
			if _, ok := body[field]; ok {
				name = field
			}
		}
		out = append(out, name)
	}
	return out
}

func chatRequestOf(maxOutput int) provider.Request {
	return provider.Request{ModelID: "zorp-1", MaxOutputTokens: maxOutput, Messages: []provider.Message{{Role: "user", Content: "hi"}}}
}

func TestOutputLimitField(t *testing.T) {
	tests := []struct {
		name    string
		refuses []string
		message string
		want    []string
	}{
		{"accepted", nil, "", []string{"max_tokens", "max_tokens"}},
		{"successor", []string{"max_tokens"}, "Unsupported parameter: 'max_tokens'", []string{"max_tokens", "max_completion_tokens", "max_completion_tokens"}},
		{"neither", []string{"max_tokens", "max_completion_tokens"}, "unknown field max_tokens or max_completion_tokens", []string{"max_tokens", "max_completion_tokens", "none", "none"}},
		{"no room next to the prompt", []string{"max_tokens", "max_completion_tokens"}, "'max_tokens' is too large: maximum context length is 100 tokens", []string{"max_tokens", "max_completion_tokens", "none", "max_tokens", "max_completion_tokens", "none"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := &chatServer{reply: func(_ int, body map[string]any) (int, string) {
				for _, field := range tt.refuses {
					if _, ok := body[field]; ok {
						return http.StatusBadRequest, tt.message
					}
				}
				return http.StatusOK, chatOK
			}}
			c := s.client(t)
			for range 2 {
				if _, err := c.Complete(context.Background(), chatRequestOf(50)); err != nil {
					t.Fatal(err)
				}
			}
			if got := s.limits(); !slices.Equal(got, tt.want) {
				t.Errorf("limits sent = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestRefusedNumberKeepsTheField(t *testing.T) {
	s := &chatServer{reply: func(_ int, body map[string]any) (int, string) {
		if n, _ := body["max_tokens"].(float64); n > 100 {
			return http.StatusBadRequest, "max_tokens must be at most 100"
		}
		return http.StatusOK, chatOK
	}}
	c := s.client(t)
	for _, tt := range []struct {
		limit  int
		wantOK bool
	}{{50, true}, {200, false}, {50, true}} {
		if _, err := c.Complete(context.Background(), chatRequestOf(tt.limit)); (err == nil) != tt.wantOK {
			t.Errorf("limit %d: error = %v, want ok %t", tt.limit, err, tt.wantOK)
		}
	}
	if got, want := s.limits(), []string{"max_tokens", "max_tokens", "max_tokens"}; !slices.Equal(got, want) {
		t.Errorf("limits sent = %v, want %v", got, want)
	}
}

func TestRetriesOnlyWhatCanSucceed(t *testing.T) {
	tests := []struct {
		name  string
		code  int
		body  string
		calls int
		kind  provider.APIErrorKind
	}{
		{"wrong key", http.StatusUnauthorized, "bad key", 1, ""},
		{"unknown model", http.StatusNotFound, "no such model", 1, ""},
		{"too long", http.StatusBadRequest, "prompt is too long", 1, provider.APIErrorContextLength},
		{"too long as a server error", http.StatusInternalServerError, "input length exceeds the context size", 1, provider.APIErrorContextLength},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := &chatServer{reply: func(int, map[string]any) (int, string) { return tt.code, tt.body }}
			_, err := s.client(t).Complete(context.Background(), chatRequestOf(0))
			var apiErr *provider.APIError
			if !errors.As(err, &apiErr) || apiErr.Kind != tt.kind || apiErr.StatusCode != tt.code {
				t.Errorf("error = %v, want status %d kind %q", err, tt.code, tt.kind)
			}
			if len(s.bodies) != tt.calls {
				t.Errorf("calls = %d, want %d", len(s.bodies), tt.calls)
			}
		})
	}
}

func TestRetryWaitsAsAsked(t *testing.T) {
	s := &chatServer{
		header: http.Header{"Retry-After": {"0.3"}},
		reply: func(n int, _ map[string]any) (int, string) {
			if n == 1 {
				return http.StatusTooManyRequests, "slow down"
			}
			return http.StatusOK, chatOK
		},
	}
	started := time.Now()
	if _, err := s.client(t).Complete(context.Background(), chatRequestOf(0)); err != nil {
		t.Fatal(err)
	}
	if took := time.Since(started); took < 300*time.Millisecond || len(s.bodies) != 2 {
		t.Errorf("waited %v with %d calls, want at least 300ms and 2", took, len(s.bodies))
	}
}

func TestResponsesReportsCutOffReply(t *testing.T) {
	s := &chatServer{reply: func(int, map[string]any) (int, string) {
		return http.StatusOK, `{"status":"incomplete","incomplete_details":{"reason":"max_output_tokens"},"output":[]}`
	}}
	c := s.client(t)
	c.ResponsesModels = []string{AllModels}
	resp, err := c.Complete(context.Background(), chatRequestOf(50))
	if err != nil || resp.FinishReason != "length" {
		t.Errorf("Complete() = %+v, %v, want finish reason length", resp, err)
	}
}
