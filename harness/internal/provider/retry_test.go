package provider

import (
	"net/http"
	"testing"
	"time"
)

func TestRetryAfter(t *testing.T) {
	now := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)
	tests := []struct {
		header string
		want   time.Duration
	}{
		{"", 0},
		{"soon", 0},
		{"-1", 0},
		{"7", 7 * time.Second},
		{"0.5", 500 * time.Millisecond},
		{"86400", maxRetryAfter},
		{"NaN", 0},
		{now.Add(9 * time.Second).Format(http.TimeFormat), 9 * time.Second},
		{now.Add(-time.Hour).Format(http.TimeFormat), 0},
	}
	for _, tt := range tests {
		if got := RetryAfter(http.Header{"Retry-After": {tt.header}}, now); got != tt.want {
			t.Errorf("RetryAfter(%q) = %v, want %v", tt.header, got, tt.want)
		}
	}
}

func TestRetryableStatus(t *testing.T) {
	for code, want := range map[int]bool{400: false, 401: false, 402: false, 404: false, 422: false, 408: true, 409: true, 429: true, 500: true, 529: true} {
		if got := RetryableStatus(code); got != want {
			t.Errorf("RetryableStatus(%d) = %t", code, got)
		}
	}
}

func TestIsContextLength(t *testing.T) {
	tests := []struct {
		code int
		body string
		want bool
	}{
		{413, "", true},
		{400, `{"error":{"code":"context_length_exceeded"}}`, true},
		{400, "This model's maximum context length is 8192 tokens. However, you requested 9000 tokens", true},
		{400, "prompt is too long: 210000 tokens > 200000 maximum", true},
		{400, "the request exceeds the available context size, try increasing it", true},
		{422, "Input length 9001 exceeds the maximum allowed by zorp-server", true},
		{500, "input tokens exceed the configured limit", true},
		{400, "max_tokens is too large: 64000. This model supports at most 16384 completion tokens", false},
		{400, "Invalid schema for tool patch", false},
		{400, "Unsupported parameter: 'max_tokens'. Use 'max_completion_tokens' instead", false},
		{401, "the prompt is too long", false},
		{429, "Rate limit reached: too many input tokens per minute", false},
	}
	for _, tt := range tests {
		if got := IsContextLength(tt.code, tt.body); got != tt.want {
			t.Errorf("IsContextLength(%d, %q) = %t, want %t", tt.code, tt.body, got, tt.want)
		}
	}
}
