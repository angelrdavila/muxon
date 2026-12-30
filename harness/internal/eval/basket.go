package eval

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/PLACEHOLDER/muxon/harness/internal/config"
	"github.com/PLACEHOLDER/muxon/harness/internal/director"
	"github.com/PLACEHOLDER/muxon/harness/internal/provider"
	"github.com/PLACEHOLDER/muxon/harness/internal/session"
)

// ModelSpec is one arm of an experiment matrix.
type ModelSpec struct {
	ArmID     string            `yaml:"arm_id,omitempty" json:"arm_id,omitempty"`
	ModelID   string            `yaml:"model_id" json:"model_id"`
	Overrides map[string]string `yaml:"overrides,omitempty" json:"overrides,omitempty"`
	Features  map[string]bool   `yaml:"features,omitempty" json:"features,omitempty"`
	Provider  provider.Provider `yaml:"-" json:"-"`
	controls  FeatureControls
}

func (m ModelSpec) effectiveArmID() string {
	if m.ArmID != "" {
		return m.ArmID
	}
	if len(m.Overrides) == 0 && len(m.Features) == 0 {
		return m.ModelID
	}
	sum := sha256.Sum256([]byte(overrideKey(m.Overrides) + featureKey(m.Features)))
	return fmt.Sprintf("%s-%x", m.ModelID, sum[:4])
}

// Matrix is an experiment block containing uniquely named arms.
type Matrix struct {
	BlockID      string      `yaml:"block_id,omitempty" json:"block_id,omitempty"`
	AnalysisRole string      `yaml:"analysis_role,omitempty" json:"analysis_role,omitempty"`
	Frozen       bool        `yaml:"frozen,omitempty" json:"frozen,omitempty"`
	Models       []ModelSpec `yaml:"models" json:"models"`
}

// BasketOptions controls a multi-task, multi-arm run.
type BasketOptions struct {
	Trials          int
	Concurrency     int
	BudgetUSD       float64
	OutputDir       string
	MuxonVersion    string
	Trusted         bool
	Dataset         string
	DatasetVersion  string
	RunID           string
	BlockID         string
	AnalysisRole    string
	Frozen          bool
	BootstrapSeed   int64
	ProviderFor     func(modelID string) (provider.Provider, error)
	Manifest        *config.Manifest
	Progress        *TrialProgress
	GraderVersion   string
	ContainerImage  string
	Live            bool
	GradingExecutor ContainerExecutor
	GradingImage    string
	Rerun           *RerunOf
	// TimeoutFactor multiplies the time limit of each trial. Zero means one.
	TimeoutFactor int
}

// TaskIdentity records the analysis metadata for one task.
type TaskIdentity struct {
	TaskID     string `json:"task_id"`
	Repository string `json:"repository,omitempty"`
	Cluster    string `json:"cluster,omitempty"`
	Stratum    string `json:"stratum,omitempty"`
	Areas      []Area `json:"areas,omitempty"`
	TaskHash   string `json:"task_hash,omitempty"`
	GraderHash string `json:"grader_hash,omitempty"`
}

// RunHeader is the run.json written next to results.jsonl.
type RunHeader struct {
	SchemaVersion    string         `json:"schema_version"`
	RunID            string         `json:"run_id"`
	BlockID          string         `json:"block_id"`
	AnalysisRole     string         `json:"analysis_role"`
	AnalysisVersion  string         `json:"analysis_version"`
	Frozen           bool           `json:"frozen"`
	Dataset          string         `json:"dataset"`
	DatasetVersion   string         `json:"dataset_version"`
	Models           []string       `json:"models"`
	Arms             []ModelSpec    `json:"arms"`
	Tasks            []TaskIdentity `json:"tasks"`
	Trials           int            `json:"trials"`
	ExpectedCells    int            `json:"expected_cells"`
	AttemptedCells   int            `json:"attempted_cells"`
	TerminalCells    int            `json:"terminal_cells"`
	ValidScoredCells int            `json:"valid_scored_cells"`
	InvalidCells     int            `json:"invalid_cells"`
	Complete         bool           `json:"complete"`
	CostComplete     bool           `json:"cost_complete"`
	HarnessSHA       string         `json:"harness_sha"`
	HarnessDirtyHash string         `json:"harness_dirty_hash,omitempty"`
	ManifestHash     string         `json:"manifest_hash"`
	DatasetHash      string         `json:"dataset_hash,omitempty"`
	MatrixHash       string         `json:"matrix_hash,omitempty"`
	GraderVersion    string         `json:"grader_version,omitempty"`
	ContainerImage   string         `json:"container_image,omitempty"`
	Environment      RunEnvironment `json:"environment,omitempty"`
	ArtifactRoot     string         `json:"artifact_root,omitempty"`
	BootstrapSeed    int64          `json:"bootstrap_seed"`
	StartedAt        time.Time      `json:"started_at"`
	BudgetUSD        float64        `json:"budget_usd,omitempty"`
	StoppedReason    string         `json:"stopped_reason,omitempty"`
	Rerun            *RerunOf       `json:"rerun,omitempty"`
	// Settings are the capabilities each arm ran with, after its overrides.
	Settings map[string]config.Capabilities `json:"settings,omitempty"`
	Limits   director.SessionCaps           `json:"limits,omitzero"`
}

// PlannedCell is one immutable scheduled experiment cell.
type PlannedCell struct {
	CellID        string `json:"cell_id"`
	BlockID       string `json:"block_id"`
	ArmID         string `json:"arm_id"`
	TaskID        string `json:"task_id"`
	Replicate     int    `json:"replicate"`
	ScheduleIndex int    `json:"schedule_index"`
	TimeBlock     int    `json:"time_block"`
	Repository    string `json:"repository,omitempty"`
	Cluster       string `json:"cluster,omitempty"`
	Stratum       string `json:"stratum,omitempty"`
}

// LoadMatrix reads a matrix YAML file.
func LoadMatrix(path string) (Matrix, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return Matrix{}, err
	}
	var m Matrix
	if err := yaml.Unmarshal(b, &m); err != nil {
		return Matrix{}, err
	}
	if len(m.Models) == 0 {
		return Matrix{}, fmt.Errorf("matrix %s has no models", path)
	}
	seen := map[string]bool{}
	for _, model := range m.Models {
		arm := model.effectiveArmID()
		if arm == "" {
			return Matrix{}, fmt.Errorf("matrix %s has an empty arm", path)
		}
		if seen[arm] {
			return Matrix{}, fmt.Errorf("matrix %s has duplicate arm %q", path, arm)
		}
		seen[arm] = true
	}
	return m, nil
}

// RunBasket runs every planned cell and records every terminal outcome.
func RunBasket(ctx context.Context, tasks []PreparedTask, models []ModelSpec, opt BasketOptions) (RunHeader, []ResultRow, error) {
	opt = normalizeBasket(opt)
	gradingDigest := ""
	if opt.Live {
		ready, readyErr := CheckLiveReadiness(ctx, opt.GradingExecutor, opt.GradingImage)
		if readyErr != nil {
			return RunHeader{}, nil, fmt.Errorf("live readiness: %w", readyErr)
		}
		gradingDigest = ready.ImageDigest
		opt.ContainerImage = ready.ImageDigest
	}
	manifest, models, err := basketManifest(&opt, models)
	if err != nil {
		return RunHeader{}, nil, err
	}
	if opt.BlockID == "" {
		opt.BlockID = opt.RunID
	}
	jobs, err := basketJobs(opt.BlockID, models, tasks, opt.Trials)
	if err != nil {
		return RunHeader{}, nil, err
	}
	header := newRunHeader(opt, manifest, models, tasks)
	header.ExpectedCells = len(jobs)
	runDir := filepath.Join(opt.OutputDir, "runs", opt.RunID)
	if err := os.MkdirAll(runDir, 0o755); err != nil {
		return header, nil, err
	}
	resultsPath := filepath.Join(runDir, "results.jsonl")
	if err := writePlannedCells(filepath.Join(runDir, "cells.jsonl"), jobs); err != nil {
		return header, nil, err
	}
	if err := writeHeader(filepath.Join(runDir, "run.json"), header); err != nil {
		return header, nil, err
	}

	if opt.Progress != nil {
		opt.Progress.SetTotal(len(jobs))
		opt.Progress.Banner(opt.RunID, len(jobs))
	}
	state := &basketState{
		money:         runMoney{limit: opt.BudgetUSD},
		header:        &header,
		opt:           opt,
		manifest:      manifest,
		resultsPath:   resultsPath,
		gradingDigest: gradingDigest,
	}
	jobCh := make(chan basketJob)
	go state.produce(ctx, jobs, jobCh)
	workers := min(opt.Concurrency, len(jobs))
	if workers < 1 {
		workers = 1
	}
	var wg sync.WaitGroup
	for range workers {
		wg.Go(func() { state.work(ctx, jobCh) })
	}
	wg.Wait()
	header.TerminalCells = len(state.rows)
	header.Complete = header.TerminalCells == header.ExpectedCells && header.StoppedReason == "" && state.runErr == nil && header.CostComplete
	if err := writeHeader(filepath.Join(runDir, "run.json"), header); err != nil {
		state.runErr = errors.Join(state.runErr, err)
	}
	return header, state.rows, state.runErr
}

type basketJob struct {
	task  PreparedTask
	model ModelSpec
	cell  PlannedCell
}

type basketState struct {
	mu            sync.Mutex
	money         runMoney
	stopped       bool
	rows          []ResultRow
	runErr        error
	header        *RunHeader
	opt           BasketOptions
	manifest      *config.Manifest
	resultsPath   string
	gradingDigest string
}

func normalizeBasket(opt BasketOptions) BasketOptions {
	if opt.Trials <= 0 {
		opt.Trials = 1
	}
	if opt.Concurrency <= 0 {
		opt.Concurrency = 1
	}
	if opt.Dataset == "" {
		opt.Dataset = "muxon-basket"
	}
	if opt.DatasetVersion == "" {
		opt.DatasetVersion = "1"
	}
	if opt.RunID == "" {
		opt.RunID = session.NewID()
	}
	if opt.BlockID == "" {
		opt.BlockID = opt.RunID
	}
	if opt.AnalysisRole == "" {
		opt.AnalysisRole = AnalysisRoleDevelopment
	}
	if opt.BootstrapSeed == 0 {
		opt.BootstrapSeed = 1
	}
	if opt.OutputDir == "" {
		opt.OutputDir = filepath.Join(".muxon", "eval")
	}
	return opt
}

func basketManifest(opt *BasketOptions, models []ModelSpec) (*config.Manifest, []ModelSpec, error) {
	manifest := opt.Manifest
	var err error
	if manifest == nil {
		manifest, err = config.LoadMergedManifest()
		if err != nil {
			return nil, nil, err
		}
	}
	if len(models) == 0 {
		id := ""
		if w, err := manifest.ResolveRole("worker"); err == nil {
			id = w.ID
		}
		models = []ModelSpec{{ModelID: id}}
	}
	seen := map[string]bool{}
	for i := range models {
		model := models[i]
		arm := model.effectiveArmID()
		if arm == "" || seen[arm] {
			return nil, nil, fmt.Errorf("duplicate or empty arm %q", arm)
		}
		seen[arm] = true
		controls, err := ParseFeatureControls(model.Features)
		if err != nil {
			return nil, nil, fmt.Errorf("arm %s: %w", arm, err)
		}
		effective, err := applyOverrides(manifest, model.ModelID, model.Overrides)
		if err != nil {
			return nil, nil, fmt.Errorf("arm %s: %w", arm, err)
		}
		md, err := resolveArmModel(effective, model.ModelID)
		if err != nil {
			return nil, nil, fmt.Errorf("arm %s: %w", arm, err)
		}
		if err := ValidateArmFeatures(model, md.Capabilities.ToolProtocol); err != nil {
			return nil, nil, fmt.Errorf("arm %s: %w", arm, err)
		}
		models[i].controls = controls
	}
	return manifest, models, nil
}

func resolveArmModel(manifest *config.Manifest, modelID string) (*config.ModelDef, error) {
	if modelID != "" {
		return manifest.ResolveModel(modelID)
	}
	worker, err := manifest.ResolveRole("worker")
	if err != nil {
		return nil, err
	}
	return worker, nil
}

func newRunHeader(opt BasketOptions, manifest *config.Manifest, models []ModelSpec, tasks []PreparedTask) RunHeader {
	header := RunHeader{
		SchemaVersion:    ResultSchemaVersion,
		RunID:            opt.RunID,
		BlockID:          opt.BlockID,
		AnalysisRole:     opt.AnalysisRole,
		AnalysisVersion:  AnalysisVersion,
		Frozen:           opt.Frozen,
		Dataset:          opt.Dataset,
		DatasetVersion:   opt.DatasetVersion,
		Trials:           opt.Trials,
		HarnessSHA:       HarnessSHA(""),
		HarnessDirtyHash: HarnessDirtyHash(""),
		ManifestHash:     ManifestHash(manifest),
		DatasetHash:      DatasetContentHash(tasks),
		MatrixHash:       MatrixContentHash(models),
		GraderVersion:    opt.GraderVersion,
		ContainerImage:   opt.ContainerImage,
		Environment:      RuntimeEnvironment(),
		ArtifactRoot:     filepath.Join(opt.OutputDir, "runs", opt.RunID, "artifacts"),
		BootstrapSeed:    opt.BootstrapSeed,
		StartedAt:        time.Now().UTC(),
		BudgetUSD:        opt.BudgetUSD,
		CostComplete:     true,
		Rerun:            opt.Rerun,
		Settings:         map[string]config.Capabilities{},
		Limits:           director.DefaultCaps(),
		Arms:             append([]ModelSpec(nil), models...),
	}
	for _, m := range models {
		header.Models = append(header.Models, m.ModelID)
		if effective, err := applyOverrides(manifest, m.ModelID, m.Overrides); err == nil {
			if model, err := resolveArmModel(effective, m.ModelID); err == nil {
				header.Settings[m.effectiveArmID()] = model.Capabilities
			}
		}
	}
	for _, task := range tasks {
		header.Tasks = append(header.Tasks, TaskIdentity{
			TaskID:     task.Task.ID,
			Repository: task.Task.Repository,
			Cluster:    task.Task.Cluster,
			Stratum:    task.Task.Stratum,
			Areas:      task.Task.Areas,
			TaskHash:   TaskContentHash(task.Task),
			GraderHash: GraderContentHash(task.Task, task.TaskDir),
		})
	}
	return header
}

func basketJobs(blockID string, models []ModelSpec, tasks []PreparedTask, trials int) ([]basketJob, error) {
	var jobs []basketJob
	for _, task := range tasks {
		for trial := 1; trial <= trials; trial++ {
			for _, model := range models {
				armID := model.effectiveArmID()
				cell := PlannedCell{
					CellID: MakeCellID(blockID, armID, task.Task.ID, trial), BlockID: blockID, ArmID: armID,
					TaskID: task.Task.ID, Replicate: trial, ScheduleIndex: len(jobs), TimeBlock: trial,
					Repository: task.Task.Repository, Cluster: task.Task.Cluster, Stratum: task.Task.Stratum,
				}
				jobs = append(jobs, basketJob{task: task, model: model, cell: cell})
			}
		}
	}
	return jobs, nil
}

func writePlannedCells(path string, jobs []basketJob) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644) //nolint:gosec // G304: path is the operator-chosen run directory
	if err != nil {
		return fmt.Errorf("create planned cells: %w", err)
	}
	enc := json.NewEncoder(f)
	for _, job := range jobs {
		if err := enc.Encode(job.cell); err != nil {
			_ = f.Close()
			return fmt.Errorf("write planned cells: %w", err)
		}
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("close planned cells: %w", err)
	}
	return nil
}

func (s *basketState) produce(ctx context.Context, jobs []basketJob, jobCh chan<- basketJob) {
	defer close(jobCh)
	for _, j := range jobs {
		select {
		case <-ctx.Done():
			for remaining := j.cell.ScheduleIndex; remaining < len(jobs); remaining++ {
				jobCh <- jobs[remaining]
			}
			return
		case jobCh <- j:
		}
	}
}

func (s *basketState) work(ctx context.Context, jobCh <-chan basketJob) {
	for j := range jobCh {
		idx := s.opt.Progress.Start(j.task.Task.ID, j.model.ModelID, j.cell.Replicate)
		res := s.runJob(ctx, j)
		s.finish(res)
		if res.Row.Outcome == OutcomeProviderError || res.Row.Outcome == OutcomeRuntimeError || res.Row.Outcome == OutcomeGraderInvalid {
			s.opt.Progress.Error(idx, j.task.Task.ID, j.model.ModelID, j.cell.Replicate, errors.New(res.Row.Reason))
			continue
		}
		s.opt.Progress.Done(idx, res.Row)
	}
}

func (s *basketState) baseRow(j basketJob) ResultRow {
	return ResultRow{
		SchemaVersion: ResultSchemaVersion,
		RunID:         s.opt.RunID, BlockID: s.opt.BlockID, ArmID: j.cell.ArmID, CellID: j.cell.CellID,
		TaskID: j.task.Task.ID, Trial: j.cell.Replicate, ModelID: j.model.ModelID,
		Repository: j.task.Task.Repository, Cluster: j.task.Task.Cluster, Stratum: j.task.Task.Stratum,
		HarnessSHA: s.header.HarnessSHA, ManifestHash: s.header.ManifestHash, Overrides: j.model.Overrides,
	}
}

func (s *basketState) runJob(ctx context.Context, j basketJob) TrialResult {
	res := TrialResult{Row: s.baseRow(j)}
	s.mu.Lock()
	stopBudget := s.stopped && s.header.StoppedReason == "budget"
	stopUnknownCost := s.stopped && s.header.StoppedReason == "cost_unknown"
	s.mu.Unlock()
	switch {
	case ctx.Err() != nil:
		res.Row.ApplyOutcome(OutcomeCancelled, false)
		res.Row.Reason = "cancelled"
		return res
	case stopBudget:
		res.Row.ApplyOutcome(OutcomeBudgetStopped, false)
		res.Row.Reason = "budget"
		return res
	case stopUnknownCost:
		res.Row.ApplyOutcome(OutcomeNotRun, false)
		res.Row.Reason = "cost_unknown"
		return res
	}

	prov := j.model.Provider
	if s.opt.ProviderFor != nil {
		p, err := s.opt.ProviderFor(j.model.ModelID)
		if err != nil {
			res.Row.Attempted = true
			res.Row.UsageComplete = true
			res.Row.CostComplete = true
			res.Row.Reason = err.Error()
			res.Row.ApplyOutcome(OutcomeProviderError, false)
			return res
		}
		prov = p
	}
	if prov != nil {
		prov = &budgetProvider{Provider: prov, money: &s.money}
	}
	trialRes, _ := RunTrial(ctx, j.task.Task, TrialOptions{
		ModelID: j.model.ModelID, Provider: prov, Manifest: s.manifest, Trial: j.cell.Replicate,
		RunID: s.opt.RunID, BlockID: s.opt.BlockID, ArmID: j.cell.ArmID, CellID: j.cell.CellID,
		AnalysisRole: s.opt.AnalysisRole, Overrides: j.model.Overrides,
		Features:         &j.model.controls,
		Timeout:          time.Duration(j.task.Task.TimeoutS*max(s.opt.TimeoutFactor, 1)) * time.Second,
		SessionBudgetUSD: s.priceGuard(j.model.ModelID), MuxonVersion: s.opt.MuxonVersion,
		Trusted: s.opt.Trusted, TaskDir: j.task.TaskDir,
		HarnessSHA: s.header.HarnessSHA, ManifestHash: s.header.ManifestHash,
		ArtifactDir:      filepath.Join(s.opt.OutputDir, "runs", s.opt.RunID, "artifacts", evalArtifactName(j.cell.CellID)),
		GradingExecutor:  s.opt.GradingExecutor,
		GradingImage:     s.opt.GradingImage,
		GradingDigest:    s.gradingDigest,
		RequireIsolation: s.opt.Live,
		OnEvent:          s.money.watch(s.opt.Progress.Watch(j.task.Task.ID, j.cell.Replicate)),
	})
	return trialRes
}

func (s *basketState) finish(res TrialResult) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if res.Row.Outcome == "" {
		res.Row.ApplyOutcome(OutcomeRuntimeError, false)
	}
	s.rows = append(s.rows, res.Row)
	if res.Row.Attempted {
		s.header.AttemptedCells++
	}
	if res.Row.ValidScored {
		s.header.ValidScoredCells++
	}
	if res.Row.Outcome == OutcomeGraderInvalid || res.Row.Outcome == OutcomeRuntimeError {
		s.header.InvalidCells++
	}
	if res.Row.Attempted && !res.Row.CostComplete && s.opt.BudgetUSD > 0 {
		s.header.CostComplete = false
		s.stopped = true
		s.header.StoppedReason = "cost_unknown"
	}
	if s.opt.BudgetUSD > 0 && s.money.usedUp() && s.header.StoppedReason == "" {
		s.stopped = true
		s.header.StoppedReason = "budget"
	}
	if err := AppendResult(s.resultsPath, res.Row); err != nil {
		s.runErr = errors.Join(s.runErr, err)
		s.stopped = true
		if s.header.StoppedReason == "" {
			s.header.StoppedReason = "result_write"
		}
	}
}

func writeHeader(path string, header RunHeader) error {
	b, err := json.MarshalIndent(header, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(b, '\n'), 0o644)
}

// WriteRunHeader writes a run.json manifest.
func WriteRunHeader(path string, header RunHeader) error {
	return writeHeader(path, header)
}

// LoadRunHeader reads a run.json manifest.
func LoadRunHeader(path string) (RunHeader, error) {
	data, err := os.ReadFile(path) //nolint:gosec // G304: path is an operator-chosen results directory
	if err != nil {
		return RunHeader{}, err
	}
	var header RunHeader
	if err := json.Unmarshal(data, &header); err != nil {
		return RunHeader{}, err
	}
	return header, nil
}

// LatestRunID returns the directory name of the run that started last. Runs that
// started at the same moment are ordered by name.
func LatestRunID(outputDir string) (string, error) {
	dir := filepath.Join(outputDir, "runs")
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", err
	}
	latest := ""
	var latestStart time.Time
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		started, err := runStart(filepath.Join(dir, e.Name()))
		if err != nil {
			return "", err
		}
		if latest == "" || !started.Before(latestStart) {
			latest, latestStart = e.Name(), started
		}
	}
	if latest == "" {
		return "", fmt.Errorf("no eval runs in %s", dir)
	}
	return latest, nil
}

// runStart returns when the run in dir started. A run whose header is missing,
// broken or has no start time counts from the last change of its directory, so
// that loading it can still report the problem.
func runStart(dir string) (time.Time, error) {
	header, err := LoadRunHeader(filepath.Join(dir, "run.json"))
	if err == nil && !header.StartedAt.IsZero() {
		return header.StartedAt, nil
	}
	info, err := os.Stat(dir)
	if err != nil {
		return time.Time{}, err
	}
	return info.ModTime(), nil
}

func featureKey(features map[string]bool) string {
	if len(features) == 0 {
		return ""
	}
	keys := make([]string, 0, len(features))
	for key := range features {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	out := ""
	for _, key := range keys {
		out += fmt.Sprintf("%s=%t,", key, features[key])
	}
	return out
}
