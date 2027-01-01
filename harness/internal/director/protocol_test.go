package director

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/angelrdavila/muxon/harness/internal/config"
	"github.com/angelrdavila/muxon/harness/internal/observability"
	"github.com/angelrdavila/muxon/harness/internal/provider"
	"github.com/angelrdavila/muxon/harness/internal/provider/openai"
)

// unprofiled returns a manifest whose worker is a model that no profile describes.
func unprofiled(t *testing.T) *config.Manifest {
	t.Helper()
	manifest := embeddedManifest(t)
	manifest.Providers["zorp"] = config.ProviderDef{API: "openai_chat"}
	model := config.ModelDef{ID: "zorp/blub", Provider: "zorp", Model: "blub"}
	config.ApplyDefaults(&model.Capabilities)
	manifest.Models = append(manifest.Models, model)
	manifest.Roles["worker"] = config.RoleDef{ModelID: model.ID}
	return manifest
}

// offers says for each request how it offers tools: the trial, natively, or in the text.
func offers(requests []provider.Request) []string {
	var out []string
	for _, req := range requests {
		switch {
		case len(req.Tools) == 1 && req.Tools[0].Name == trialTool:
			out = append(out, "trial")
		case len(req.Tools) > 0:
			out = append(out, "native")
		default:
			out = append(out, "text")
		}
	}
	return out
}

func TestToolTrial(t *testing.T) {
	works := step{resp: call(t, "1", trialTool, map[string]any{"status": "ready"})}
	native := []step{{resp: call(t, "2", "finish", map[string]any{"summary": "done"})}}
	inText := []step{{resp: provider.Response{Text: `{"tool":"finish"}`}}, {resp: provider.Response{Text: `{"summary":"done"}`}}}
	for name, test := range map[string]struct {
		trial step
		then  []step
		// again is set when the next goal has to try once more.
		again bool
	}{
		"calls the tool":     {trial: works, then: native},
		"writes text":        {trial: step{resp: provider.Response{Text: `{"status":"ready"}`}}, then: inText},
		"calls another tool": {trial: step{resp: call(t, "1", "zorp", map[string]any{"status": "ready"})}, then: inText},
		"breaks arguments":   {trial: step{resp: provider.Response{ToolCalls: []provider.ToolCall{{Name: trialTool, Arguments: json.RawMessage(`{"sta`)}}}}, then: inText},
		"refuses tools":      {trial: step{err: refusal(400)}, then: inText},
		"names tools":        {trial: step{err: &provider.APIError{Kind: provider.APIErrorToolsRejected, StatusCode: 400}}, then: inText},
		"no such endpoint":   {trial: step{err: refusal(404)}, then: inText},
		"is down":            {trial: step{err: refusal(503)}, then: inText, again: true},
		"breaks off":         {trial: step{err: errors.New("zorp")}, then: inText, again: true},
		"thinks too long":    {trial: step{resp: provider.Response{FinishReason: "length"}}, then: inText, again: true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("MUXON_HOME", t.TempDir())
			prov := &stepProvider{steps: slices.Concat([]step{test.trial}, test.then)}
			cfg := sessionConfig(t, t.TempDir(), prov)
			cfg.Manifest, cfg.Protocols = unprofiled(t), NewProtocols()
			var windows []int
			cfg.OnEvent = func(ev observability.Event) {
				if ev.Type == "model.call" {
					windows = append(windows, ev.ContextWindow)
				}
			}
			kind := "text"
			if len(test.then) == 1 {
				kind = "native"
			}
			want := append([]string{"trial"}, slices.Repeat([]string{kind}, len(test.then))...)
			if out, err := Run(t.Context(), cfg); err != nil || out.State != StateDone {
				t.Fatalf("Run() = %+v, %v", out, err)
			}
			if got := offers(prov.requests); !slices.Equal(got, want) {
				t.Errorf("the requests were %q, want %q", got, want)
			}
			if len(windows) != len(want) || windows[0] != 0 {
				t.Errorf("the trial counts as part of the conversation: %v", windows)
			}

			next := &stepProvider{steps: test.then}
			if want = want[1:]; test.again {
				next.steps, want = slices.Concat([]step{works}, native), []string{"trial", "native"}
			}
			cfg.Provider = next
			if out, err := Run(t.Context(), cfg); err != nil || out.State != StateDone {
				t.Fatalf("the next goal: %+v, %v", out, err)
			}
			if got := offers(next.requests); !slices.Equal(got, want) {
				t.Errorf("the requests of the next goal were %q, want %q", got, want)
			}
		})
	}
}

func TestNoToolTrial(t *testing.T) {
	inText := []step{{resp: provider.Response{Text: `{"tool":"finish"}`}}, {resp: provider.Response{Text: `{"summary":"done"}`}}}
	for name, change := range map[string]func(*Config, *config.ModelDef){
		"profile":    func(_ *Config, m *config.ModelDef) { m.Capabilities.ProtocolAssumed = false },
		"turned off": func(cfg *Config, _ *config.ModelDef) { cfg.DisableToolTrial = true },
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("MUXON_HOME", t.TempDir())
			prov := &stepProvider{steps: inText}
			cfg := sessionConfig(t, t.TempDir(), prov)
			cfg.Manifest = unprofiled(t)
			change(&cfg, workerOf(t, cfg.Manifest))
			if out, err := Run(t.Context(), cfg); err != nil || out.State != StateDone {
				t.Fatalf("Run() = %+v, %v", out, err)
			}
			if got := offers(prov.requests); !slices.Equal(got, []string{"text", "text"}) {
				t.Errorf("the requests were %q", got)
			}
		})
	}
}

// TestServerThatChecksJSONAtTheEnd runs goals with a picture on a server that fails each
// constrained reply after the model wrote it, with and without native tools.
func TestServerThatChecksJSONAtTheEnd(t *testing.T) {
	for name, tools := range map[string]bool{"native tools": true, "no tools": false} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("MUXON_HOME", t.TempDir())
			var failed, pictures int
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				raw, err := io.ReadAll(r.Body)
				if err != nil {
					t.Error(err)
				}
				body := string(raw)
				reply := `{"choices":[{"message":{"content":"{\"tool\":\"finish\"}"},"finish_reason":"stop"}]}`
				if strings.Contains(body, "image_url") {
					pictures++
				}
				switch {
				case strings.Contains(body, `"response_format"`):
					failed++
					http.Error(w, `{"error":{"message":"zorp"}}`, http.StatusBadGateway)
					return
				case strings.Contains(body, trialTool) && !tools:
					http.Error(w, "zorp", http.StatusBadRequest)
					return
				case strings.Contains(body, trialTool):
					reply = `{"choices":[{"message":{"tool_calls":[{"id":"1","type":"function","function":{"name":"` + trialTool + `","arguments":"{\"status\":\"ready\"}"}}]},"finish_reason":"tool_calls"}]}`
				case strings.Contains(body, `"tools"`):
					reply = `{"choices":[{"message":{"tool_calls":[{"id":"1","type":"function","function":{"name":"finish","arguments":"{\"summary\":\"done\"}"}}]},"finish_reason":"tool_calls"}]}`
				case strings.Contains(body, "Fill arguments for tool finish"):
					reply = `{"choices":[{"message":{"content":"{\"summary\":\"done\"}"},"finish_reason":"stop"}]}`
				}
				_, _ = io.WriteString(w, reply)
			}))
			defer srv.Close()
			dir := t.TempDir()
			cfg := sessionConfig(t, dir, openai.NewClient(srv.URL, "k"))
			cfg.Manifest, cfg.Vision = unprofiled(t), NewVision()
			workerOf(t, cfg.Manifest).Capabilities.Vision = yes(true)
			cfg.Pictures = []provider.Image{reference(t, dir, "board.png")}
			out, err := Run(t.Context(), cfg)
			if err != nil || out.State != StateDone {
				t.Fatalf("Run() = %+v, %v", out, err)
			}
			if (failed == 0) != tools {
				t.Errorf("%d constrained requests", failed)
			}
			if pictures == 0 || !cfg.Vision.of(t.Context(), workerOf(t, cfg.Manifest), nil) {
				t.Errorf("the failures turned pictures off after %d requests with one", pictures)
			}
		})
	}
}
