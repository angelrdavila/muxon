package openai

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/angelrdavila/muxon/harness/internal/provider"
)

// formatServer accepts only the formats that fail does not answer. It notes the format of
// each request, with "~" before it when the reply was to be streamed.
func formatServer(t *testing.T, fail func(w http.ResponseWriter, format string, stream bool) bool) (*Client, *[]string) {
	t.Helper()
	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req chatRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
		}
		format := "none"
		if req.ResponseFormat != nil {
			format = req.ResponseFormat.Type
		}
		mark := ""
		if req.Stream {
			mark = "~"
		}
		got = append(got, mark+format)
		switch {
		case fail(w, format, req.Stream):
		case req.Stream:
			_, _ = io.WriteString(w, `data: {"choices":[{"delta":{"content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":1}}`+"\n\ndata: [DONE]\n\n")
		default:
			_, _ = io.WriteString(w, `{"choices":[{"message":{"content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":1}}`)
		}
	}))
	t.Cleanup(srv.Close)
	client := NewClient(srv.URL, "k")
	client.retryBackoff = time.Millisecond
	return client, &got
}

func status(code int, body string) func(http.ResponseWriter, string, bool) bool {
	return func(w http.ResponseWriter, format string, _ bool) bool {
		if format != "none" {
			w.WriteHeader(code)
			_, _ = io.WriteString(w, body)
		}
		return format != "none"
	}
}

var schemaFormat = provider.ResponseFormat{Kind: provider.FormatJSONSchema, Schema: map[string]any{"type": "object"}, Name: "n"}

func TestFormatIsLoosenedWhenTheServerFails(t *testing.T) {
	inStream := func(w http.ResponseWriter, format string, stream bool) bool {
		if format == "none" {
			return false
		}
		if stream {
			_, _ = io.WriteString(w, `data: {"error":{"message":"zorp"}}`+"\n\n")
		} else {
			http.Error(w, `{"error":{"message":"zorp"}}`, http.StatusBadGateway)
		}
		return true
	}
	for name, test := range map[string]struct {
		fail   func(http.ResponseWriter, string, bool) bool
		stream bool
		calls  [][]string
	}{
		"in the stream": {inStream, true, [][]string{
			{"~json_schema", "~json_object", "none"}, {"~json_schema", "~json_object", "none"}, {"~none"},
		}},
		"bad gateway": {status(502, "zorp"), false, [][]string{
			{"json_schema", "json_object", "none"}, {"json_schema", "json_object", "none"}, {"none"},
		}},
		"internal error": {status(500, "zorp"), false, [][]string{
			{"json_schema", "json_object", "none"}, {"json_schema", "json_object", "none"}, {"none"},
		}},
		"names the format": {status(400, "no response_format here"), false, [][]string{
			{"json_schema", "json_object", "none"}, {"none"},
		}},
		"unprocessable": {status(422, "bad json_schema"), false, [][]string{
			{"json_schema", "json_object", "none"}, {"none"},
		}},
		"refuses without a reason": {status(400, "zorp"), false, [][]string{
			{"json_schema", "none"}, {"json_schema", "none"}, {"json_object", "none"}, {"json_object", "none"}, {"none"},
		}},
		"takes only objects": {func(w http.ResponseWriter, format string, _ bool) bool {
			return format == "json_schema" && status(500, "zorp")(w, format, false)
		}, false, [][]string{{"json_schema", "json_object"}, {"json_schema", "json_object"}, {"json_object"}}},
	} {
		t.Run(name, func(t *testing.T) {
			client, got := formatServer(t, test.fail)
			for i, want := range test.calls {
				*got = nil
				req := provider.Request{ModelID: "m", ResponseFormat: schemaFormat, Messages: []provider.Message{{Role: "user", Content: "x"}}}
				if test.stream {
					req.OnDelta = func(provider.Delta) {}
				}
				resp, err := client.Complete(t.Context(), req)
				if err != nil || resp.Text != "ok" {
					t.Fatalf("call %d: %+v, %v", i, resp, err)
				}
				if !slices.Equal(*got, want) {
					t.Errorf("call %d sent %q, want %q", i, *got, want)
				}
			}
		})
	}
}

func TestFormatIsKeptForOtherFailures(t *testing.T) {
	for _, test := range []struct {
		code int
		body string
		want int
	}{
		{401, "zorp", 1},
		{403, "zorp", 1},
		{404, "zorp", 1},
		{429, "zorp", 3},
		{503, "zorp", 3},
		{504, "zorp", 3},
		{400, "maximum context length exceeded by the prompt", 1},
	} {
		t.Run(fmt.Sprint(test.code, " ", test.body), func(t *testing.T) {
			client, got := formatServer(t, func(w http.ResponseWriter, format string, stream bool) bool {
				http.Error(w, test.body, test.code)
				return true
			})
			_, err := client.Complete(t.Context(), provider.Request{ModelID: "m", ResponseFormat: schemaFormat})
			if err == nil || !strings.Contains(err.Error(), test.body) {
				t.Errorf("Complete() = %v", err)
			}
			if want := slices.Repeat([]string{"json_schema"}, test.want); !slices.Equal(*got, want) {
				t.Errorf("sent %q, want %q", *got, want)
			}
		})
	}
}

func TestFormatIsNotBlamedWhenLooserFailsToo(t *testing.T) {
	down := true
	client, got := formatServer(t, func(w http.ResponseWriter, _ string, _ bool) bool {
		if down {
			http.Error(w, "zorp", http.StatusInternalServerError)
		}
		return down
	})
	req := provider.Request{ModelID: "m", ResponseFormat: schemaFormat}
	for range 3 {
		if _, err := client.Complete(t.Context(), req); err == nil {
			t.Fatal("a failing server answered")
		}
	}
	down, *got = false, nil
	if _, err := client.Complete(t.Context(), req); err != nil || !slices.Equal(*got, []string{"json_schema"}) {
		t.Errorf("after the outage it sent %q, %v", *got, err)
	}
}
