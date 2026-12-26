package eval

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/PLACEHOLDER/muxon/harness/internal/config"
	"github.com/PLACEHOLDER/muxon/harness/internal/director"
	"github.com/PLACEHOLDER/muxon/harness/internal/observability"
	"github.com/PLACEHOLDER/muxon/harness/internal/provider"
	"github.com/PLACEHOLDER/muxon/harness/internal/router"
	"github.com/PLACEHOLDER/muxon/harness/internal/security"
	"github.com/PLACEHOLDER/muxon/harness/internal/session"
	"github.com/PLACEHOLDER/muxon/harness/internal/subproc"
	"github.com/PLACEHOLDER/muxon/harness/internal/tools"
)

// TrialOptions controls one eval trial.
type TrialOptions struct {
	ModelID          string
	Provider         provider.Provider
	Manifest         *config.Manifest
	Trial            int
	RunID            string
	BlockID          string
	ArmID            string
	CellID           string
	AnalysisRole     string
	Overrides        map[string]string
	Features         *FeatureControls
	Timeout          time.Duration
	GraderTimeout    time.Duration
	SessionBudgetUSD float64
	ResultsPath      string
	MuxonVersion     string
	Trusted          bool
	TaskDir          string
	FixtureRoots     []string
	Workspace        string
	Prompt           string
	KeepWorkspace    bool
	HarnessSHA       string
	ManifestHash     string
	ProviderName     string
	ArtifactDir      string
	GradingExecutor  ContainerExecutor
	GradingImage     string
	GradingDigest    string
	RequireIsolation bool
}

// TrialResult is one finished trial.
type TrialResult struct {
	Row          ResultRow
	Outcome      director.Outcome
	Workspace    string
	CheckOutput  string
	budgetLocked bool
}

// RunTrial executes one attempted cell and classifies its terminal outcome.
func RunTrial(ctx context.Context, task Task, opt TrialOptions) (res TrialResult, retErr error) {
	start := time.Now()
	opt = normalizeTrial(opt)
	if opt.ArtifactDir == "" && opt.ResultsPath != "" {
		opt.ArtifactDir = filepath.Join(filepath.Dir(opt.ResultsPath), "artifacts", evalArtifactName(opt.CellID+"/"+task.ID))
	}
	res.Row = ResultRow{
		SchemaVersion: ResultSchemaVersion,
		RunID:         opt.RunID,
		BlockID:       opt.BlockID,
		ArmID:         opt.ArmID,
		CellID:        opt.CellID,
		TaskID:        task.ID,
		Trial:         opt.Trial,
		ModelID:       opt.ModelID,
		Provider:      opt.ProviderName,
		Repository:    task.Repository,
		Cluster:       task.Cluster,
		Stratum:       task.Stratum,
		HarnessSHA:    opt.HarnessSHA,
		ManifestHash:  opt.ManifestHash,
		Overrides:     opt.Overrides,
		ArtifactDir:   opt.ArtifactDir,
		Attempted:     true,
		UsageComplete: true,
		CostComplete:  true,
	}
	defer func() {
		if res.Row.Outcome == "" {
			res.Row.ApplyOutcome(OutcomeRuntimeError, false)
		}
		res.Row.WallS = time.Since(start).Seconds()
		res.Row.RecordedAt = time.Now().UTC()
		if !opt.KeepWorkspace && opt.Workspace == "" {
			res.Workspace = ""
		}
		if opt.ResultsPath != "" {
			if err := AppendResult(opt.ResultsPath, res.Row); err != nil {
				retErr = errors.Join(retErr, fmt.Errorf("write eval result: %w", err))
			}
		}
		if opt.ArtifactDir != "" {
			if err := writeEvalJSON(opt.ArtifactDir, "cell.json", res.Row); err != nil {
				retErr = errors.Join(retErr, fmt.Errorf("write cell artifact: %w", err))
			}
		}
	}()

	manifest, err := trialManifest(&opt)
	if err != nil {
		res.Row.Reason = err.Error()
		res.Row.ApplyOutcome(OutcomeRuntimeError, false)
		return res, err
	}
	res.Row.ModelID = modelID(manifest, opt.ModelID)
	res.Row.Provider = opt.ProviderName
	res.Row.ManifestHash = opt.ManifestHash

	ownWorkspace := opt.Workspace == ""
	work := opt.Workspace
	if ownWorkspace {
		work, err = prepareWorkspace(task, opt)
		if err != nil {
			res.Row.Reason = err.Error()
			res.Row.ApplyOutcome(OutcomeRuntimeError, false)
			return res, err
		}
		if !opt.KeepWorkspace {
			defer os.RemoveAll(work)
		}
	}
	res.Workspace = work
	candidate, err := prepareCandidateWorkspace(work)
	if err != nil {
		res.Row.Reason = err.Error()
		res.Row.ApplyOutcome(OutcomeRuntimeError, false)
		return res, err
	}
	defer candidate.Close()
	if opt.ArtifactDir != "" {
		if err := os.MkdirAll(opt.ArtifactDir, 0o700); err != nil {
			res.Row.Reason = err.Error()
			res.Row.ApplyOutcome(OutcomeRuntimeError, false)
			return res, err
		}
		if err := writeEvalArtifactAlways(opt.ArtifactDir, "trace.jsonl", ""); err != nil {
			res.Row.Reason = err.Error()
			res.Row.ApplyOutcome(OutcomeRuntimeError, false)
			return res, err
		}
	}

	if opt.RequireIsolation {
		reason := ""
		switch {
		case opt.GradingExecutor == nil:
			reason = "live grading requires a container executor; host execution is not allowed"
		case strings.TrimSpace(opt.GradingImage) == "" || strings.TrimSpace(opt.GradingDigest) == "":
			reason = "live grading requires a pinned container image digest"
		}
		if reason != "" {
			res.Row.Reason = reason
			res.Row.ApplyOutcome(OutcomeRuntimeError, false)
			return res, fmt.Errorf("%s", reason)
		}
	}

	res.Row.UsageComplete = false
	res.Row.CostComplete = false
	runCtx, cancel := trialContext(ctx, opt.Timeout)
	defer cancel()
	out, runErr := director.Run(runCtx, trialConfig(task, opt, manifest, work))
	res.Outcome = out
	res.Row.Reason = out.Reason
	var artifactErr error
	if sum, tracePath, err := observability.ReadLatestSessionCost(work); err == nil {
		res.Row.InputTokens = sum.InputTokens
		res.Row.OutputTokens = sum.OutputTokens
		res.Row.CachedTokens = sum.CachedTokens
		res.Row.CostUSD = sum.EnforcementCostUSD
		if sum.CallCount == 0 {
			res.Row.CostUSD = sum.TotalCostUSD
		}
		if sum.ListCostCalls == sum.CallCount && sum.CallCount > 0 {
			res.Row.ListCostUSD = costPointer(sum.TotalCostUSD)
		}
		if sum.InvoiceCostCalls == sum.CallCount && sum.CallCount > 0 {
			res.Row.InvoiceCostUSD = costPointer(sum.InvoiceCostUSD)
		}
		res.Row.ToolRounds = sum.ToolRounds
		res.Row.Escalations = sum.Escalations
		res.Row.MalformedToolCalls = sum.MalformedToolCalls
		res.Row.LoopsDetected = sum.LoopsDetected
		res.Row.SalvagedToolCalls = sum.SalvagedToolCalls
		res.Row.PatchApplies = sum.PatchApplies
		res.Row.WellFormedPatches = sum.WellFormedPatches
		res.Row.UsageComplete = sum.CallCount > 0 && sum.CompleteUsageCalls == sum.CallCount
		res.Row.CostComplete = sum.CallCount > 0 && sum.EnforcementCostCalls == sum.CallCount
		artifactErr = copyEvalArtifact(opt.ArtifactDir, "trace.jsonl", tracePath)
	}
	if err := candidate.Build(work); err != nil {
		artifactErr = errors.Join(artifactErr, err)
	}
	if err := writeEvalArtifactAlways(opt.ArtifactDir, "original.patch", security.RedactSecrets(candidate.originalPatch)); err != nil {
		artifactErr = errors.Join(artifactErr, err)
	}
	if err := writeEvalArtifactAlways(opt.ArtifactDir, "candidate.patch", security.RedactSecrets(candidate.patch)); err != nil {
		artifactErr = errors.Join(artifactErr, err)
	}

	classify := OutcomeInput{Scheduled: true, Attempted: true, DirectorState: string(out.State)}
	switch {
	case errors.Is(ctx.Err(), context.Canceled):
		classify.Cancelled = true
		res.Row.Reason = "cancelled"
	case errors.Is(runCtx.Err(), context.DeadlineExceeded):
		classify.AgentTimeout = true
		res.Row.TimeoutHit = true
		res.Row.Reason = "timeout"
	case out.State == director.StateCancelled:
		classify.Cancelled = true
	case artifactErr != nil:
		classify.RuntimeError = true
		res.Row.Reason = artifactErr.Error()
	case runErr != nil:
		var apiErr *provider.APIError
		if errors.As(runErr, &apiErr) {
			classify.ProviderError = true
		} else {
			classify.RuntimeError = true
		}
		res.Row.Reason = runErr.Error()
	case out.Reason == "budget_exhausted":
		classify.BudgetStopped = true
	case out.State != director.StateDone:
	case len(task.Check.Cmd) == 0:
		classify.RuntimeError = true
		res.Row.Reason = "independent check is required"
	default:
		graderTimeout := opt.GraderTimeout
		if graderTimeout <= 0 {
			graderTimeout = 2 * time.Minute
		}
		graderCtx, stopGrader := context.WithTimeout(ctx, graderTimeout)
		var output []byte
		var code int
		var checkErr error
		if opt.GradingExecutor != nil {
			output, code, checkErr = runContainerCheck(graderCtx, opt.GradingExecutor, opt.GradingImage, opt.GradingDigest, candidate.gradeDir, task, opt.TaskDir)
		} else {
			output, code, checkErr = runCheck(graderCtx, candidate.gradeDir, task, opt.TaskDir)
		}
		stopGrader()
		res.CheckOutput = string(output)
		if err := writeEvalArtifact(opt.ArtifactDir, "grader.log", security.RedactSecrets(res.CheckOutput)); err != nil {
			classify.RuntimeError = true
			res.Row.GraderError = err.Error()
		}
		res.Row.GraderExitCode = &code
		classify.GraderAttempted = true
		classify.GraderPassed = code == 0
		res.Row.PatchValid = code == 0
		switch {
		case errors.Is(ctx.Err(), context.Canceled):
			classify.Cancelled = true
			classify.GraderAttempted = false
			classify.GraderPassed = false
		case checkErr != nil:
			classify.GraderInvalid = true
			classify.GraderPassed = false
			res.Row.GraderError = checkErr.Error()
			if errors.Is(graderCtx.Err(), context.DeadlineExceeded) {
				res.Row.GraderError = "grader timeout"
			}
		}
	}
	outcome, valid := ClassifyOutcome(classify)
	res.Row.ApplyOutcome(outcome, valid)
	if outcome == OutcomeTimeout || outcome == OutcomeCancelled || outcome == OutcomeAgentLimit || outcome == OutcomeBudgetStopped {
		return res, nil
	}
	return res, runErr
}

func costPointer(value float64) *float64 {
	return &value
}

func normalizeTrial(opt TrialOptions) TrialOptions {
	if opt.Trial == 0 {
		opt.Trial = 1
	}
	if opt.HarnessSHA == "" {
		opt.HarnessSHA = HarnessSHA("")
	}
	return opt
}

func trialManifest(opt *TrialOptions) (*config.Manifest, error) {
	manifest := opt.Manifest
	var err error
	if manifest == nil {
		manifest, err = config.LoadMergedManifest()
		if err != nil {
			return nil, err
		}
	}
	manifest, err = applyOverrides(manifest, opt.ModelID, opt.Overrides)
	if err != nil {
		return nil, err
	}
	if opt.ManifestHash == "" {
		opt.ManifestHash = ManifestHash(manifest)
	}
	if opt.ProviderName == "" {
		opt.ProviderName = providerName(manifest, opt.ModelID)
	}
	return manifest, nil
}

func trialContext(ctx context.Context, timeout time.Duration) (context.Context, context.CancelFunc) {
	if timeout <= 0 {
		return ctx, func() {}
	}
	return context.WithTimeout(ctx, timeout)
}

func trialConfig(task Task, opt TrialOptions, manifest *config.Manifest, work string) director.Config {
	caps := director.DefaultCaps()
	if opt.SessionBudgetUSD > 0 {
		caps.CostBudgetUSD = opt.SessionBudgetUSD
	}
	goal := task.Prompt
	if opt.Prompt != "" {
		goal = opt.Prompt
	}
	cfg := director.Config{
		Goal:                goal,
		Workspace:           work,
		Trusted:             opt.Trusted,
		MuxonVersion:        opt.MuxonVersion,
		Provider:            opt.Provider,
		Manifest:            manifest,
		SessionID:           session.NewID(),
		Caps:                caps,
		RegisterAllTools:    true,
		WorkerModelOverride: opt.ModelID,
		EvalCellID:          opt.CellID,
		BenchmarkPolicy:     benchmarkPolicyFor(task),
	}
	if len(task.VerifyCmd) > 0 {
		cfg.VerifyArgv = append([]string(nil), task.VerifyCmd...)
	}
	if opt.Features != nil {
		cfg.DisableSalvage = !opt.Features.Salvage
		cfg.DisableCompaction = !opt.Features.Compaction
		cfg.DisableLoopDetection = !opt.Features.LoopDetection
		cfg.DisableVerificationFeedback = !opt.Features.VerificationFeedback
		cfg.DisableEscalation = !opt.Features.Escalation
	}
	return cfg
}

func benchmarkPolicyFor(task Task) *tools.BenchmarkPolicy {
	policy := &tools.BenchmarkPolicy{}
	if len(task.ProtectedPaths) > 0 {
		policy.ProtectedPaths = append([]string(nil), task.ProtectedPaths...)
	}
	return policy
}

func prepareWorkspace(task Task, opt TrialOptions) (string, error) {
	work, err := os.MkdirTemp("", "muxon-eval-"+task.ID+"-")
	if err != nil {
		return "", err
	}
	src, err := taskSource(task, opt)
	if err != nil {
		os.RemoveAll(work)
		return "", err
	}
	if src != "" {
		if _, err := copyTree(src, work); err != nil {
			os.RemoveAll(work)
			return "", err
		}
	}
	gitBaseline(work)
	return work, nil
}

func taskSource(task Task, opt TrialOptions) (string, error) {
	if task.Directory != "" {
		return findDir(task.Directory, append([]string{opt.TaskDir}, opt.FixtureRoots...))
	}
	if task.Fixture == "" {
		return "", fmt.Errorf("task %s needs fixture or directory", task.ID)
	}
	bases := fixtureCandidates(task.Fixture, opt.FixtureRoots)
	if opt.TaskDir != "" {
		bases = append([]string{
			filepath.Join(opt.TaskDir, "..", "fixtures"),
			filepath.Join(opt.TaskDir, "..", "..", "fixtures"),
		}, bases...)
	}
	return findDir(task.Fixture, bases)
}

func runCheck(ctx context.Context, work string, task Task, taskDir string) ([]byte, int, error) {
	copied, err := stageCheckFiles(work, task, taskDir)
	if err != nil {
		return nil, 0, err
	}
	defer removePaths(copied)
	if len(task.Check.Cmd) == 0 {
		return nil, 1, fmt.Errorf("task %s: check.cmd is empty", task.ID)
	}
	checkCtx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	return subproc.Run(checkCtx, work, task.Check.Cmd, nil)
}

func stageCheckFiles(work string, task Task, taskDir string) ([]string, error) {
	if task.Check.Files == "" {
		return nil, nil
	}
	src, err := findDir(task.Check.Files, []string{taskDir, filepath.Join(taskDir, ".."), "."})
	if err != nil {
		return nil, fmt.Errorf("task %s check files: %w", task.ID, err)
	}
	copied, err := copyTree(src, work)
	if err != nil {
		removePaths(copied)
		return nil, err
	}
	return copied, nil
}

func runContainerCheck(ctx context.Context, executor ContainerExecutor, image, digest, work string, task Task, taskDir string) ([]byte, int, error) {
	if len(task.Check.Cmd) == 0 {
		return nil, 1, fmt.Errorf("task %s: check.cmd is empty", task.ID)
	}
	copied, err := stageCheckFiles(work, task, taskDir)
	if err != nil {
		return nil, 0, err
	}
	defer removePaths(copied)
	result, err := executor.Run(ctx, ContainerSpec{
		Image: image, ImageDigest: digest, WorkDir: "/workspace",
		Argv: append([]string(nil), task.Check.Cmd...),
		Env: []string{
			"HOME=/tmp",
			"PATH=/usr/local/go/bin:/usr/local/bin:/usr/bin:/bin",
			"GOCACHE=/tmp/go-cache",
			"GOPATH=/tmp/go",
		},
		Network: false, ReadOnly: true, User: "65532:65532",
		CPUs: 2, MemoryMB: 2048, PIDs: 512,
		Mounts: []ContainerMount{{Source: work, Target: "/workspace"}},
		Tmpfs:  []string{"/tmp:rw,exec,size=1g"},
	})
	if err != nil {
		return nil, 0, fmt.Errorf("container grader: %w", err)
	}
	output := append(append([]byte{}, result.Stdout...), result.Stderr...)
	if result.TimedOut {
		return output, 1, fmt.Errorf("grader timeout in container")
	}
	return output, result.ExitCode, nil
}

func applyOverrides(m *config.Manifest, modelID string, ov map[string]string) (*config.Manifest, error) {
	if len(ov) == 0 {
		return m, nil
	}
	cp := *m
	cp.Models = append([]config.ModelDef(nil), m.Models...)
	if modelID == "" {
		if w, err := cp.ResolveRole("worker"); err == nil {
			modelID = w.ID
		}
	}
	md, err := cp.ResolveModel(modelID)
	if err != nil {
		return nil, err
	}
	for k, v := range ov {
		switch k {
		case "tool_protocol":
			md.Capabilities.ToolProtocol = v
		case "prompt_variant":
			md.Capabilities.PromptVariant = v
		case "edit_format":
			md.Capabilities.EditFormat = v
		case "structured_output":
			md.Capabilities.StructuredOut = v
		default:
			return nil, fmt.Errorf("unknown capability override %q", k)
		}
	}
	return &cp, nil
}

func modelID(m *config.Manifest, override string) string {
	if override != "" {
		return override
	}
	if w, err := m.ResolveRole("worker"); err == nil {
		return w.ID
	}
	return "worker"
}

func providerName(m *config.Manifest, modelID string) string {
	id := modelID
	if id == "" {
		if w, err := m.ResolveRole("worker"); err == nil {
			id = w.ID
		}
	}
	md, err := m.ResolveModel(id)
	if err != nil {
		return ""
	}
	return md.Provider
}

// HarnessSHA is the git commit of dir, or of the current directory, with -dirty
// when the tree has uncommitted changes.
func HarnessSHA(dir string) string {
	if dir == "" {
		dir, _ = os.Getwd()
	}
	out, err := exec.Command("git", "-C", dir, "rev-parse", "HEAD").Output()
	if err != nil {
		return "unknown"
	}
	sha := strings.TrimSpace(string(out))
	dirty, _ := exec.Command("git", "-C", dir, "status", "--porcelain").Output()
	if len(strings.TrimSpace(string(dirty))) > 0 {
		sha += "-dirty"
	}
	return sha
}

// ManifestHash is a short hash of the manifest JSON.
func ManifestHash(m *config.Manifest) string {
	b, err := json.Marshal(m)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:8])
}

// NewProvider builds a live provider for a manifest model id.
func NewProvider(m *config.Manifest, modelID string) (provider.Provider, error) {
	bind, err := router.ResolveWorker(m, modelID)
	if err != nil {
		return nil, err
	}
	return router.NewProvider(bind)
}
