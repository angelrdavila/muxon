package eval

import (
	"strings"
	"testing"
	"time"
)

func v2Tasks(ids ...string) []TaskIdentity {
	tasks := make([]TaskIdentity, 0, len(ids))
	for _, id := range ids {
		tasks = append(tasks, TaskIdentity{
			TaskID: id, Repository: "repo/" + id, Cluster: "cluster-" + id, Stratum: "micro",
		})
	}
	return tasks
}

func v2Header(runID, blockID, armID string, tasks []TaskIdentity, trials int) RunHeader {
	header := RunHeader{
		SchemaVersion:    ResultSchemaVersion,
		RunID:            runID,
		BlockID:          blockID,
		AnalysisRole:     AnalysisRoleDevelopment,
		AnalysisVersion:  AnalysisVersion,
		Dataset:          "muxon-task",
		DatasetVersion:   "1",
		Models:           []string{"m0-worker"},
		Arms:             []ModelSpec{{ArmID: armID, ModelID: "m0-worker"}},
		Tasks:            tasks,
		Trials:           trials,
		ExpectedCells:    len(tasks) * trials,
		AttemptedCells:   len(tasks) * trials,
		TerminalCells:    len(tasks) * trials,
		ValidScoredCells: len(tasks) * trials,
		Complete:         true,
		CostComplete:     true,
		HarnessSHA:       "test-sha",
		ManifestHash:     "test-manifest",
		BootstrapSeed:    1,
		StartedAt:        time.Unix(0, 0).UTC(),
	}
	return header
}

func v2Rows(runID, blockID, armID string, tasks []TaskIdentity, trials int, reward func(task string, trial int) int) []ResultRow {
	var rows []ResultRow
	for _, task := range tasks {
		for trial := 1; trial <= trials; trial++ {
			passed := reward(task.TaskID, trial) == 1
			outcome := OutcomeUnsolved
			rowReward := 0
			if passed {
				outcome = OutcomeSolved
				rowReward = 1
			}
			rows = append(rows, ResultRow{
				SchemaVersion: ResultSchemaVersion, RunID: runID, BlockID: blockID, ArmID: armID,
				CellID: MakeCellID(blockID, armID, task.TaskID, trial), TaskID: task.TaskID, Trial: trial,
				ModelID: "m0-worker", Outcome: outcome, Reward: rowReward, Attempted: true, ValidScored: true,
				Repository: task.Repository, Cluster: task.Cluster, Stratum: task.Stratum,
				UsageComplete: true, CostComplete: true,
			})
		}
	}
	return rows
}

func TestCompareRunsPairsDisjointArms(t *testing.T) {
	t.Parallel()
	tasks := v2Tasks("a", "b", "c", "d")
	leftHeader := v2Header("run-left", "block-1", "small", tasks, 1)
	rightHeader := v2Header("run-right", "block-1", "large", tasks, 1)
	leftRows := v2Rows("run-left", "block-1", "small", tasks, 1, func(task string, _ int) int {
		if task == "a" || task == "c" {
			return 1
		}
		return 0
	})
	rightRows := v2Rows("run-right", "block-1", "large", tasks, 1, func(task string, _ int) int {
		if task == "a" || task == "d" {
			return 1
		}
		return 0
	})
	text, err := CompareRuns(leftHeader, leftRows, rightHeader, rightRows, CompareOptions{})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"left_arm small", "right_arm large", "pairs 4",
		"both_pass 1", "both_fail 1", "left_only_pass 1", "right_only_pass 1",
		"DESCRIPTIVE ONLY",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("comparison missing %q:\n%s", want, text)
		}
	}
}

func TestCompareRunsRejectsMissingCell(t *testing.T) {
	t.Parallel()
	tasks := v2Tasks("a", "b")
	leftHeader := v2Header("run-left", "block-1", "small", tasks, 1)
	rightHeader := v2Header("run-right", "block-1", "large", tasks, 1)
	leftRows := v2Rows("run-left", "block-1", "small", tasks, 1, func(string, int) int { return 1 })
	rightRows := v2Rows("run-right", "block-1", "large", tasks, 1, func(string, int) int { return 0 })
	rightRows = rightRows[:1]
	if _, err := CompareRuns(leftHeader, leftRows, rightHeader, rightRows, CompareOptions{}); err == nil || !strings.Contains(err.Error(), "missing cell") {
		t.Fatalf("CompareRuns() error = %v, want missing cell", err)
	}
}

func TestCompareRunsRejectsIncompatibleBlock(t *testing.T) {
	t.Parallel()
	tasks := v2Tasks("a")
	leftHeader := v2Header("run-left", "block-1", "small", tasks, 1)
	rightHeader := v2Header("run-right", "block-2", "large", tasks, 1)
	leftRows := v2Rows("run-left", "block-1", "small", tasks, 1, func(string, int) int { return 1 })
	rightRows := v2Rows("run-right", "block-2", "large", tasks, 1, func(string, int) int { return 0 })
	if _, err := CompareRuns(leftHeader, leftRows, rightHeader, rightRows, CompareOptions{}); err == nil || !strings.Contains(err.Error(), "incompatible blocks") {
		t.Fatalf("CompareRuns() error = %v, want incompatible blocks", err)
	}
}

func TestCompareRunsConfirmRequiresFrozenConfirmationRole(t *testing.T) {
	t.Parallel()
	tasks := v2Tasks("a", "b")
	leftHeader := v2Header("run-left", "block-1", "small", tasks, 1)
	rightHeader := v2Header("run-right", "block-1", "large", tasks, 1)
	leftRows := v2Rows("run-left", "block-1", "small", tasks, 1, func(string, int) int { return 1 })
	rightRows := v2Rows("run-right", "block-1", "large", tasks, 1, func(string, int) int { return 0 })
	if _, err := CompareRuns(leftHeader, leftRows, rightHeader, rightRows, CompareOptions{Confirm: true}); err == nil || !strings.Contains(err.Error(), "analysis role") {
		t.Fatalf("CompareRuns(confirm) error = %v, want analysis role rejection", err)
	}
}

func TestCompareRunsConfirmCompleteFrozenBlock(t *testing.T) {
	t.Parallel()
	tasks := v2Tasks("a", "b")
	leftHeader := v2Header("run-left", "block-1", "small", tasks, 1)
	rightHeader := v2Header("run-right", "block-1", "large", tasks, 1)
	leftHeader.AnalysisRole = AnalysisRoleConfirmation
	rightHeader.AnalysisRole = AnalysisRoleConfirmation
	leftHeader.Frozen = true
	rightHeader.Frozen = true
	leftRows := v2Rows("run-left", "block-1", "small", tasks, 1, func(task string, _ int) int {
		if task == "a" {
			return 1
		}
		return 0
	})
	rightRows := v2Rows("run-right", "block-1", "large", tasks, 1, func(string, int) int { return 0 })
	text, err := CompareRuns(leftHeader, leftRows, rightHeader, rightRows, CompareOptions{Confirm: true})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(text, "CONFIRMATORY") {
		t.Fatalf("confirmed comparison lacks banner:\n%s", text)
	}
}

func TestCompareRunsRepeatedTrialsUseTaskMeans(t *testing.T) {
	t.Parallel()
	tasks := v2Tasks("a", "b")
	leftHeader := v2Header("run-left", "block-1", "small", tasks, 2)
	rightHeader := v2Header("run-right", "block-1", "large", tasks, 2)
	leftRows := v2Rows("run-left", "block-1", "small", tasks, 2, func(task string, trial int) int {
		if task == "a" && trial == 1 {
			return 1
		}
		return 0
	})
	rightRows := v2Rows("run-right", "block-1", "large", tasks, 2, func(task string, trial int) int {
		if task == "a" && trial == 1 {
			return 1
		}
		return 0
	})
	text, err := CompareRuns(leftHeader, leftRows, rightHeader, rightRows, CompareOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(text, "mcnemar_p n/a") {
		t.Fatalf("repeated trials must not use McNemar:\n%s", text)
	}
	if !strings.Contains(text, "left_pass_rate 0.250000") {
		t.Fatalf("repeated trials must average within task:\n%s", text)
	}
}

func TestFormatRunReportReportsDualCosts(t *testing.T) {
	t.Parallel()
	tasks := v2Tasks("a", "b")
	header := v2Header("run-cost", "block-1", "arm", tasks, 1)
	rows := v2Rows("run-cost", "block-1", "arm", tasks, 1, func(string, int) int { return 1 })
	list := 0.10
	invoice := 0.04
	for index := range rows {
		rows[index].ListCostUSD = &list
		rows[index].InvoiceCostUSD = &invoice
	}
	text, err := FormatRunReport(header, rows, ReportOptions{})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"list_cost $0.200", "invoice_cost $0.080", "list_cost_per_pass $0.1000", "invoice_cost_per_pass $0.0400"} {
		if !strings.Contains(text, want) {
			t.Errorf("report missing %q:\n%s", want, text)
		}
	}
}

func TestFormatRunReportMarksUnknownIncompleteCost(t *testing.T) {
	t.Parallel()
	tasks := v2Tasks("a")
	header := v2Header("run-cost", "block-1", "arm", tasks, 1)
	rows := v2Rows("run-cost", "block-1", "arm", tasks, 1, func(string, int) int { return 1 })
	cost := 0.10
	rows[0].ListCostUSD = &cost
	rows[0].CostComplete = false
	text, err := FormatRunReport(header, rows, ReportOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(text, "list_cost unknown total") || !strings.Contains(text, "incomplete_rows=1") {
		t.Fatalf("incomplete cost must be reported as unknown:\n%s", text)
	}
}

func TestFormatRunReportClustersBootstrapByCluster(t *testing.T) {
	t.Parallel()
	tasks := []TaskIdentity{
		{TaskID: "a", Repository: "repo", Cluster: "shared", Stratum: "micro"},
		{TaskID: "b", Repository: "repo", Cluster: "shared", Stratum: "micro"},
	}
	header := v2Header("run-cluster", "block-1", "arm", tasks, 1)
	rows := v2Rows("run-cluster", "block-1", "arm", tasks, 1, func(string, int) int { return 1 })
	text, err := FormatRunReport(header, rows, ReportOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(text, "bootstrap clusters=1 ") {
		t.Fatalf("expected tasks sharing a cluster to form one bootstrap group:\n%s", text)
	}
}

func TestFormatRunReportRejectsUnsupportedSchema(t *testing.T) {
	t.Parallel()
	header := RunHeader{SchemaVersion: "1.9.0", RunID: "old"}
	if _, err := FormatRunReport(header, nil, ReportOptions{}); err == nil {
		t.Fatal("FormatRunReport() accepted an unsupported schema")
	}
}
