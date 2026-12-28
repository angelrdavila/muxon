package anthropic

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/PLACEHOLDER/muxon/harness/internal/provider"
)

const okBody = `{"id":"msg_1","content":[{"type":"text","text":"hi"}],"stop_reason":"end_turn","usage":{"input_tokens":1,"output_tokens":2}}`

type reply struct {
	status int
	body   string
}

type fakeAPI struct {
	replies []reply
	bodies  [][]byte
	headers []http.Header
}

func (f *fakeAPI) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	next := f.replies[min(len(f.bodies), len(f.replies)-1)]
	f.bodies = append(f.bodies, body)
	f.headers = append(f.headers, r.Header.Clone())
	w.Header().Set("Request-Id", "req_1")
	w.WriteHeader(next.status)
	_, _ = io.WriteString(w, next.body)
}

func newTestClient(t *testing.T, replies ...reply) (*Client, *fakeAPI) {
	t.Helper()
	api := &fakeAPI{replies: replies}
	srv := httptest.NewServer(api)
	t.Cleanup(srv.Close)
	client := NewClient(srv.URL+"/", "test-key")
	client.retryBackoff = time.Millisecond
	return client, api
}

type callLog struct {
	records []provider.CallRecord
	err     error
}

func (l *callLog) RecordCall(record provider.CallRecord) error {
	l.records = append(l.records, record)
	return l.err
}

func recordedRequest(log *callLog) provider.Request {
	return provider.Request{
		ModelID:      "claude-test",
		Messages:     []provider.Message{{Role: "user", Content: "hello"}},
		Call:         provider.CallIdentity{RequestID: "r", CellID: "c", Role: "worker", CallID: "1"},
		CallRecorder: log,
	}
}

func decodeSent(t *testing.T, body []byte) messagesRequest {
	t.Helper()
	var sent messagesRequest
	if err := json.Unmarshal(body, &sent); err != nil {
		t.Fatalf("decode request: %v", err)
	}
	return sent
}

func TestCompleteEncodesToolHistory(t *testing.T) {
	client, api := newTestClient(t, reply{200, okBody})
	_, err := client.Complete(context.Background(), provider.Request{
		ModelID:         "claude-test",
		MaxOutputTokens: 512,
		Tools:           []provider.ToolDef{{Name: "read", Description: "Read a file", Parameters: json.RawMessage(`{"type":"object"}`)}},
		Messages: []provider.Message{
			{Role: "system", Content: "rules"},
			{Role: "user", Content: "fix it"},
			{Role: "assistant", ToolCalls: []provider.ToolCall{
				{ID: "functions.read:0", Name: "read", Arguments: json.RawMessage(`{"path":"a.go"}`)},
				{ID: "functions.read:1", Name: "read", Arguments: json.RawMessage(`not json`)},
			}},
			{Role: "tool", ToolCallID: "functions.read:0", Name: "read", Content: "package a"},
			{Role: "tool", ToolCallID: "functions.read:1", Name: "read", Content: "bad arguments"},
			{Role: "user", Content: "Tool rounds: 1/40"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	cached := &cacheControl{Type: "ephemeral"}
	want := messagesRequest{
		Model:     "claude-test",
		MaxTokens: 512,
		System:    []block{{Type: "text", Text: "rules", CacheControl: cached}},
		Tools:     []tool{{Name: "read", Description: "Read a file", InputSchema: json.RawMessage(`{"type":"object"}`)}},
		Messages: []message{
			{Role: "user", Content: []block{{Type: "text", Text: "fix it"}}},
			{Role: "assistant", Content: []block{
				{Type: "tool_use", ID: "call_1", Name: "read", Input: json.RawMessage(`{"path":"a.go"}`)},
				{Type: "tool_use", ID: "call_2", Name: "read", Input: json.RawMessage(`{}`)},
			}},
			{Role: "user", Content: []block{
				{Type: "tool_result", ToolUseID: "call_1", Content: "package a"},
				{Type: "tool_result", ToolUseID: "call_2", Content: "bad arguments", CacheControl: cached},
				{Type: "text", Text: "Tool rounds: 1/40"},
			}},
		},
	}
	if diff := cmp.Diff(want, decodeSent(t, api.bodies[0])); diff != "" {
		t.Fatalf("request (-want +got):\n%s", diff)
	}
	if got := api.headers[0].Get("X-Api-Key"); got != "test-key" {
		t.Errorf("X-Api-Key = %q", got)
	}
	if got := api.headers[0].Get("Anthropic-Version"); got != apiVersion {
		t.Errorf("Anthropic-Version = %q, want %q", got, apiVersion)
	}
}

func TestCompleteRenumbersRepeatedToolCallIDs(t *testing.T) {
	client, api := newTestClient(t, reply{200, okBody})
	call := []provider.ToolCall{{ID: "salvaged", Name: "read", Arguments: json.RawMessage(`{}`)}}
	_, err := client.Complete(context.Background(), provider.Request{
		ModelID: "claude-test",
		Tools:   []provider.ToolDef{{Name: "read"}},
		Messages: []provider.Message{
			{Role: "user", Content: "go"},
			{Role: "assistant", ToolCalls: call},
			{Role: "tool", ToolCallID: "salvaged", Name: "read", Content: "one"},
			{Role: "assistant", ToolCalls: call},
			{Role: "tool", ToolCallID: "salvaged", Name: "read", Content: "two"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	sent := decodeSent(t, api.bodies[0])
	if first, second := sent.Messages[2].Content[0], sent.Messages[4].Content[0]; first.ToolUseID != "call_1" || second.ToolUseID != "call_2" {
		t.Fatalf("tool result ids = %q, %q", first.ToolUseID, second.ToolUseID)
	}
}

func TestCompleteWithoutToolsSendsToolHistoryAsText(t *testing.T) {
	client, api := newTestClient(t, reply{200, okBody})
	_, err := client.Complete(context.Background(), provider.Request{
		ModelID: "claude-test",
		Messages: []provider.Message{
			{Role: "assistant", ToolCalls: []provider.ToolCall{{ID: "1", Name: "read", Arguments: json.RawMessage(`{"path":"a.go"}`)}}},
			{Role: "tool", ToolCallID: "1", Name: "read", Content: "package a"},
			{Role: "user", Content: "Summarize."},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	sent := decodeSent(t, api.bodies[0])
	if sent.MaxTokens != defaultMaxTokens {
		t.Errorf("max_tokens = %d, want %d", sent.MaxTokens, defaultMaxTokens)
	}
	if sent.Messages[0].Role != "user" {
		t.Errorf("first role = %q, want user", sent.Messages[0].Role)
	}
	for _, msg := range sent.Messages {
		for _, b := range msg.Content {
			if b.Type != "text" {
				t.Errorf("block type = %q, want text", b.Type)
			}
		}
	}
	if !strings.Contains(string(api.bodies[0]), "package a") {
		t.Error("tool result text was dropped")
	}
}

func TestCompleteDecodesToolUse(t *testing.T) {
	client, _ := newTestClient(t, reply{200, `{
		"id":"msg_1",
		"content":[
			{"type":"thinking","thinking":"","signature":"sig"},
			{"type":"text","text":"Reading."},
			{"type":"tool_use","id":"toolu_1","name":"read","input":{"path":"a.go"}}
		],
		"stop_reason":"tool_use",
		"usage":{"input_tokens":10,"output_tokens":5,"cache_read_input_tokens":100,"cache_creation_input_tokens":20}
	}`})
	log := &callLog{}
	got, err := client.Complete(context.Background(), recordedRequest(log))
	if err != nil {
		t.Fatal(err)
	}
	want := provider.Response{
		Text:         "Reading.",
		ToolCalls:    []provider.ToolCall{{ID: "toolu_1", Name: "read", Arguments: json.RawMessage(`{"path":"a.go"}`)}},
		FinishReason: "tool_calls",
		ResponseID:   "msg_1",
		Usage: provider.Usage{
			InputTokens: 130, OutputTokens: 5, CachedTokens: 100, CacheWriteTokens: 20,
			Present: true, Complete: true,
			Fields: provider.UsageFields{InputTokens: true, OutputTokens: true, CachedTokens: true, CacheWriteTokens: true},
		},
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Fatalf("response (-want +got):\n%s", diff)
	}
	if len(log.records) != 1 {
		t.Fatalf("records = %d, want 1", len(log.records))
	}
	record := log.records[0]
	if record.Outcome != provider.CallOutcomeSuccess || record.StatusCode != 200 || record.ProviderRequestID != "req_1" || record.API != apiName {
		t.Errorf("record = %+v", record)
	}
	if diff := cmp.Diff(want.Usage, record.Usage); diff != "" {
		t.Errorf("record usage (-want +got):\n%s", diff)
	}
}

func TestCompleteStopReasons(t *testing.T) {
	tests := []struct {
		reason     string
		wantFinish string
		wantErr    bool
		wantKind   provider.APIErrorKind
	}{
		{reason: "end_turn", wantFinish: "stop"},
		{reason: "stop_sequence", wantFinish: "stop"},
		{reason: "max_tokens", wantFinish: "length"},
		{reason: "refusal", wantFinish: "refusal", wantErr: true},
		{reason: "schema_enforcement_failed", wantFinish: "schema_enforcement_failed", wantErr: true},
		{
			reason: "model_context_window_exceeded", wantFinish: "model_context_window_exceeded",
			wantErr: true, wantKind: provider.APIErrorContextLength,
		},
	}
	for _, tt := range tests {
		t.Run(tt.reason, func(t *testing.T) {
			client, api := newTestClient(t, reply{200, `{"id":"m","content":[{"type":"tool_use","id":"t","name":"read","input":{}}],"stop_reason":"` + tt.reason + `","usage":{"input_tokens":1,"output_tokens":1}}`})
			log := &callLog{}
			got, err := client.Complete(context.Background(), recordedRequest(log))
			if len(got.ToolCalls) != 0 {
				t.Errorf("tool calls = %d, want none unless stop_reason is tool_use", len(got.ToolCalls))
			}
			if got.FinishReason != tt.wantFinish {
				t.Errorf("finish reason = %q, want %q", got.FinishReason, tt.wantFinish)
			}
			if len(api.bodies) != 1 {
				t.Errorf("requests = %d, want 1", len(api.bodies))
			}
			if !log.records[0].Usage.Complete {
				t.Error("usage was not recorded")
			}
			var apiErr *provider.APIError
			if isAPIErr := errors.As(err, &apiErr); isAPIErr != tt.wantErr {
				t.Fatalf("error = %v, want API error %t", err, tt.wantErr)
			}
			if tt.wantErr && apiErr.Kind != tt.wantKind {
				t.Errorf("kind = %q, want %q", apiErr.Kind, tt.wantKind)
			}
		})
	}
}

func TestCompleteRetriesOnlyTransientStatus(t *testing.T) {
	overloaded := reply{529, `{"type":"error","error":{"type":"overloaded_error","message":"busy"}}`}
	tests := []struct {
		name         string
		replies      []reply
		wantRequests int
		wantStatus   int
		wantKind     provider.APIErrorKind
	}{
		{name: "recovers", replies: []reply{overloaded, {200, okBody}}, wantRequests: 2},
		{name: "gives up", replies: []reply{overloaded}, wantRequests: maxAttempts, wantStatus: 529},
		{name: "bad key", replies: []reply{{401, `{"type":"error","error":{"type":"authentication_error","message":"no"}}`}}, wantRequests: 1, wantStatus: 401},
		{name: "too large", replies: []reply{{413, `oops`}}, wantRequests: 1, wantStatus: 413, wantKind: provider.APIErrorContextLength},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			client, api := newTestClient(t, tt.replies...)
			log := &callLog{}
			_, err := client.Complete(context.Background(), recordedRequest(log))
			if len(api.bodies) != tt.wantRequests || len(log.records) != tt.wantRequests {
				t.Errorf("requests = %d, records = %d, want %d", len(api.bodies), len(log.records), tt.wantRequests)
			}
			if last := log.records[len(log.records)-1]; last.Attempt != tt.wantRequests {
				t.Errorf("last attempt = %d, want %d", last.Attempt, tt.wantRequests)
			}
			if tt.wantStatus == 0 {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			var apiErr *provider.APIError
			if !errors.As(err, &apiErr) {
				t.Fatalf("error = %v, want an API error", err)
			}
			if apiErr.StatusCode != tt.wantStatus || apiErr.Kind != tt.wantKind {
				t.Errorf("error = %+v", apiErr)
			}
		})
	}
}

func TestCompleteStopsWhenRecordingFails(t *testing.T) {
	client, api := newTestClient(t, reply{529, `{}`})
	diskFull := errors.New("disk full")
	_, err := client.Complete(context.Background(), recordedRequest(&callLog{err: diskFull}))
	if !errors.Is(err, diskFull) {
		t.Fatalf("error = %v, want %v", err, diskFull)
	}
	if len(api.bodies) != 1 {
		t.Fatalf("requests = %d, want 1", len(api.bodies))
	}
}

func TestCompleteRequiresCallIdentity(t *testing.T) {
	client, api := newTestClient(t, reply{200, okBody})
	req := recordedRequest(&callLog{})
	req.Call.Role = ""
	if _, err := client.Complete(context.Background(), req); err == nil {
		t.Fatal("expected an identity error")
	}
	if len(api.bodies) != 0 {
		t.Fatalf("requests = %d, want 0", len(api.bodies))
	}
}

func TestCompleteWorksOutsideEvals(t *testing.T) {
	client, _ := newTestClient(t, reply{200, okBody})
	log := &callLog{}
	req := recordedRequest(log)
	req.Call.CellID = ""
	if _, err := client.Complete(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	if len(log.records) != 1 {
		t.Fatalf("records = %d, want 1", len(log.records))
	}
}

func TestStreamDeliversOneResponse(t *testing.T) {
	client, _ := newTestClient(t, reply{200, okBody})
	stream, err := client.Stream(context.Background(), recordedRequest(&callLog{}))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = stream.Close() }()
	resp, err := stream.Next()
	if err != nil {
		t.Fatal(err)
	}
	if resp.Text != "hi" {
		t.Fatalf("text = %q", resp.Text)
	}
	if _, err := stream.Next(); err == nil {
		t.Fatal("expected the stream to be closed")
	}
}

func TestRetryAfter(t *testing.T) {
	tests := []struct {
		header string
		want   time.Duration
	}{
		{"", 0},
		{"soon", 0},
		{"-1", 0},
		{"7", 7 * time.Second},
		{"86400", maxRetryAfter},
	}
	for _, tt := range tests {
		if got := retryAfter(http.Header{"Retry-After": {tt.header}}); got != tt.want {
			t.Errorf("retryAfter(%q) = %v, want %v", tt.header, got, tt.want)
		}
	}
}
