package director

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/angelrdavila/muxon/harness/internal/provider/scripted"

	"github.com/angelrdavila/muxon/harness/internal/company"
	"github.com/angelrdavila/muxon/harness/internal/config"
	"github.com/angelrdavila/muxon/harness/internal/observability"
)

// TestCompanyServerSession runs a whole task against a stand-in muxon-server.
func TestCompanyServerSession(t *testing.T) {
	for _, tt := range []struct {
		name   string
		status int
	}{{"record saved", http.StatusCreated}, {"record refused", http.StatusServiceUnavailable}} {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("MUXON_HOME", t.TempDir())
			config.SetSecretStore(config.NewMemoryKeyring())
			t.Cleanup(func() { config.SetSecretStore(nil) })
			outside := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
				t.Errorf("another provider was called: %s", r.URL.Path)
			}))
			defer outside.Close()

			replies := scripted.FixtureFix()
			var records []company.TestRecord
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("Authorization") != "Bearer secret" {
					t.Errorf("Authorization = %q", r.Header.Get("Authorization"))
				}
				if r.URL.Path == "/v1/test_records" {
					var rec company.TestRecord
					_ = json.NewDecoder(r.Body).Decode(&rec)
					records = append(records, rec)
					w.WriteHeader(tt.status)
					return
				}
				reply := replies[0]
				if len(replies) > 1 {
					replies = replies[1:]
				}
				call := reply.ToolCalls[0]
				w.Header().Set("X-Muxon-Model", "large")
				_ = json.NewEncoder(w).Encode(map[string]any{
					"choices": []any{map[string]any{"finish_reason": "tool_calls", "message": map[string]any{
						"tool_calls": []any{map[string]any{"id": call.ID, "type": "function", "function": map[string]string{"name": call.Name, "arguments": string(call.Arguments)}}},
					}}},
					"usage": map[string]int{"prompt_tokens": 1000, "completion_tokens": 0},
				})
			}))
			defer srv.Close()

			caps := config.Capabilities{ToolProtocol: "native"}
			config.ApplyDefaults(&caps)
			err := config.SaveCompany("acme", srv.URL+"/v1", []config.ModelDef{
				{ID: "acme/auto", Provider: "acme", Model: "auto", InputPerM: 99, Capabilities: caps},
				{ID: "acme/large", Provider: "acme", Model: "large", InputPerM: 2, Capabilities: caps},
			})
			if err != nil {
				t.Fatal(err)
			}
			if err := config.StoreProviderKey("acme", "secret"); err != nil {
				t.Fatal(err)
			}
			manifest, err := config.LoadMergedManifest()
			if err != nil {
				t.Fatal(err)
			}
			for id, def := range manifest.Providers {
				if id != "acme" {
					def.BaseURL = outside.URL
					manifest.Providers[id] = def
					if def.APIKeyEnv != "" {
						t.Setenv(def.APIKeyEnv, "outside-key")
					}
				}
			}

			dir := t.TempDir()
			if err := os.CopyFS(dir, os.DirFS(filepath.Join("..", "..", "testdata", "fixtures", "go-failing-test"))); err != nil {
				t.Fatal(err)
			}
			var recordEvents []observability.Event
			var cost float64
			out, err := Run(context.Background(), Config{
				Goal: "fix the failing test", Workspace: dir, Trusted: true, Manifest: manifest, SessionID: "s1", MuxonVersion: "test",
				OnEvent: func(ev observability.Event) {
					switch ev.Type {
					case "test.record":
						recordEvents = append(recordEvents, ev)
					case "session.end":
						cost = ev.TotalCostUSD
					}
				},
			})
			if err != nil || out.State != StateDone || out.Reason != "verified" {
				t.Fatalf("Run() = %+v, %v; want a verified task", out, err)
			}
			if len(records) != 1 || !records[0].Passed || !strings.HasPrefix(strings.Join(records[0].Command, " "), "go test") || records[0].SessionID != "s1" {
				t.Errorf("test records = %+v, want one that passed", records)
			}
			if len(recordEvents) != 1 || recordEvents[0].OK != (tt.status == http.StatusCreated) {
				t.Errorf("test.record events = %+v", recordEvents)
			}
			if math.Abs(cost-0.006) > 1e-9 {
				t.Errorf("cost = %v, want 3 calls at the price of the model that served them", cost)
			}
		})
	}
}
