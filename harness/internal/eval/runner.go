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

	"github.com/angelrdavila/muxon/harness/internal/config"
	"github.com/angelrdavila/muxon/harness/internal/director"
	"github.com/angelrdavila/muxon/harness/internal/observability"
	"github.com/angelrdavila/muxon/harness/internal/provider"
	"github.com/angelrdavila/muxon/harness/internal/router"
	"github.com/angelrdavila/muxon/harness/internal/security"
	"github.com/angelrdavila/muxon/harness/internal/session"
	"github.com/angelrdavila/muxon/harness/internal/subproc"
	"github.com/angelrdavila/muxon/harness/internal/tools"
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
	OnEvent          func(observability.Event)
}

// TrialResult is one finished trial.
type TrialResult struct {
	Row         ResultRow
	Outcome     director.Outcome
	Workspace   string
	CheckOutput string
}

// RunTrial executes one attempted cell and classifies its terminal outcome.
func RunTrial(ctx context.Context, task Task, opt TrialOptions) (res TrialResult, retErr error) {
	start := time.Now()
	opt = normalizeTrial(opt)
	if opt.ArtifactDir == "" && opt.ResultsPath != "" {
		opt.ArtifactDir = filepath.Join(filepath.Dir(opt.ResultsPath), "artifacts", evalArtifactName(opt.CellID+"/"+task.ID))
	}
	res.Row = newTrialRow(task, opt)
	defer func() {
		if err := finishTrial(&res, opt, start); err != nil {
			retErr = errors.Join(retErr, err)
		}
	}()
	retErr = executeTrial(ctx, task, &opt, &res)
	return res, retErr
}

func newTrialRow(task Task, opt TrialOptions) ResultRow {
	return ResultRow{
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
}

// finishTrial stamps the row and persists it, so every attempted cell leaves
// exactly one terminal result.
func finishTrial(res *TrialResult, opt TrialOptions, start time.Time) error {
	if res.Row.Outcome == "" {
		res.Row.ApplyOutcome(OutcomeRuntimeError, false)
	}
	res.Row.WallS = time.Since(start).Seconds()
	res.Row.RecordedAt = time.Now().UTC()
	if !opt.KeepWorkspace && opt.Workspace == "" {
		res.Workspace = ""
	}
	var errs error
	if opt.ResultsPath != "" {
		if err := AppendResult(opt.ResultsPath, res.Row); err != nil {
			errs = errors.Join(errs, fmt.Errorf("write eval result: %w", err))
		}
	}
	if opt.ArtifactDir != "" {
		if err := writeEvalJSON(opt.ArtifactDir, "cell.json", res.Row); err != nil {
			errs = errors.Join(errs, fmt.Errorf("write cell artifact: %w", err))
		}
	}
	return errs
}

func (r *TrialResult) failSetup(err error) error {
	r.Row.Reason = err.Error()
	r.Row.ApplyOutcome(OutcomeRuntimeError, false)
	return err
}

func executeTrial(ctx context.Context, task Task, opt *TrialOptions, res *TrialResult) error {
	manifest, err := trialManifest(opt)
	if err != nil {
		return res.failSetup(err)
	}
	res.Row.ModelID = modelID(manifest, opt.ModelID)
	res.Row.Provider = opt.ProviderName
	res.Row.ManifestHash = opt.ManifestHash

	work := opt.Workspace
	if work == "" {
		work, err = prepareWorkspace(task, *opt)
		if err != nil {
			return res.failSetup(err)
		}
		if !opt.KeepWorkspace {
			defer func() { _ = os.RemoveAll(work) }()
		}
	}
	res.Workspace = work
	candidate, err := prepareCandidateWorkspace(work)
	if err != nil {
		return res.failSetup(err)
	}
	defer candidate.Close()
	if err := initTrialArtifacts(opt.ArtifactDir); err != nil {
		return res.failSetup(err)
	}
	if err := checkIsolation(*opt); err != nil {
		return res.failSetup(err)
	}

	res.Row.UsageComplete = false
	res.Row.CostComplete = false
	runCtx, cancel := trialContext(ctx, opt.Timeout)
	defer cancel()
	run, err := newTrialSession(task, *opt, manifest, work)
	if err != nil {
		return res.failSetup(err)
	}
	out, runErr := director.Run(runCtx, run.cfg)
	res.Outcome = out
	res.Row.Reason = out.Reason
	evidenceErr := errors.Join(retainTrialEvidence(res, candidate, opt.ArtifactDir, work), run.logFailure())
	if errors.Is(runErr, errTurnsUsed) {
		runErr = nil
		res.Outcome.State = director.StateDone
		res.Outcome.Reason = "turns_used"
		res.Row.Reason = res.Outcome.Reason
	}
	if errors.Is(runErr, errRunBudget) {
		runErr = nil
		res.Row.Reason = reasonRunBudget
		// The refused call cost nothing, so the counted costs are complete.
		res.Row.CostComplete, res.Row.UsageComplete = true, true
	}

	classify, gradable := res.classifyRun(ctx, runCtx, runErr, evidenceErr)
	var problems []string
	if gradable && run.watcher != nil {
		problems = run.watcher.problems(task.Small.Expect, res.Outcome.Reason, res.Row.MalformedToolCalls, candidate.patch != "")
	}
	switch {
	case len(problems) > 0:
		classify.GraderAttempted = true
		if err := writeEvalArtifact(opt.ArtifactDir, "grader.log", security.RedactSecrets(strings.Join(problems, "\n"))); err != nil {
			classify.RuntimeError = true
			res.Row.GraderError = err.Error()
		}
		code := 1
		res.Row.GraderExitCode = &code
	case gradable && len(task.Check.Cmd) == 0 && run.watcher != nil:
		classify.GraderAttempted, classify.GraderPassed = true, true
	case gradable && len(task.Check.Cmd) == 0:
		classify.RuntimeError = true
		res.Row.Reason = "independent check is required"
	case gradable:
		gradeTrial(ctx, task, *opt, candidate.gradeDir, res, &classify)
	}
	outcome, valid := ClassifyOutcome(classify)
	res.Row.ApplyOutcome(outcome, valid)
	switch outcome {
	case OutcomeTimeout, OutcomeCancelled, OutcomeAgentLimit, OutcomeBudgetStopped:
		return nil
	}
	return runErr
}

func initTrialArtifacts(dir string) error {
	if dir == "" {
		return nil
	}
	return writeEvalArtifactAlways(dir, "trace.jsonl", "")
}

// checkIsolation fails before inference when live grading has no pinned
// container to run in.
func checkIsolation(opt TrialOptions) error {
	if !opt.RequireIsolation {
		return nil
	}
	if opt.GradingExecutor == nil {
		return errors.New("live grading requires a container executor; host execution is not allowed")
	}
	if strings.TrimSpace(opt.GradingImage) == "" || strings.TrimSpace(opt.GradingDigest) == "" {
		return errors.New("live grading requires a pinned container image digest")
	}
	return nil
}

// retainTrialEvidence records usage, builds the candidate, and keeps the trace
// and patches.
func retainTrialEvidence(res *TrialResult, candidate *candidateWorkspace, dir, work string) error {
	var errs error
	if sum, tracePath, err := observability.ReadLatestSessionCost(work); err == nil {
		recordTrialUsage(&res.Row, sum)
		errs = copyEvalArtifact(dir, "trace.jsonl", tracePath)
	}
	if err := candidate.Build(work); err != nil {
		errs = errors.Join(errs, err)
	}
	if err := writeEvalArtifactAlways(dir, "original.patch", security.RedactSecrets(candidate.originalPatch)); err != nil {
		errs = errors.Join(errs, err)
	}
	if err := writeEvalArtifactAlways(dir, "candidate.patch", security.RedactSecrets(candidate.patch)); err != nil {
		errs = errors.Join(errs, err)
	}
	return errs
}

func recordTrialUsage(row *ResultRow, sum observability.SessionCostSummary) {
	row.InputTokens = sum.InputTokens
	row.OutputTokens = sum.OutputTokens
	row.CachedTokens = sum.CachedTokens
	row.CostUSD = sum.EnforcementCostUSD
	if sum.CallCount == 0 {
		row.CostUSD = sum.TotalCostUSD
	}
	if sum.ListCostCalls == sum.CallCount && sum.CallCount > 0 {
		row.ListCostUSD = costPointer(sum.TotalCostUSD)
	}
	if sum.InvoiceCostCalls == sum.CallCount && sum.CallCount > 0 {
		row.InvoiceCostUSD = costPointer(sum.InvoiceCostUSD)
	}
	row.ToolRounds = sum.ToolRounds
	row.Escalations = sum.Escalations
	row.MalformedToolCalls = sum.MalformedToolCalls
	row.LoopsDetected = sum.LoopsDetected
	row.SalvagedToolCalls = sum.SalvagedToolCalls
	row.PatchApplies = sum.PatchApplies
	row.WellFormedPatches = sum.WellFormedPatches
	row.UsageComplete = sum.CallCount > 0 && sum.CompleteUsageCalls == sum.CallCount
	row.CostComplete = sum.CallCount > 0 && sum.EnforcementCostCalls == sum.CallCount
}

// classifyRun maps a finished director run to outcome evidence. The second
// result reports whether the candidate is eligible for grading.
func (r *TrialResult) classifyRun(ctx, runCtx context.Context, runErr, evidenceErr error) (OutcomeInput, bool) {
	in := OutcomeInput{Scheduled: true, Attempted: true, DirectorState: r.Outcome.State}
	switch {
	case errors.Is(ctx.Err(), context.Canceled):
		in.Cancelled = true
		r.Row.Reason = "cancelled"
	case errors.Is(runCtx.Err(), context.DeadlineExceeded):
		in.AgentTimeout = true
		r.Row.TimeoutHit = true
		r.Row.Reason = "timeout"
	case r.Outcome.State == director.StateCancelled:
		in.Cancelled = true
	case errors.Is(evidenceErr, errProtectedChange):
		in.DirectorState = director.StateFailed
		r.Row.ProtectedFilesChanged = true
		r.Row.Reason = evidenceErr.Error()
	case evidenceErr != nil:
		in.RuntimeError = true
		r.Row.Reason = evidenceErr.Error()
	case runErr != nil && modelStopped(r.Outcome.Reason):
		r.Row.Reason = runErr.Error()
	case runErr != nil:
		var apiErr *provider.APIError
		in.ProviderError = errors.As(runErr, &apiErr)
		in.RuntimeError = !in.ProviderError
		r.Row.Reason = runErr.Error()
	case r.Outcome.Reason == "budget_exhausted" || r.Row.Reason == reasonRunBudget:
		in.BudgetStopped = true
	default:
		return in, r.Outcome.State == director.StateDone
	}
	return in, false
}

// modelStopped reports whether the model ended the session by not writing a
// usable tool call. That is a failed trial, not a muxon error.
func modelStopped(reason string) bool {
	return reason == "tool_parse_exhausted" || reason == "no_tool_call"
}

func gradeTrial(ctx context.Context, task Task, opt TrialOptions, gradeDir string, res *TrialResult, in *OutcomeInput) {
	timeout := opt.GraderTimeout
	if timeout <= 0 {
		timeout = 2 * time.Minute
	}
	graderCtx, stop := context.WithTimeout(ctx, timeout)
	defer stop()
	var output []byte
	var code int
	var checkErr error
	if opt.GradingExecutor != nil {
		output, code, checkErr = runContainerCheck(graderCtx, opt.GradingExecutor, opt.GradingImage, opt.GradingDigest, gradeDir, task, opt.TaskDir)
	} else {
		output, code, checkErr = runCheck(graderCtx, gradeDir, task, opt.TaskDir)
	}
	timedOut := errors.Is(graderCtx.Err(), context.DeadlineExceeded)
	res.CheckOutput = string(output)
	if err := writeEvalArtifact(opt.ArtifactDir, "grader.log", security.RedactSecrets(res.CheckOutput)); err != nil {
		in.RuntimeError = true
		res.Row.GraderError = err.Error()
	}
	res.Row.GraderExitCode = &code
	res.Row.PatchValid = code == 0
	if errors.Is(ctx.Err(), context.Canceled) {
		in.Cancelled = true
		return
	}
	in.GraderAttempted = true
	in.GraderPassed = code == 0 && checkErr == nil
	if checkErr != nil {
		in.GraderInvalid = true
		res.Row.GraderError = checkErr.Error()
		if timedOut {
			res.Row.GraderError = "grader timeout"
		}
	}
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

// LoadManifest returns the models of muxon and of the user for evals. They run with API
// keys only, because a sign-in lets the user's own plan pay, and its models and limits
// would change the results.
func LoadManifest() (*config.Manifest, error) {
	manifest, err := config.LoadMergedManifest()
	if err != nil {
		return nil, err
	}
	manifest.KeysOnly()
	return manifest, nil
}

func trialManifest(opt *TrialOptions) (*config.Manifest, error) {
	manifest := opt.Manifest
	var err error
	if manifest == nil {
		manifest, err = LoadManifest()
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

// reasonRunBudget marks a trial that errRunBudget ended.
const reasonRunBudget = "run_budget"

// trialSession is a session config plus what watches the session.
type trialSession struct {
	cfg     director.Config
	watcher *checkWatcher
	logger  *callLogger
}

func newTrialSession(task Task, opt TrialOptions, manifest *config.Manifest, work string) (*trialSession, error) {
	s := &trialSession{cfg: trialConfig(task, opt, manifest, work)}
	if s.cfg.Provider != nil && opt.ArtifactDir != "" {
		s.logger = newCallLogger(s.cfg.Provider, opt.ArtifactDir)
		s.cfg.Provider = s.logger
	}
	s.cfg.OnEvent = opt.OnEvent
	if task.Small == nil {
		return s, nil
	}
	var err error
	s.watcher, err = prepareCheck(&s.cfg, task.Small, opt.ModelID)
	return s, err
}

func (s *trialSession) logFailure() error {
	if s.logger == nil {
		return nil
	}
	return s.logger.failure()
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
		DatabasePath:        filepath.Join(work, ".muxon", "history.sqlite"),
		Caps:                caps,
		RegisterAllTools:    true,
		TraceToolDetails:    true,
		WorkerModelOverride: opt.ModelID,
		EvalCellID:          opt.CellID,
		BenchmarkPolicy:     benchmarkPolicyFor(task),
		// The score belongs to the arm's own model, so nothing takes over from it
		// unless the arm asks for that.
		DisableEscalation: true,
		// An arm runs with the protocol that its report names.
		DisableToolTrial: true,
		DisableSkills:    true,
		DisablePreview:   true,
	}
	if len(task.VerifyCmd) > 0 {
		cfg.VerifyArgv = append([]string(nil), task.VerifyCmd...)
	}
	if opt.Features != nil {
		cfg.DisableSalvage = !opt.Features.Salvage
		cfg.DisableCompaction = !opt.Features.Compaction
		cfg.DisableLoopDetection = !opt.Features.LoopDetection
		cfg.DisableVerificationFeedback = !opt.Features.VerificationFeedback
		cfg.DisableEscalation = !opt.Features.Escalation || !opt.Features.Explicit("escalation")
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
	work, err := os.MkdirTemp("", "muxon-eval-"+strings.ReplaceAll(task.ID, "/", "-")+"-")
	if err != nil {
		return "", err
	}
	src := ""
	if task.Small != nil {
		_, err = writeFiles(work, task.Small.Files)
	} else {
		src, err = taskSource(task, opt)
	}
	if err != nil {
		_ = os.RemoveAll(work)
		return "", err
	}
	if src != "" {
		if _, err := copyTree(src, work); err != nil {
			_ = os.RemoveAll(work)
			return "", err
		}
	}
	// Without git the goal still runs, only without a repository.
	_ = gitBaseline(work)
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
	if task.Small != nil {
		written, err := writeFiles(work, task.Small.Hidden)
		if err != nil {
			removePaths(written)
			return nil, err
		}
		return written, nil
	}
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
			md.Capabilities.ToolProtocol, md.Capabilities.ProtocolAssumed = v, false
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
	dirty, _ := exec.Command("git", append([]string{"-C", dir, "status", "--porcelain", "--"}, harnessPaths...)...).Output() //nolint:gosec // G204: fixed git arguments on the harness directory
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
