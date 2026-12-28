package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"github.com/PLACEHOLDER/muxon/harness/internal/config"
	"github.com/PLACEHOLDER/muxon/harness/internal/eval"
	"github.com/PLACEHOLDER/muxon/harness/internal/provider"
)

var evalCmd = &cobra.Command{
	Use:   "eval",
	Short: "Run eval tasks",
}

var evalRunCmd = &cobra.Command{
	Use:   "run [task.json]",
	Short: "Run one eval task",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		setupLogging()
		prepared, err := eval.LoadPrepared(args[0])
		if err != nil {
			return err
		}
		trust, _ := cmd.Flags().GetBool("trust")
		modelID, _ := cmd.Flags().GetString("model")
		timeoutS, _ := cmd.Flags().GetInt("timeout")
		outDir, _ := cmd.Flags().GetString("out")
		manifest, err := config.LoadMergedManifest()
		if err != nil {
			return err
		}
		prov, resolved, err := loadRunProvider(manifest, modelID)
		if err != nil {
			return exitError{code: 3, msg: err.Error()}
		}
		if modelID == "" {
			modelID = resolved
		}
		progress := eval.NewTrialProgress(cmd.ErrOrStderr())
		progress.SetTotal(1)
		idx := progress.Start(prepared.Task.ID, modelID, 1)
		runID := evalRunID(cmd)
		timeout := time.Duration(timeoutS) * time.Second
		if timeout == 0 && prepared.Task.TimeoutS > 0 {
			timeout = time.Duration(prepared.Task.TimeoutS) * time.Second
		}
		ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		runStarted := time.Now().UTC()
		res, err := eval.RunTrial(ctx, prepared.Task, eval.TrialOptions{
			ModelID:      modelID,
			Provider:     prov,
			Manifest:     manifest,
			Trial:        1,
			RunID:        runID,
			BlockID:      runID,
			ArmID:        modelID,
			CellID:       eval.MakeCellID(runID, modelID, prepared.Task.ID, 1),
			AnalysisRole: eval.AnalysisRoleDevelopment,
			Timeout:      timeout,
			ResultsPath:  filepath.Join(outDir, "runs", runID, "results.jsonl"),
			MuxonVersion: version,
			Trusted:      trust,
			TaskDir:      prepared.TaskDir,
		})
		header := eval.RunHeader{
			SchemaVersion: eval.ResultSchemaVersion, RunID: runID, BlockID: runID,
			AnalysisRole: eval.AnalysisRoleDevelopment, AnalysisVersion: eval.AnalysisVersion,
			Dataset: "muxon-task", DatasetVersion: "1", Models: []string{modelID},
			Arms:   []eval.ModelSpec{{ArmID: modelID, ModelID: modelID}},
			Tasks:  []eval.TaskIdentity{{TaskID: prepared.Task.ID, Repository: prepared.Task.Repository, Cluster: prepared.Task.Cluster, Stratum: prepared.Task.Stratum}},
			Trials: 1, ExpectedCells: 1, TerminalCells: 1, HarnessSHA: res.Row.HarnessSHA,
			ManifestHash: res.Row.ManifestHash, BootstrapSeed: 1, StartedAt: runStarted,
			CostComplete: res.Row.CostComplete,
			Complete:     err == nil && res.Row.Outcome != eval.OutcomeRuntimeError && res.Row.Outcome != eval.OutcomeGraderInvalid,
		}
		if res.Row.Attempted {
			header.AttemptedCells = 1
		}
		if res.Row.ValidScored {
			header.ValidScoredCells = 1
		}
		if res.Row.Outcome == eval.OutcomeRuntimeError || res.Row.Outcome == eval.OutcomeGraderInvalid {
			header.InvalidCells = 1
		}
		if writeErr := eval.WriteRunHeader(filepath.Join(outDir, "runs", runID, "run.json"), header); writeErr != nil {
			return writeErr
		}
		if err != nil && res.Row.TaskID == "" {
			progress.Error(idx, prepared.Task.ID, modelID, 1, err)
			return err
		}
		progress.Done(idx, res.Row)
		if err != nil {
			return err
		}
		if resolved != "" && res.Row.ModelID == "" {
			res.Row.ModelID = resolved
		}
		fmt.Printf("reward %d task %s run %s\n", res.Row.Reward, res.Row.TaskID, runID)
		if res.Row.Reward == 0 {
			return exitError{code: 1, msg: res.Row.Reason}
		}
		return nil
	},
}

var evalBasketCmd = &cobra.Command{
	Use:   "basket",
	Short: "Run the task basket across a model matrix",
	RunE: func(cmd *cobra.Command, args []string) error {
		setupLogging()
		pattern, _ := cmd.Flags().GetString("tasks")
		if pattern == "" {
			pattern = eval.DefaultTaskGlob()
		}
		tasks, err := eval.LoadTasks(pattern)
		if err != nil {
			return err
		}
		areas, _ := cmd.Flags().GetStringSlice("area")
		tasks, err = eval.FilterAreas(tasks, areas)
		if err != nil {
			return err
		}
		matrixPath, _ := cmd.Flags().GetString("matrix")
		var models []eval.ModelSpec
		var blockID, analysisRole string
		var frozen bool
		if matrixPath != "" {
			matrix, err := eval.LoadMatrix(matrixPath)
			if err != nil {
				return err
			}
			models = matrix.Models
			blockID = matrix.BlockID
			analysisRole = matrix.AnalysisRole
			frozen = matrix.Frozen
		}
		trials, _ := cmd.Flags().GetInt("trials")
		conc, _ := cmd.Flags().GetInt("concurrency")
		budget, _ := cmd.Flags().GetFloat64("budget-usd")
		trust, _ := cmd.Flags().GetBool("trust")
		outDir, _ := cmd.Flags().GetString("out")
		live, _ := cmd.Flags().GetBool("live")
		gradingImage, _ := cmd.Flags().GetString("grading-image")
		var gradingExecutor eval.ContainerExecutor
		if live {
			if gradingImage == "" {
				return fmt.Errorf("--live requires --grading-image with an immutable image reference")
			}
			gradingExecutor = eval.NewDockerExecutor("")
		}
		manifest, err := config.LoadMergedManifest()
		if err != nil {
			return err
		}
		ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		header, rows, err := eval.RunBasket(ctx, tasks, models, eval.BasketOptions{
			Trials:          trials,
			Concurrency:     conc,
			BudgetUSD:       budget,
			OutputDir:       outDir,
			MuxonVersion:    version,
			Trusted:         trust,
			Manifest:        manifest,
			BlockID:         blockID,
			AnalysisRole:    analysisRole,
			Frozen:          frozen,
			Live:            live,
			GradingExecutor: gradingExecutor,
			GradingImage:    gradingImage,
			Progress:        eval.NewTrialProgress(cmd.ErrOrStderr()),
			ProviderFor: func(modelID string) (provider.Provider, error) {
				p, _, err := loadRunProvider(manifest, modelID)
				return p, err
			},
		})
		if err != nil {
			return err
		}
		fmt.Printf("run %s rows %d\n", header.RunID, len(rows))
		fmt.Print(eval.FormatGroupedReport(rows))
		report, err := eval.SaveFailureReport(eval.RunRecord{
			Dir: filepath.Join(outDir, "runs", header.RunID), Header: header, Rows: rows,
		})
		fmt.Print(report)
		if err != nil {
			return err
		}
		return nil
	},
}

var evalReportCmd = &cobra.Command{
	Use:   "report [run-id]",
	Short: "Summarize an eval run",
	Args:  cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		outDir, _ := cmd.Flags().GetString("out")
		arg := ""
		if len(args) == 1 {
			arg = args[0]
		}
		header, rows, legacy, err := loadEvalRun(outDir, arg)
		if err != nil {
			return err
		}
		if legacy {
			_, _ = fmt.Fprint(cmd.OutOrStdout(), eval.FormatGroupedReport(rows))
			return nil
		}
		text, err := eval.FormatRunReport(header, rows, eval.ReportOptions{})
		if err != nil {
			return err
		}
		_, _ = fmt.Fprint(cmd.OutOrStdout(), text)
		return nil
	},
}

var evalCompareCmd = &cobra.Command{
	Use:   "compare [run-a] [run-b]",
	Short: "Pair two experiment arms and compare outcomes",
	Args:  cobra.ExactArgs(2),
	RunE: func(cmd *cobra.Command, args []string) error {
		outDir, _ := cmd.Flags().GetString("out")
		leftHeader, leftRows, leftLegacy, err := loadEvalRun(outDir, args[0])
		if err != nil {
			return err
		}
		rightHeader, rightRows, rightLegacy, err := loadEvalRun(outDir, args[1])
		if err != nil {
			return err
		}
		confirm, _ := cmd.Flags().GetBool("confirm")
		leftArm, _ := cmd.Flags().GetString("left-arm")
		rightArm, _ := cmd.Flags().GetString("right-arm")
		if leftLegacy || rightLegacy {
			if confirm {
				return fmt.Errorf("legacy results are descriptive-only and cannot be confirmed")
			}
			_, _ = fmt.Fprint(cmd.OutOrStdout(), eval.CompareRows(leftRows, rightRows))
			return nil
		}
		text, err := eval.CompareRuns(leftHeader, leftRows, rightHeader, rightRows, eval.CompareOptions{
			Confirm: confirm, LeftArmID: leftArm, RightArmID: rightArm,
		})
		if err != nil {
			return err
		}
		_, _ = fmt.Fprint(cmd.OutOrStdout(), text)
		return nil
	},
}

var evalValidateCmd = &cobra.Command{
	Use:   "validate",
	Short: "Validate task and grader admission controls",
	RunE: func(cmd *cobra.Command, args []string) error {
		pattern, _ := cmd.Flags().GetString("tasks")
		if pattern == "" {
			pattern = eval.DefaultTaskGlob()
		}
		tasks, err := eval.LoadTasks(pattern)
		if err != nil {
			return err
		}
		repeat, _ := cmd.Flags().GetInt("repeat")
		for _, task := range tasks {
			if err := eval.ValidateTask(cmd.Context(), task, eval.ValidationOptions{Repeat: repeat}); err != nil {
				return fmt.Errorf("%s: %w", task.Task.ID, err)
			}
			_, _ = fmt.Fprintf(cmd.OutOrStdout(), "ok %s\n", task.Task.ID)
		}
		return nil
	},
}

var evalReadinessCmd = &cobra.Command{
	Use:   "readiness",
	Short: "Probe the pinned container runtime required for live grading",
	RunE: func(cmd *cobra.Command, args []string) error {
		image, _ := cmd.Flags().GetString("image")
		if image == "" {
			return fmt.Errorf("--image is required")
		}
		ctx, cancel := context.WithTimeout(cmd.Context(), 2*time.Minute)
		defer cancel()
		ready, err := eval.CheckLiveReadiness(ctx, eval.NewDockerExecutor(""), image)
		if err != nil {
			return err
		}
		enc := json.NewEncoder(cmd.OutOrStdout())
		enc.SetIndent("", "  ")
		return enc.Encode(ready)
	},
}

var evalExportCmd = &cobra.Command{
	Use:   "export-swebench",
	Short: "Append a SWE-bench predictions.jsonl line from the workspace diff",
	RunE: func(cmd *cobra.Command, args []string) error {
		dir, err := workspaceDir(cmd)
		if err != nil {
			return err
		}
		instance, _ := cmd.Flags().GetString("instance")
		modelName, _ := cmd.Flags().GetString("model")
		out, _ := cmd.Flags().GetString("out")
		if out == "" {
			out = "predictions.jsonl"
		}
		return eval.ExportSWEBench(dir, instance, modelName, out)
	},
}

func init() {
	evalRunCmd.Flags().Bool("trust", false, "Trust workspace for verify")
	evalRunCmd.Flags().String("model", "", "Worker model id")
	evalRunCmd.Flags().Int("timeout", 0, "Trial timeout in seconds")
	evalRunCmd.Flags().String("out", filepath.Join(".muxon", "eval"), "Directory for run results")
	evalRunCmd.Flags().String("run-id", "", "Run id (default: generated)")

	evalBasketCmd.Flags().String("matrix", "", "Matrix YAML of model ids and capability overrides")
	evalBasketCmd.Flags().String("tasks", "", "Glob of task JSON files")
	evalBasketCmd.Flags().StringSlice("area", nil, "Run only tasks that test this area of muxon: "+eval.AreaNames()+"; repeat for more")
	evalBasketCmd.Flags().Int("trials", 3, "Trials per task")
	evalBasketCmd.Flags().Int("concurrency", 1, "Trials to run at once")
	evalBasketCmd.Flags().Float64("budget-usd", 0, "Stop scheduling once spent cost reaches this many dollars")
	evalBasketCmd.Flags().Bool("trust", true, "Trust fixture workspaces")
	evalBasketCmd.Flags().String("out", filepath.Join(".muxon", "eval"), "Directory for run results")
	evalBasketCmd.Flags().Bool("live", false, "Require pinned container isolation for grading before inference")
	evalBasketCmd.Flags().String("grading-image", "", "Pinned container image for live candidate grading")

	evalReportCmd.Flags().String("out", filepath.Join(".muxon", "eval"), "Directory for run results")
	evalCompareCmd.Flags().String("out", filepath.Join(".muxon", "eval"), "Directory for run results")
	evalCompareCmd.Flags().Bool("confirm", false, "Require a frozen complete confirmation block")
	evalCompareCmd.Flags().String("left-arm", "", "Left experiment arm id")
	evalCompareCmd.Flags().String("right-arm", "", "Right experiment arm id")

	evalValidateCmd.Flags().String("tasks", "", "Glob of task JSON files")
	evalValidateCmd.Flags().Int("repeat", 3, "Deterministic admission repetitions per control")

	evalReadinessCmd.Flags().String("image", "", "Pinned container image reference")

	evalExportCmd.Flags().String("instance", "", "SWE-bench instance id")
	evalExportCmd.Flags().String("model", "", "model_name_or_path written into the prediction")
	evalExportCmd.Flags().String("out", "predictions.jsonl", "Predictions JSONL path")
	_ = evalExportCmd.MarkFlagRequired("instance")
	_ = evalExportCmd.MarkFlagRequired("model")

	evalCmd.AddCommand(evalRunCmd, evalBasketCmd, evalReportCmd, evalCompareCmd, evalValidateCmd, evalReadinessCmd, evalExportCmd)
	rootCmd.AddCommand(evalCmd)
}

func evalRunID(cmd *cobra.Command) string {
	if cmd.Flags().Lookup("run-id") != nil {
		if id, err := cmd.Flags().GetString("run-id"); err == nil && id != "" {
			return id
		}
	}
	return fmt.Sprintf("run-%d", time.Now().UTC().Unix())
}

func loadEvalRun(outDir, arg string) (eval.RunHeader, []eval.ResultRow, bool, error) {
	path, err := resolveResults(outDir, arg)
	if err != nil {
		return eval.RunHeader{}, nil, false, err
	}
	rows, err := eval.LoadResults(path)
	if err != nil {
		return eval.RunHeader{}, nil, false, err
	}
	headerPath := filepath.Join(filepath.Dir(path), "run.json")
	header, err := eval.LoadRunHeader(headerPath)
	if os.IsNotExist(err) {
		return eval.RunHeader{}, rows, true, nil
	}
	if err != nil {
		return eval.RunHeader{}, nil, false, err
	}
	return header, rows, false, nil
}

func resolveResults(outDir, arg string) (string, error) {
	if arg != "" {
		if st, err := os.Stat(arg); err == nil && !st.IsDir() {
			return arg, nil
		}
		p := filepath.Join(outDir, "runs", arg, "results.jsonl")
		if _, err := os.Stat(p); err == nil {
			return p, nil
		}
		return "", fmt.Errorf("run %s not found", arg)
	}
	id, err := eval.LatestRunID(outDir)
	if err != nil {
		legacy := filepath.Join(outDir, "results.jsonl")
		if _, statErr := os.Stat(legacy); statErr == nil {
			return legacy, nil
		}
		return "", err
	}
	return filepath.Join(outDir, "runs", id, "results.jsonl"), nil
}
