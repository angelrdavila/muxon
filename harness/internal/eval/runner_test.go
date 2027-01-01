package eval

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/angelrdavila/muxon/harness/internal/config"
	"github.com/angelrdavila/muxon/harness/internal/director"
	"github.com/angelrdavila/muxon/harness/internal/provider"
	"github.com/angelrdavila/muxon/harness/internal/provider/scripted"
)

func TestHiddenCheckOverridesDirectorDone(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	checkDir := filepath.Join(base, "checks", "hidden")
	if err := os.MkdirAll(checkDir, 0o755); err != nil {
		t.Fatal(err)
	}
	body := []byte("package sum\n\nimport \"testing\"\n\nfunc TestHidden(t *testing.T) {\n\tif Sum(2, 3) != 99 {\n\t\tt.Fatal(Sum(2, 3))\n\t}\n}\n")
	if err := os.WriteFile(filepath.Join(checkDir, "hidden_test.go"), body, 0o644); err != nil {
		t.Fatal(err)
	}
	task := Task{
		ID:      "fix-test-001",
		Prompt:  "fix the failing test",
		Fixture: "go-failing-test",
		Check:   Check{Cmd: []string{"go", "test", "."}, Files: "checks/hidden"},
	}
	res, err := RunTrial(context.Background(), task, TrialOptions{
		Provider: scripted.New(scripted.FixtureFix()),
		Trusted:  true,
		TaskDir:  base,
		Trial:    1,
		Timeout:  time.Minute,
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.Outcome.State != director.StateDone {
		t.Fatalf("director state %s reason %s", res.Outcome.State, res.Outcome.Reason)
	}
	if res.Row.Reward != 0 {
		t.Fatalf("reward %d, want 0 from hidden check", res.Row.Reward)
	}
}

func TestTrialsUseSeparateWorkspaces(t *testing.T) {
	t.Parallel()
	task := Task{ID: "fix-test-001", Prompt: "fix the failing test", Fixture: "go-failing-test"}
	opt := TrialOptions{Trusted: true, KeepWorkspace: true, Timeout: time.Minute}
	opt.Provider = scripted.New(scripted.FixtureFix())
	first, err := RunTrial(context.Background(), task, opt)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(first.Workspace) })
	opt.Provider = scripted.New(scripted.FixtureFix())
	second, err := RunTrial(context.Background(), task, opt)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(second.Workspace) })
	if first.Workspace == "" || first.Workspace == second.Workspace {
		t.Fatalf("workspaces %q and %q", first.Workspace, second.Workspace)
	}
	marker := filepath.Join(first.Workspace, "marker-from-trial-1")
	if err := os.WriteFile(marker, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(second.Workspace, "marker-from-trial-1")); !os.IsNotExist(err) {
		t.Fatalf("second workspace saw first trial marker: %v", err)
	}
}

type blockProvider struct{}

func (blockProvider) Complete(ctx context.Context, req provider.Request) (provider.Response, error) {
	<-ctx.Done()
	return provider.Response{}, ctx.Err()
}

func (blockProvider) Stream(ctx context.Context, req provider.Request) (provider.Stream, error) {
	_, err := blockProvider{}.Complete(ctx, req)
	return nil, err
}

func TestTimeoutIsFailure(t *testing.T) {
	t.Parallel()
	task := Task{ID: "fix-test-001", Prompt: "fix the failing test", Fixture: "go-failing-test"}
	res, err := RunTrial(context.Background(), task, TrialOptions{
		Provider: blockProvider{},
		Trusted:  true,
		Timeout:  200 * time.Millisecond,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !res.Row.TimeoutHit || res.Row.Reward != 0 || res.Row.Reason != "timeout" {
		t.Fatalf("%+v", res.Row)
	}
}

func TestBasketStopsAtBudget(t *testing.T) {
	t.Parallel()
	manifest, err := config.LoadEmbeddedManifest()
	if err != nil {
		t.Fatal(err)
	}
	md, err := manifest.ResolveModel("m0-worker")
	if err != nil {
		t.Fatal(err)
	}
	md.InputPerM = 100
	md.OutputPerM = 100
	task := PreparedTask{Task: Task{
		ID: "fix-test-001", Prompt: "fix the failing test", Fixture: "go-failing-test",
	}}
	script := func(string) (provider.Provider, error) {
		rs := scripted.FixtureFix()
		for i := range rs {
			rs[i].Usage.InputTokens = 100000
			rs[i].Usage.OutputTokens = 1000
		}
		return scripted.New(rs), nil
	}
	out := t.TempDir()
	header, rows, err := RunBasket(context.Background(), []PreparedTask{task, task}, []ModelSpec{{ModelID: "m0-worker"}}, BasketOptions{
		Trials:      1,
		Concurrency: 1,
		BudgetUSD:   5,
		OutputDir:   out,
		Trusted:     true,
		Manifest:    manifest,
		ProviderFor: script,
		RunID:       "budget-test",
	})
	if err != nil {
		t.Fatal(err)
	}
	if header.StoppedReason != "budget" {
		t.Fatalf("stopped %q header %+v rows %d", header.StoppedReason, header, len(rows))
	}
	if len(rows) != 2 {
		t.Fatalf("rows %d, want 2 terminal cells", len(rows))
	}
	if rows[0].CostUSD < 5 {
		t.Fatalf("cost %v, want at least the budget", rows[0].CostUSD)
	}
	if rows[1].Outcome != OutcomeBudgetStopped || rows[1].Attempted {
		t.Fatalf("second cell = %+v, want unattempted budget_stopped", rows[1])
	}
	if header.Complete || header.TerminalCells != 2 || header.ExpectedCells != 2 {
		t.Fatalf("header = %+v, want complete=false with both cells recorded", header)
	}
}

func TestTrialConfigEnablesBenchmarkPolicy(t *testing.T) {
	t.Parallel()
	task := Task{
		ID:             "guarded",
		Prompt:         "edit code",
		ProtectedPaths: []string{"grader", "internal/frozen"},
	}
	cfg := trialConfig(task, TrialOptions{ModelID: "m0-worker"}, &config.Manifest{}, t.TempDir())
	if cfg.BenchmarkPolicy == nil || !cfg.BenchmarkPolicy.Enabled() {
		t.Fatal("eval trial must enable benchmark policy")
	}
	if got := cfg.BenchmarkPolicy.ProtectedPaths; len(got) != 2 || got[0] != "grader" || got[1] != "internal/frozen" {
		t.Fatalf("protected paths = %v", got)
	}
	if err := cfg.BenchmarkPolicy.Validate(); err != nil {
		t.Fatalf("policy is invalid: %v", err)
	}
}

func TestTrialConfigRejectsEscapingProtectedPath(t *testing.T) {
	t.Parallel()
	task := Task{ID: "guarded", Prompt: "edit code", ProtectedPaths: []string{"../outside"}}
	cfg := trialConfig(task, TrialOptions{ModelID: "m0-worker"}, &config.Manifest{}, t.TempDir())
	if err := cfg.BenchmarkPolicy.Validate(); err == nil {
		t.Fatal("escaping protected path must be rejected")
	}
}

func TestTrialsHaveNoSkills(t *testing.T) {
	home := t.TempDir()
	t.Setenv("MUXON_HOME", home)
	path := filepath.Join(home, "skills", "zorp", "SKILL.md")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("---\ndescription: How to zorp\n---\nZorp it.\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	model := scripted.New(scripted.FixtureFix())
	task := Task{ID: "fix-test-001", Prompt: "fix the failing test", Fixture: "go-failing-test"}
	if _, err := RunTrial(context.Background(), task, TrialOptions{Provider: model, Trusted: true, Timeout: time.Minute}); err != nil {
		t.Fatal(err)
	}
	if len(model.Requests()) == 0 {
		t.Fatal("the model was not asked")
	}
	for _, req := range model.Requests() {
		if system := req.Messages[0].Content; !strings.Contains(system, "\n\nSkills: (none)\n") || strings.Contains(system, "zorp") {
			t.Errorf("the trial knows about skills:\n%s", system)
		}
		for _, tool := range req.Tools {
			if tool.Name == "skill" {
				t.Error("the trial offers the skill tool")
			}
		}
	}
}
