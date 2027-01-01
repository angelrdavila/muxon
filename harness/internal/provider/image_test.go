package provider_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/angelrdavila/muxon/harness/internal/provider"
	"github.com/angelrdavila/muxon/harness/internal/provider/anthropic"
	"github.com/angelrdavila/muxon/harness/internal/provider/ollama"
	"github.com/angelrdavila/muxon/harness/internal/provider/openai"
)

// protocols sends a request to a server that speaks each protocol.
var protocols = map[string]struct {
	client func(url string) provider.Provider
	reply  string
}{
	"openai chat": {
		func(url string) provider.Provider { return openai.NewClient(url, "k") },
		`{"choices":[{"message":{"content":"hi"},"finish_reason":"stop"}]}`,
	},
	"openai responses": {
		func(url string) provider.Provider {
			c := openai.NewClient(url, "k")
			c.ResponsesModels = []string{openai.AllModels}
			return c
		},
		`{"output":[{"type":"message","content":[{"type":"output_text","text":"hi"}]}]}`,
	},
	"anthropic": {
		func(url string) provider.Provider { return anthropic.NewClient(url, "k") },
		`{"id":"m","content":[{"type":"text","text":"hi"}],"stop_reason":"end_turn","usage":{"input_tokens":1,"output_tokens":2}}`,
	},
	"ollama": {
		func(url string) provider.Provider { return ollama.NewClient(url, 8192) },
		`{"message":{"role":"assistant","content":"hi"},"done_reason":"stop","prompt_eval_count":1,"eval_count":1}`,
	},
}

// sent returns what a client sends for a request.
func sent(t *testing.T, protocol string, req provider.Request) string {
	t.Helper()
	var body []byte
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ = io.ReadAll(r.Body)
		_, _ = io.WriteString(w, protocols[protocol].reply)
	}))
	defer server.Close()
	if _, err := protocols[protocol].client(server.URL).Complete(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	return string(body)
}

// conversation has a batch of two results. The first one can have a picture, and so can
// the message of the user after them.
func conversation(result, user []provider.Image) provider.Request {
	return provider.Request{
		ModelID: "zorp-1", MaxOutputTokens: 100,
		Tools: []provider.ToolDef{{Name: "look", Description: "Look", Parameters: json.RawMessage(`{"type":"object"}`)}},
		Messages: []provider.Message{
			{Role: "system", Content: "Rules"},
			{Role: "user", Content: "Look twice"},
			{Role: "assistant", ToolCalls: []provider.ToolCall{
				{ID: "a", Name: "look", Arguments: json.RawMessage(`{"n":1}`)}, {ID: "b", Name: "look", Arguments: json.RawMessage(`{"n":2}`)},
			}},
			{Role: "tool", ToolCallID: "a", Name: "look", Content: "First", Images: result},
			{Role: "tool", ToolCallID: "b", Name: "look", Content: "Second"},
			{Role: "user", Content: "Go on", Images: user},
		},
	}
}

var (
	picture = []provider.Image{{Path: "a.png", MediaType: "image/png", Width: 2, Height: 1, Data: []byte("PNG")}}
	noData  = []provider.Image{{Path: "a.png", MediaType: "image/png", Width: 2, Height: 1}}
)

// TestRequestWithoutPictures compares with what muxon sent before it knew pictures.
func TestRequestWithoutPictures(t *testing.T) {
	for protocol := range protocols {
		want, err := os.ReadFile(filepath.Join("testdata", strings.ReplaceAll(protocol, " ", "_")+".json"))
		if err != nil {
			t.Fatal(err)
		}
		for name, images := range map[string][]provider.Image{"none": nil, "without content": noData} {
			if diff := cmp.Diff(strings.TrimSpace(string(want)), sent(t, protocol, conversation(images, images))); diff != "" {
				t.Errorf("%s, pictures %s (-want +got):\n%s", protocol, name, diff)
			}
		}
	}
}

func TestRequestWithPictures(t *testing.T) {
	const (
		url  = `data:image/png;base64,UE5H`
		note = `The picture for the result of look above. It is part of that tool result, not a message from the user.`
	)
	for protocol, changes := range map[string][]string{
		"openai chat": {
			`{"role":"user","content":"Go on"}`,
			`{"role":"user","content":[{"type":"text","text":"` + note + `"},{"type":"image_url","image_url":{"url":"` + url + `"}}]},` +
				`{"role":"user","content":[{"type":"text","text":"Go on"},{"type":"image_url","image_url":{"url":"` + url + `"}}]}`,
		},
		"openai responses": {
			`"output":"First"`, `"output":[{"text":"First","type":"input_text"},{"image_url":"` + url + `","type":"input_image"}]`,
			`{"content":"Go on",`, `{"content":[{"text":"Go on","type":"input_text"},{"image_url":"` + url + `","type":"input_image"}],`,
		},
		"anthropic": {
			`"content":"First"`, `"content":[{"type":"text","text":"First"},{"type":"image","source":{"type":"base64","media_type":"image/png","data":"UE5H"}}]`,
			`,"cache_control":{"type":"ephemeral"}},{"type":"text","text":"Go on"}`, `},{"type":"text","text":"Go on","cache_control":{"type":"ephemeral"}},{"type":"image","source":{"type":"base64","media_type":"image/png","data":"UE5H"}}`,
		},
		"ollama": {
			`{"role":"user","content":"Go on"}`,
			`{"role":"user","content":"` + note + `","images":["UE5H"]},{"role":"user","content":"Go on","images":["UE5H"]}`,
		},
	} {
		plain := sent(t, protocol, conversation(nil, nil))
		if diff := cmp.Diff(strings.NewReplacer(changes...).Replace(plain), sent(t, protocol, conversation(picture, picture))); diff != "" {
			t.Errorf("%s (-want +got):\n%s", protocol, diff)
		}
	}
}

// TestPicturesOfTheLastResult checks a conversation that ends with a result, and one for a
// model without tools of its own, whose calls and results Anthropic gets as text.
func TestPicturesOfTheLastResult(t *testing.T) {
	req := conversation(picture, nil)
	req.Tools, req.Messages = nil, req.Messages[:4]
	req.Messages[2].ToolCalls = req.Messages[2].ToolCalls[:1]
	for protocol := range protocols {
		body := sent(t, protocol, req)
		if strings.Count(body, "UE5H") != 1 || strings.Index(body, "UE5H") < strings.Index(body, "First") {
			t.Errorf("%s: the picture does not follow its result:\n%s", protocol, body)
		}
	}
}

func TestSeesPictures(t *testing.T) {
	for protocol, test := range map[string]struct{ path, yes, no string }{
		"openai chat": {"/models", `{"data":[{"id":"zorp-1","modalities":{"input":["text","image"]}},{"id":"other"}]}`, `{"data":[{"id":"zorp-1"},{"id":"other","capabilities":["vision"]}]}`},
		"anthropic":   {"/v1/models/zorp-1", `{"id":"zorp-1","capabilities":{"image_input":{"supported":true}}}`, `{"id":"zorp-1"}`},
		"ollama":      {"/api/tags", `{"models":[{"name":"zorp-1","capabilities":["completion","vision"]}]}`, `{"models":[{"name":"zorp-1","capabilities":["completion"]},{"name":"b","capabilities":["completion","vision"]}]}`},
	} {
		for _, reply := range []struct {
			status int
			body   string
			sees   bool
		}{{200, test.yes, true}, {200, test.no, false}, {404, `{"error":"no such page"}`, false}, {200, `<html>`, false}} {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != test.path {
					t.Errorf("%s asks %s, not %s", protocol, r.URL.Path, test.path)
				}
				w.WriteHeader(reply.status)
				_, _ = io.WriteString(w, reply.body)
			}))
			reporter, ok := protocols[protocol].client(server.URL).(provider.VisionReporter)
			if !ok {
				t.Fatalf("%s can't be asked", protocol)
			}
			sees, err := reporter.SeesPictures(t.Context(), "zorp-1")
			server.Close()
			if failed := reply.status != 200 || reply.body == "<html>"; sees != reply.sees || failed != (err != nil) {
				t.Errorf("%s: SeesPictures() = %t, %v for %s", protocol, sees, err, reply.body)
			}
		}
	}
}

func TestContextWindowFromAnthropic(t *testing.T) {
	for _, reply := range []struct {
		status int
		body   string
		want   int
	}{{200, `{"id":"zorp-1","max_input_tokens":200000}`, 200000}, {200, `{"id":"zorp-1","max_input_tokens":null}`, 0}, {404, `{}`, 0}} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(reply.status)
			_, _ = io.WriteString(w, reply.body)
		}))
		got, err := anthropic.NewClient(server.URL, "k").ContextWindow(t.Context(), "zorp-1")
		server.Close()
		if got != (provider.Window{Usable: reply.want}) || (reply.status != 200) != (err != nil) {
			t.Errorf("ContextWindow() = %+v, %v for %s", got, err, reply.body)
		}
	}
}
