package director

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/angelrdavila/muxon/harness/internal/config"
	"github.com/angelrdavila/muxon/harness/internal/provider"
	"github.com/angelrdavila/muxon/harness/internal/provider/openai"
	"github.com/angelrdavila/muxon/harness/internal/provider/scripted"
)

// measurer is a provider that can say how large the context window of its models is.
type measurer struct {
	scripted.Provider
	says  provider.Window
	err   error
	asked int
}

func (m *measurer) ContextWindow(context.Context, string) (provider.Window, error) {
	m.asked++
	return m.says, m.err
}

func TestWindowOfAModel(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		profile bool
		says    provider.Window
		err     error
		want    int
		// asked is how often two goals ask the server.
		asked int
	}{
		"profile comes first":   {profile: true, says: provider.Window{Usable: 9000}, want: 32768},
		"larger than assumed":   {says: provider.Window{Usable: 65536}, want: 65536, asked: 1},
		"smaller than assumed":  {says: provider.Window{Usable: 9000, Max: 262144}, want: 9000, asked: 1},
		"very large":            {says: provider.Window{Usable: 1 << 20}, want: config.MaxStatedWindow, asked: 1},
		"only a large maximum":  {says: provider.Window{Max: 262144}, want: 32768, asked: 2},
		"only a small maximum":  {says: provider.Window{Max: 2048}, want: 2048, asked: 2},
		"server says nothing":   {want: 32768, asked: 2},
		"server can't be asked": {err: errors.New("no list"), want: 32768, asked: 2},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			model := &config.ModelDef{Provider: "zorp", Model: "zorp-1"}
			config.ApplyDefaults(&model.Capabilities)
			model.Capabilities.WindowAssumed = !test.profile
			server, windows := &measurer{says: test.says, err: test.err}, NewWindows()
			for range 2 {
				if got := windows.apply(t.Context(), model, server).Capabilities.ContextWindow; got != test.want {
					t.Errorf("the window is %d, not %d", got, test.want)
				}
			}
			if server.asked != test.asked {
				t.Errorf("the server was asked %d times, not %d", server.asked, test.asked)
			}
			if model.Capabilities.ContextWindow != 32768 {
				t.Errorf("the manifest changed to %d", model.Capabilities.ContextWindow)
			}
		})
	}
	model := &config.ModelDef{Model: "zorp-1", Capabilities: config.Capabilities{ContextWindow: 5, WindowAssumed: true}}
	if got := NewWindows().apply(t.Context(), model, &scripted.Provider{}).Capabilities.ContextWindow; got != 5 {
		t.Errorf("a provider that can't be asked changed the window to %d", got)
	}
}

func TestGoalUsesTheWindowOfTheServer(t *testing.T) {
	for name, test := range map[string]struct{ list, want string }{
		"stated":     {`{"data":[{"id":"zorp-1","max_model_len":50000}]}`, `"context_window":50000`},
		"not stated": {`{"data":[{"id":"zorp-1"}]}`, `"context_window":32768`},
		"no list":    {``, `"context_window":32768`},
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("MUXON_HOME", t.TempDir())
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch {
				case r.URL.Path != "/models":
					_, _ = io.WriteString(w, `{"choices":[{"message":{"content":"All done."},"finish_reason":"stop"}]}`)
				case test.list == "":
					http.NotFound(w, r)
				default:
					_, _ = io.WriteString(w, test.list)
				}
			}))
			defer server.Close()
			cfg := sessionConfig(t, t.TempDir(), openai.NewClient(server.URL, "k"))
			caps := config.Capabilities{ToolProtocol: "native"}
			config.ApplyDefaults(&caps)
			cfg.Manifest = &config.Manifest{
				Providers: map[string]config.ProviderDef{"zorp": {BaseURL: server.URL}},
				Roles:     map[string]config.RoleDef{"worker": {ModelID: "zorp"}},
				Models:    []config.ModelDef{{ID: "zorp", Provider: "zorp", Model: "zorp-1", Free: true, Capabilities: caps}},
			}
			out, err := Run(t.Context(), cfg)
			trace := readText(t, cfg.TracePath)
			if err != nil || out.State != StateDone || !strings.Contains(trace, test.want) {
				t.Errorf("Run() = %+v, %v; no %s in\n%s", out, err, test.want, trace)
			}
		})
	}
}
