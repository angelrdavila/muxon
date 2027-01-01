package director

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/angelrdavila/muxon/harness/internal/config"
	"github.com/angelrdavila/muxon/harness/internal/contextengine"
	"github.com/angelrdavila/muxon/harness/internal/provider"
)

func TestOutputCapPrefersModel(t *testing.T) {
	caps := SessionCaps{MaxOutputTokens: 4096}
	model := &config.ModelDef{}
	if got := outputCap(caps, model); got != 4096 {
		t.Errorf("outputCap without a model cap = %d, want 4096", got)
	}
	model.Capabilities.MaxOutput = 16000
	if got := outputCap(caps, model); got != 16000 {
		t.Errorf("outputCap with a model cap = %d, want 16000", got)
	}
}

func TestChargeLeavesOutCachedInput(t *testing.T) {
	tests := []struct {
		name  string
		usage provider.Usage
		want  int
	}{
		{"cached", provider.Usage{InputTokens: 900, CachedTokens: 800, OutputTokens: 50}, 150},
		{"written to the cache", provider.Usage{InputTokens: 900, CacheWriteTokens: 800, OutputTokens: 50}, 950},
		{"cache not reported", provider.Usage{InputTokens: 900, OutputTokens: 50}, 950},
		{"more cached than sent", provider.Usage{InputTokens: 900, CachedTokens: 1000, OutputTokens: 50}, 50},
		{"negative cache", provider.Usage{InputTokens: 900, CachedTokens: -5, OutputTokens: 50}, 950},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			b := NewBudget(SessionCaps{TokenBudget: 1000})
			b.Charge(tt.usage)
			if got := 1000 - b.Remaining; got != tt.want {
				t.Errorf("Charge(%+v) took %d tokens, want %d", tt.usage, got, tt.want)
			}
		})
	}
}

func TestDefaultTokenBudgetKeepsTheOtherCaps(t *testing.T) {
	b := NewBudget(SessionCaps{CostBudgetUSD: 0.5})
	if b.Remaining != DefaultCaps().TokenBudget || b.Caps.CostBudgetUSD != 0.5 {
		t.Errorf("NewBudget() = %+v, want the default tokens and the given cost", b)
	}
}

func TestConfigSetsTheTokenBudget(t *testing.T) {
	tests := []struct {
		name, config string
		want         int
	}{
		{"set", "[session]\ntoken_budget = 123_456\n", 123_456},
		{"unset", "", DefaultCaps().TokenBudget},
		{"zero", "[session]\ntoken_budget = 0\n", DefaultCaps().TokenBudget},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("MUXON_HOME", home)
			if err := os.WriteFile(filepath.Join(home, "config.toml"), []byte(tt.config), 0o600); err != nil {
				t.Fatal(err)
			}
			uc, err := config.LoadUserConfig()
			if err != nil {
				t.Fatal(err)
			}
			for name, caps := range map[string]SessionCaps{"chat": {}, "muxon run": DefaultCaps()} {
				if got := ResolveCaps(name == "chat", caps, 0, uc).TokenBudget; got != tt.want {
					t.Errorf("%s: TokenBudget = %d, want %d", name, got, tt.want)
				}
			}
		})
	}
}

func TestOutOfBudget(t *testing.T) {
	const summary = "Read the notes. Next: write them."
	tokens := provider.Usage{OutputTokens: 1_998_500}
	tests := []struct {
		name        string
		interactive bool
		usage       provider.Usage
		costBudget  float64
		wantState   string
		wantLimit   string
		wantCalls   int
	}{
		{"chat pauses", true, tokens, 0, StatePaused, "token limit of 2000000 per goal (token_budget)", 2},
		{"headless fails", false, tokens, 0, StateFailed, "token limit of 2000000 per goal (token_budget)", 1},
		{"chat pauses at the cost limit", true, provider.Usage{InputTokens: 1000, OutputTokens: 48_500}, 1, StatePaused, "cost limit of $1 per goal (cost_budget_usd)", 2},
		{"no room for a summary", true, provider.Usage{OutputTokens: 2_000_000}, 0, StatePaused, "token limit of 2000000 per goal (token_budget)", 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("MUXON_HOME", t.TempDir())
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, "notes.zz"), []byte("old\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			read := call(t, "1", "read", map[string]any{"path": "notes.zz", "start_line": 1, "end_line": 5})
			read.Usage = tt.usage
			prov := &stepProvider{steps: []step{{resp: read}, {resp: provider.Response{Text: summary}}}}
			cfg := sessionConfig(t, dir, prov)
			cfg.Interactive = tt.interactive
			cfg.Caps = DefaultCaps()
			cfg.Caps.CostBudgetUSD = tt.costBudget
			for i := range cfg.Manifest.Models {
				cfg.Manifest.Models[i].Capabilities.MaxOutput = 1000
				cfg.Manifest.Models[i].InputPerM, cfg.Manifest.Models[i].OutputPerM = 0.1, 20
			}
			out, err := Run(context.Background(), cfg)
			if err != nil {
				t.Fatal(err)
			}
			if out.State != tt.wantState || out.Reason != "budget_exhausted" || !strings.Contains(out.Limit, tt.wantLimit) {
				t.Errorf("Run() = %s, %s, limit %q; want %s, budget_exhausted, limit %q", out.State, out.Reason, out.Limit, tt.wantState, tt.wantLimit)
			}
			if wantExit := map[string]int{StateFailed: 1}[tt.wantState]; out.ExitCode != wantExit {
				t.Errorf("ExitCode = %d, want %d", out.ExitCode, wantExit)
			}
			if len(prov.requests) != tt.wantCalls {
				t.Fatalf("%d model calls, want %d", len(prov.requests), tt.wantCalls)
			}
			said := historyText(out.History)
			if got := strings.Contains(said, summary); got != (tt.wantCalls == 2) {
				t.Errorf("history has the model's reply = %t:\n%s", got, said)
			}
			if asked := strings.Contains(said, "You reached the "+tt.wantLimit); asked != (tt.wantCalls == 2) {
				t.Errorf("history has the request for a summary = %t:\n%s", asked, said)
			}
		})
	}
}

func TestCachedInputDoesNotStopAChat(t *testing.T) {
	const files = 12
	tests := []struct {
		name      string
		cached    bool
		wantState string
		wantText  string
	}{
		{"cached", true, StateDone, "Read them all."},
		{"not cached", false, StatePaused, "Stopped halfway."},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("MUXON_HOME", t.TempDir())
			dir := t.TempDir()
			prov := &meteredProvider{cached: tt.cached, summary: "Stopped halfway."}
			for i := range files {
				name := fmt.Sprintf("%d.zz", i)
				if err := os.WriteFile(filepath.Join(dir, name), []byte(strings.Repeat(name+" zorp\n", 200)), 0o600); err != nil {
					t.Fatal(err)
				}
				prov.steps = append(prov.steps, step{resp: call(t, name, "read", map[string]any{"path": name, "start_line": 1, "end_line": 200})})
			}
			prov.steps = append(prov.steps, step{resp: provider.Response{Text: "Read them all."}})
			cfg := sessionConfig(t, dir, prov)
			cfg.Caps = DefaultCaps()
			cfg.Caps.TokenBudget = 30_000
			for i := range cfg.Manifest.Models {
				cfg.Manifest.Models[i].Capabilities.MaxOutput = 1000
			}
			out, err := Run(context.Background(), cfg)
			if err != nil {
				t.Fatal(err)
			}
			if out.State != tt.wantState || !strings.Contains(historyText(out.History), tt.wantText) {
				t.Errorf("Run() = %s, %s after %d calls, want %s with %q", out.State, out.Reason, len(prov.requests), tt.wantState, tt.wantText)
			}
			if len(prov.requests) < 3 {
				t.Errorf("%d model calls, want several", len(prov.requests))
			}
			if prov.used > cfg.Caps.TokenBudget {
				t.Errorf("used %d tokens of %d", prov.used, cfg.Caps.TokenBudget)
			}
		})
	}
}

// meteredProvider reports the tokens of each request, and of those that it has seen before
// as cached if cached is set. It answers a request for a summary with summary.
type meteredProvider struct {
	stepProvider
	cached  bool
	summary string
	seen    int
	used    int
}

func (p *meteredProvider) Complete(ctx context.Context, req provider.Request) (provider.Response, error) {
	var resp provider.Response
	if last := req.Messages[len(req.Messages)-1]; strings.Contains(last.Content, "You reached the ") {
		resp = provider.Response{Text: p.summary}
	} else {
		var err error
		if resp, err = p.stepProvider.Complete(ctx, req); err != nil {
			return resp, err
		}
	}
	input := contextengine.NewEstimator().EstimateMessages(req.Messages)
	resp.Usage = provider.Usage{InputTokens: input, OutputTokens: 100}
	if p.cached {
		resp.Usage.CachedTokens = min(p.seen, input)
	}
	p.seen = input
	p.used += input - resp.Usage.CachedTokens + resp.Usage.OutputTokens
	return resp, nil
}
