package eval

import (
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/angelrdavila/muxon/harness/internal/config"
)

func TestSelectModel(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		choice  ModelChoice
		wantID  string
		wantErr string
	}{
		{name: "anthropic", choice: ModelChoice{Provider: "anthropic", Model: "claude-haiku-5-5"}, wantID: "claude-haiku-5-5"},
		{name: "opencode by id", choice: ModelChoice{Provider: "opencode", Model: "opencode-luna"}, wantID: "opencode-luna"},
		{name: "opencode go by provider name", choice: ModelChoice{Provider: "opencode-go", Model: "glm-5.4"}, wantID: "opencode-go-glm"},
		{name: "start of a provider name", choice: ModelChoice{Provider: "deep", Model: "Qwen/Qwen3-32B"}, wantID: "qwen3-32b"},
		{name: "deepinfra by provider name", choice: ModelChoice{Provider: "deepinfra", Model: "Qwen/Qwen3-32B"}, wantID: "qwen3-32b"},
		{name: "unlisted with prices", choice: ModelChoice{Provider: "deepinfra", Model: "new/model", InputPerM: 0.1, OutputPerM: 0.2}, wantID: "new/model"},
		{name: "unpriced with prices", choice: ModelChoice{Provider: "deepinfra", Model: "m0-worker", InputPerM: 0.1, OutputPerM: 0.2}, wantID: "m0-worker"},
		{name: "unknown provider", choice: ModelChoice{Provider: "acme", Model: "x"}, wantErr: "use anthropic, deepinfra, openai, opencode, opencode-go"},
		{name: "ambiguous provider", choice: ModelChoice{Provider: "open", Model: "x"}, wantErr: "unknown provider"},
		{name: "missing model lists choices", choice: ModelChoice{Provider: "deepinfra"}, wantErr: "qwen3-9b, qwen3-32b"},
		{name: "unlisted without prices", choice: ModelChoice{Provider: "deepinfra", Model: "new/model"}, wantErr: "unknown deepinfra model"},
		{name: "one price", choice: ModelChoice{Provider: "deepinfra", Model: "new/model", InputPerM: 0.1}, wantErr: "both be above zero"},
		{name: "negative price", choice: ModelChoice{Provider: "deepinfra", Model: "new/model", InputPerM: -1, OutputPerM: 1}, wantErr: "both be above zero"},
		{name: "unpriced", choice: ModelChoice{Provider: "deepinfra", Model: "m0-worker"}, wantErr: "has no prices"},
		{name: "already priced", choice: ModelChoice{Provider: "deepinfra", Model: "qwen3-9b", InputPerM: 1, OutputPerM: 1}, wantErr: "already has prices"},
		{name: "wrong provider", choice: ModelChoice{Provider: "anthropic", Model: "qwen3-9b"}, wantErr: "unknown anthropic model"},
		{name: "wrong provider with prices", choice: ModelChoice{Provider: "anthropic", Model: "qwen3-9b", InputPerM: 1, OutputPerM: 1}, wantErr: "belongs to provider deepinfra"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			manifest, err := config.LoadEmbeddedManifest()
			if err != nil {
				t.Fatal(err)
			}
			got, err := SelectModel(manifest, tt.choice)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("error = %v, want %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got.ID != tt.wantID {
				t.Fatalf("model = %q, want %q", got.ID, tt.wantID)
			}
			resolved, err := manifest.ResolveModel(tt.wantID)
			if err != nil {
				t.Fatal(err)
			}
			if resolved.InputPerM <= 0 || resolved.OutputPerM <= 0 || resolved.Capabilities.ToolProtocol == "" {
				t.Fatalf("manifest entry is not runnable: %+v", resolved)
			}
		})
	}
}

func TestEveryProviderHasPricedModels(t *testing.T) {
	t.Parallel()
	manifest, err := config.LoadEmbeddedManifest()
	if err != nil {
		t.Fatal(err)
	}
	manifest.Providers["zorp"] = config.ProviderDef{API: config.LlamaCppAPI}
	if diff := cmp.Diff([]string{"anthropic", "deepinfra", "openai", "opencode", "opencode-go", "openrouter"}, ProviderNames(manifest)); diff != "" {
		t.Fatalf("ProviderNames (-want +got):\n%s", diff)
	}
	for _, name := range ProviderNames(manifest) {
		models, err := PricedModels(manifest, name)
		if err != nil {
			t.Fatal(err)
		}
		if len(models) == 0 {
			t.Errorf("provider %s has no priced models", name)
		}
	}
}

func TestCountBroken(t *testing.T) {
	t.Parallel()
	rows := []ResultRow{
		{Outcome: OutcomeSolved},
		{Outcome: OutcomeUnsolved},
		{Outcome: OutcomeAgentLimit},
		{Outcome: OutcomeTimeout},
		{Outcome: OutcomeProviderError},
		{Outcome: OutcomeRuntimeError},
		{Outcome: OutcomeGraderInvalid},
	}
	if got := CountBroken(rows); got != 3 {
		t.Fatalf("CountBroken = %d, want 3", got)
	}
}

func TestFilterTasks(t *testing.T) {
	t.Parallel()
	tasks := []PreparedTask{{Task: Task{ID: "a"}}, {Task: Task{ID: "b"}}, {Task: Task{ID: "c"}}}
	all, err := FilterTasks(tasks, nil)
	if err != nil || len(all) != 3 {
		t.Fatalf("no ids: %d tasks, error %v", len(all), err)
	}
	some, err := FilterTasks(tasks, []string{"c", "a", "a"})
	if err != nil || len(some) != 2 || some[0].Task.ID != "a" || some[1].Task.ID != "c" {
		t.Fatalf("two ids: %+v, error %v", some, err)
	}
	if _, err := FilterTasks(tasks, []string{"a", "z"}); err == nil || !strings.Contains(err.Error(), `"z"`) {
		t.Fatalf("unknown id error = %v", err)
	}
}
