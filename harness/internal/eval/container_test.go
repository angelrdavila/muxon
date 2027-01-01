package eval

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/angelrdavila/muxon/harness/internal/provider/scripted"
)

func TestCheckLiveReadinessRequiresExecutor(t *testing.T) {
	t.Parallel()
	if _, err := CheckLiveReadiness(context.Background(), nil, "alpine@sha256:x"); err == nil || !strings.Contains(err.Error(), "container executor") {
		t.Fatalf("err = %v, want missing executor", err)
	}
}

func TestCheckLiveReadinessRequiresDigest(t *testing.T) {
	t.Parallel()
	if _, err := CheckLiveReadiness(context.Background(), &FakeContainerExecutor{DigestValue: "sha256:abc"}, ""); err == nil {
		t.Fatal("empty image accepted")
	}
	executor := &FakeContainerExecutor{DigestValue: ""}
	if _, err := CheckLiveReadiness(context.Background(), executor, "alpine:latest"); err == nil || !strings.Contains(err.Error(), "immutable digest") {
		t.Fatalf("err = %v, want empty digest rejection", err)
	}
}

func TestCheckLiveReadinessRejectsRoot(t *testing.T) {
	t.Parallel()
	executor := &FakeContainerExecutor{
		DigestValue: "sha256:abc",
		Results:     []ContainerResult{{ExitCode: 0, Stdout: []byte("0\n")}},
	}
	if _, err := CheckLiveReadiness(context.Background(), executor, "img@sha256:abc"); err == nil || !strings.Contains(err.Error(), "non-root") {
		t.Fatalf("err = %v, want non-root rejection", err)
	}
}

func TestCheckLiveReadinessPasses(t *testing.T) {
	t.Parallel()
	executor := &FakeContainerExecutor{
		DigestValue: "sha256:abc",
		Results:     []ContainerResult{{ExitCode: 0, Stdout: []byte("65532\n")}},
	}
	ready, err := CheckLiveReadiness(context.Background(), executor, "img")
	if err != nil {
		t.Fatal(err)
	}
	if ready.ImageDigest != "sha256:abc" || ready.NonRootUID != "65532" {
		t.Fatalf("readiness = %+v", ready)
	}
	if len(executor.Specs) != 1 {
		t.Fatalf("probe specs = %d", len(executor.Specs))
	}
	probe := executor.Specs[0]
	if probe.Network || !probe.ReadOnly || probe.User != "65532:65532" {
		t.Fatalf("probe spec is not hardened: %+v", probe)
	}
}

func TestRunTrialRequiresIsolationBeforeInference(t *testing.T) {
	t.Parallel()
	task := Task{ID: "iso", Prompt: "fix", Fixture: "go-failing-test", Check: Check{Cmd: []string{"go", "test", "."}}}
	artifactDir := t.TempDir()
	res, err := RunTrial(context.Background(), task, TrialOptions{
		Provider: scripted.New(scripted.FixtureFix()), Trusted: true,
		Trial: 1, Timeout: time.Minute, ArtifactDir: artifactDir, RequireIsolation: true,
	})
	if err == nil || !strings.Contains(err.Error(), "container") {
		t.Fatalf("err = %v, want isolation failure", err)
	}
	if res.Row.Outcome != OutcomeRuntimeError {
		t.Fatalf("outcome = %s, want runtime_error", res.Row.Outcome)
	}
	trace, readErr := os.ReadFile(filepath.Join(artifactDir, "trace.jsonl"))
	if readErr != nil {
		t.Fatal(readErr)
	}
	if strings.TrimSpace(string(trace)) != "" {
		t.Fatalf("inference started before isolation was ready:\n%s", trace)
	}
}

func TestRunTrialContainerErrorIsGraderInvalid(t *testing.T) {
	t.Parallel()
	task := Task{ID: "fix-test-001", Prompt: "fix the failing test", Fixture: "go-failing-test", Check: Check{Cmd: []string{"go", "test", "."}}}
	executor := &FakeContainerExecutor{Err: context.DeadlineExceeded}
	res, _ := RunTrial(context.Background(), task, TrialOptions{
		Provider: scripted.New(scripted.FixtureFix()), Trusted: true,
		Trial: 1, Timeout: time.Minute, ArtifactDir: t.TempDir(),
		GradingExecutor: executor, GradingImage: "img@sha256:abc", GradingDigest: "sha256:abc",
	})
	if res.Row.Outcome != OutcomeGraderInvalid {
		t.Fatalf("outcome = %s reason=%q, want grader_invalid", res.Row.Outcome, res.Row.Reason)
	}
	if res.Row.Reward != 0 {
		t.Fatalf("reward = %d, want 0", res.Row.Reward)
	}
}

func TestRunContainerCheckHardensExecution(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	executor := &FakeContainerExecutor{Results: []ContainerResult{{ExitCode: 0, Stdout: []byte("ok\n")}}}
	task := Task{ID: "t", Prompt: "p", Check: Check{Cmd: []string{"go", "test", "."}}}
	output, code, err := runContainerCheck(context.Background(), executor, "img@sha256:abc", "sha256:abc", work, task, t.TempDir())
	if err != nil || code != 0 || !strings.Contains(string(output), "ok") {
		t.Fatalf("runContainerCheck() = %q, %d, %v", output, code, err)
	}
	if len(executor.Specs) != 1 {
		t.Fatalf("specs = %d", len(executor.Specs))
	}
	spec := executor.Specs[0]
	if spec.Network || !spec.ReadOnly || spec.User != "65532:65532" {
		t.Fatalf("spec is not hardened: %+v", spec)
	}
	if len(spec.Mounts) != 1 || spec.Mounts[0].Source != work || spec.Mounts[0].Target != "/workspace" {
		t.Fatalf("mounts = %+v, want only the sanitized candidate", spec.Mounts)
	}
	for _, env := range spec.Env {
		if secretEnvName(strings.SplitN(env, "=", 2)[0]) {
			t.Fatalf("secret env leaked into container: %s", env)
		}
	}
}

func TestDockerRunArgumentsUseImmutableDigest(t *testing.T) {
	t.Parallel()
	args := dockerRunArguments(ContainerSpec{
		Image: "grader:latest", ImageDigest: "sha256:immutable", Argv: []string{"go", "test", "./..."},
	})
	if len(args) < 4 {
		t.Fatalf("docker arguments = %v", args)
	}
	image := args[len(args)-4]
	if image != "sha256:immutable" {
		t.Fatalf("docker image = %q, want immutable digest", image)
	}
}

func TestValidateContainerSpecRejectsSecretEnv(t *testing.T) {
	t.Parallel()
	if err := validateContainerSpec(ContainerSpec{Image: "img", Env: []string{"OPENAI_API_KEY=sk-x"}}); err == nil {
		t.Fatal("secret environment variable accepted")
	}
	if err := validateContainerSpec(ContainerSpec{Image: "img", Mounts: []ContainerMount{{Source: "relative", Target: "/workspace"}}}); err == nil {
		t.Fatal("relative mount accepted")
	}
}

func TestLiveBasketFailsReadinessBeforeScheduling(t *testing.T) {
	t.Parallel()
	out := t.TempDir()
	task := PreparedTask{Task: Task{ID: "t", Prompt: "p", Fixture: "go-failing-test"}}
	_, _, err := RunBasket(context.Background(), []PreparedTask{task}, []ModelSpec{{ModelID: "m0-worker"}}, BasketOptions{
		Live: true, OutputDir: out, RunID: "live-gate", Trials: 1,
	})
	if err == nil || !strings.Contains(err.Error(), "live readiness") {
		t.Fatalf("err = %v, want live readiness failure", err)
	}
	if _, statErr := os.Stat(filepath.Join(out, "runs", "live-gate", "results.jsonl")); !os.IsNotExist(statErr) {
		t.Fatalf("live run wrote results before readiness: %v", statErr)
	}
}
