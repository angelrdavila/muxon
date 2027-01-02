package openai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/angelrdavila/muxon/harness/internal/provider"
)

const (
	plainReply = `{"id":"p","choices":[{"message":{"content":"plain"},"finish_reason":"stop"}],"usage":{"prompt_tokens":3,"completion_tokens":1}}`
	liveUsage  = `data: {"choices":[],"usage":{"prompt_tokens":3,"completion_tokens":1}}` + "\n\n"
	liveEnd    = `data: {"choices":[{"delta":{},"finish_reason":"stop"}]}` + "\n\n" + liveUsage + "data: [DONE]\n\n"
)

func livePiece(text string) string {
	return fmt.Sprintf("data: {\"choices\":[{\"delta\":{\"content\":%q}}]}\n\n", text)
}

// liveServer answers request n, from 0, with reply(n). It returns a client for it
// and the log of requests, "live" or "plain".
func liveServer(t *testing.T, reply func(n int, live bool, w http.ResponseWriter)) (*Client, *[]string) {
	t.Helper()
	var asked []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body chatRequest
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		kind := "plain"
		if body.Stream {
			kind = "live"
		}
		asked = append(asked, kind)
		reply(len(asked)-1, body.Stream, w)
	}))
	t.Cleanup(srv.Close)
	c := NewClient(srv.URL, "k")
	c.retryBackoff = time.Millisecond
	return c, &asked
}

// complete asks for a live reply and returns it with its pieces, such as
// "a|b|reset".
func complete(t *testing.T, c *Client) (provider.Response, string, error) {
	t.Helper()
	var pieces []string
	resp, err := c.Complete(t.Context(), provider.Request{ModelID: "m", OnDelta: func(d provider.Delta) {
		switch {
		case d.Reset:
			pieces = append(pieces, "reset")
		case d.Tool != "":
			pieces = append(pieces, "tool "+d.Tool)
		case d.Reasoning != "":
			pieces = append(pieces, "thinks "+d.Reasoning)
		default:
			pieces = append(pieces, d.Text)
		}
	}})
	return resp, strings.Join(pieces, "|"), err
}

func TestLiveToolCalls(t *testing.T) {
	for _, name := range []string{"openai_sse_tools.txt", "openai_sse_tools_loose.txt"} {
		t.Run(name, func(t *testing.T) {
			body, err := os.ReadFile(filepath.Join("..", "..", "..", "testdata", "provider", name))
			if err != nil {
				t.Fatal(err)
			}
			c, _ := liveServer(t, func(_ int, _ bool, w http.ResponseWriter) { _, _ = w.Write(body) })
			resp, pieces, err := complete(t, c)
			if err != nil {
				t.Fatal(err)
			}
			if want := "thinks Two files.|Reading |both.|tool read|tool search"; pieces != want {
				t.Errorf("pieces = %q, want %q", pieces, want)
			}
			if resp.Text != "Reading both." || resp.Reasoning != "Two files." || resp.FinishReason != "tool_calls" || resp.Usage.OutputTokens != 12 {
				t.Errorf("reply = %+v", resp)
			}
			want := []provider.ToolCall{
				{ID: "call_a", Name: "read", Arguments: json.RawMessage(`{"path":"a.go"}`)},
				{ID: "call_b", Name: "search", Arguments: json.RawMessage(`{"pattern":"zorp"}`)},
			}
			if len(resp.ToolCalls) != len(want) {
				t.Fatalf("calls = %+v", resp.ToolCalls)
			}
			for i, call := range resp.ToolCalls {
				if call.ID != want[i].ID || call.Name != want[i].Name || string(call.Arguments) != string(want[i].Arguments) {
					t.Errorf("call %d = %s %s %s, want %+v", i, call.ID, call.Name, call.Arguments, want[i])
				}
			}
		})
	}
}

func TestLiveReplyRecovers(t *testing.T) {
	tests := []struct {
		name   string
		reply  func(n int, live bool, w http.ResponseWriter)
		text   string
		pieces string
		asked  string
		// next is what the client asks for in a second call.
		next string
	}{
		{"cut connection", func(n int, _ bool, w http.ResponseWriter) {
			fmt.Fprint(w, livePiece("half"))
			if n > 0 {
				fmt.Fprint(w, livePiece(" done"), liveEnd)
			}
		}, "half done", "half|reset|half| done", "live live", "live"},
		{"error in the stream", func(n int, _ bool, w http.ResponseWriter) {
			if n == 0 {
				fmt.Fprint(w, livePiece("half"), `data: {"error":{"message":"zorp overloaded"}}`+"\n\n")
				return
			}
			fmt.Fprint(w, livePiece("whole"), liveEnd)
		}, "whole", "half|reset|whole", "live live", "live"},
		{"streams always break", func(_ int, live bool, w http.ResponseWriter) {
			if live {
				fmt.Fprint(w, livePiece("half"))
				return
			}
			fmt.Fprint(w, plainReply)
		}, "plain", "half|reset|half|reset", "live live plain", "live"},
		{"streaming refused", func(_ int, live bool, w http.ResponseWriter) {
			if live {
				w.WriteHeader(http.StatusUnprocessableEntity)
				fmt.Fprint(w, "zorp says no")
				return
			}
			fmt.Fprint(w, plainReply)
		}, "plain", "", "live plain", "plain"},
		{
			"wish for a stream ignored", func(_ int, _ bool, w http.ResponseWriter) { _, _ = fmt.Fprint(w, "\n", plainReply) },
			"plain", "plain", "live", "live",
		},
		{"no token counts in streams", func(_ int, live bool, w http.ResponseWriter) {
			if live {
				fmt.Fprint(w, livePiece("whole"), "data: [DONE]\n\n")
				return
			}
			fmt.Fprint(w, plainReply)
		}, "whole", "whole", "live", "plain"},
		{"no end mark", func(_ int, _ bool, w http.ResponseWriter) {
			fmt.Fprint(w, ": waiting\n\n", livePiece("whole"), liveUsage, `data:{"choices":[{"delta":{},"finish_reason":"stop"}]}`)
		}, "whole", "whole", "live", "live"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, asked := liveServer(t, tt.reply)
			resp, pieces, err := complete(t, c)
			if err != nil || resp.Text != tt.text || pieces != tt.pieces {
				t.Errorf("reply = %q, %v, pieces %q, want %q and %q", resp.Text, err, pieces, tt.text, tt.pieces)
			}
			if got := strings.Join(*asked, " "); got != tt.asked {
				t.Errorf("asked %q, want %q", got, tt.asked)
			}
			first := len(*asked)
			if _, _, err := complete(t, c); err != nil || (*asked)[first] != tt.next {
				t.Errorf("the second call asked %q, %v, want %q", (*asked)[first], err, tt.next)
			}
		})
	}
}

func TestServerWithoutTokenCountsStillStreams(t *testing.T) {
	c, asked := liveServer(t, func(_ int, live bool, w http.ResponseWriter) {
		if live {
			fmt.Fprint(w, livePiece("whole"), "data: [DONE]\n\n")
			return
		}
		fmt.Fprint(w, `{"choices":[{"message":{"content":"plain"},"finish_reason":"stop"}]}`)
	})
	for range 4 {
		if _, _, err := complete(t, c); err != nil {
			t.Fatal(err)
		}
	}
	if got := strings.Join(*asked, " "); got != "live plain live live" {
		t.Errorf("asked %q", got)
	}
}

func TestLiveErrorsKeepTheirReason(t *testing.T) {
	c, asked := liveServer(t, func(_ int, _ bool, w http.ResponseWriter) {
		w.WriteHeader(http.StatusUnauthorized)
		fmt.Fprint(w, "bad key")
	})
	var apiErr *provider.APIError
	if _, _, err := complete(t, c); !errors.As(err, &apiErr) || apiErr.StatusCode != http.StatusUnauthorized || len(*asked) != 1 {
		t.Errorf("a wrong key gives %v after %d requests", err, len(*asked))
	}
	c, _ = liveServer(t, func(_ int, _ bool, w http.ResponseWriter) {
		fmt.Fprint(w, `data: {"error":{"message":"prompt is too long: 9000 tokens"}}`+"\n\n")
	})
	if _, _, err := complete(t, c); !contextLength(err) {
		t.Errorf("a long prompt gives %v, want a context length error", err)
	}
}

func TestSilentStreamStops(t *testing.T) {
	c, asked := liveServer(t, func(_ int, live bool, w http.ResponseWriter) {
		if !live {
			fmt.Fprint(w, plainReply)
			return
		}
		for range 4 {
			fmt.Fprint(w, livePiece("slow "))
			w.(http.Flusher).Flush()
			time.Sleep(60 * time.Millisecond)
		}
		time.Sleep(400 * time.Millisecond)
	})
	c.HTTPClient.Timeout = 200 * time.Millisecond
	resp, pieces, err := complete(t, c)
	if err != nil || resp.Text != "plain" || !strings.HasPrefix(pieces, "slow |slow |slow |slow |reset") {
		t.Errorf("reply = %q, %v, pieces %q after %v", resp.Text, err, pieces, *asked)
	}
}

func TestLiveReplyStopsWithTheGoal(t *testing.T) {
	c, _ := liveServer(t, func(_ int, _ bool, w http.ResponseWriter) {
		fmt.Fprint(w, livePiece("half"))
		w.(http.Flusher).Flush()
		time.Sleep(300 * time.Millisecond)
	})
	ctx, cancel := context.WithCancel(t.Context())
	_, err := c.Complete(ctx, provider.Request{ModelID: "m", OnDelta: func(provider.Delta) { cancel() }})
	if !errors.Is(err, ctx.Err()) || ctx.Err() == nil {
		t.Errorf("Complete() = %v, want the cancelled context", err)
	}
}
