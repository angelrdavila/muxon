package eval

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type fakeTrial struct {
	task, agent, model, version, exception string
	kwargs                                 map[string]any
	rewards                                map[string]float64
}

func writeHarborJob(t *testing.T, id string, day string, finished bool, trials ...fakeTrial) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "job [1]")
	write := func(path string, value any) {
		data, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	result := map[string]any{"id": id, "started_at": day + "T10:00:00.123456"}
	if finished {
		result["finished_at"] = day + "T11:00:00.123456"
	}
	write(filepath.Join(dir, "result.json"), result)
	write(filepath.Join(dir, "config.json"), map[string]any{"datasets": []any{map[string]any{"name": "zorble-bench", "version": "2.0", "ref": nil}}})
	for i, trial := range trials {
		name := trial.task + "__" + string(rune('a'+i))
		if trial.agent == "" {
			trial.agent = "muxon"
		}
		if trial.model == "" {
			trial.model = "never-listed-model"
		}
		value := map[string]any{
			"task_name": trial.task, "trial_name": name, "source": "zorble-bench", "task_checksum": "abc",
			"started_at": day + "T10:00:00.123456Z", "reward_valid": true,
			"config":          map[string]any{"agent": map[string]any{"kwargs": trial.kwargs}},
			"agent_info":      map[string]any{"name": trial.agent, "version": "0123456-dirty", "model_info": map[string]any{"name": trial.model, "provider": "some-host"}},
			"agent_result":    map[string]any{"cost_usd": 0.02},
			"verifier_result": map[string]any{"rewards": trial.rewards},
			"exception_info":  nil,
		}
		if trial.exception != "" {
			value["exception_info"] = map[string]any{"exception_type": trial.exception}
			if trial.rewards == nil {
				value["agent_result"], value["verifier_result"] = nil, nil
			}
		}
		write(filepath.Join(dir, name, "result.json"), value)
	}
	return dir
}

func recordHarbor(t *testing.T, board Scoreboard, size int, dir string) string {
	t.Helper()
	job, err := LoadHarborJob(dir)
	if err != nil {
		t.Fatal(err)
	}
	for i := range job.Entries {
		job.Entries[i].BenchmarkTasks = size
	}
	if err := board.RecordEntries(job.Entries); err != nil {
		t.Fatal(err)
	}
	return recordScores(t, board)
}

func TestHarborJobsFillOneRow(t *testing.T) {
	t.Parallel()
	board := testScoreboard(t)
	limited := map[string]any{"allow_hosts": "api.some-host.example", "cost_budget_usd": 0.25}
	pass, fail := map[string]float64{"reward": 1}, map[string]float64{"reward": 0}
	first := writeHarborJob(t, "one", "2026-01-01", true,
		fakeTrial{task: "a", kwargs: limited, rewards: fail},
		fakeTrial{task: "b", kwargs: limited, rewards: pass},
	)
	readme := recordHarbor(t, board, 300, first)
	wantLine(t, readme, `| never-listed-model | some-host | zorble-bench@2.0 | 50% (1/2) | 2 of 300 | $0.0200 | 2026-01-01 | 0123456+edits |`)
	if again := recordHarbor(t, board, 300, first); again != readme {
		t.Errorf("recording a job twice changed the table:\n%s", again)
	}

	changed := map[string]any{"allow_hosts": "x", "max_tool_rounds": 80}
	readme = recordHarbor(t, board, 0, writeHarborJob(t, "two", "2026-01-02", true,
		fakeTrial{task: "a", kwargs: limited, rewards: pass},
		fakeTrial{task: "c", kwargs: limited, rewards: pass},
		fakeTrial{task: "c", kwargs: limited, rewards: map[string]float64{"reward": 0.5}},
		fakeTrial{task: "a", kwargs: changed, rewards: fail},
	))
	wantLine(t, readme, `| never-listed-model | some-host | zorble-bench@2.0 | 75% (3/4) | 3 of 300 | $0.0200 | 2026-01-02 | 0123456+edits |`)
	wantLine(t, readme, `| never-listed-model (max_tool_rounds=80) | some-host | zorble-bench@2.0 | 0% (0/1) | 1 of 300 | $0.0200 | 2026-01-02 | 0123456+edits |`)
	if strings.Count(readme, "No runs yet.") != 2 {
		t.Errorf("a benchmark filled another table:\n%s", readme)
	}
}

func TestHarborJobLeavesOutBrokenTrials(t *testing.T) {
	t.Parallel()
	limited := map[string]any{"allow_hosts": "x"}
	pass := map[string]float64{"reward": 1}
	job, err := LoadHarborJob(writeHarborJob(t, "one", "2026-01-01", true,
		fakeTrial{task: "timeout", kwargs: limited, exception: "AgentTimeoutError", rewards: map[string]float64{"reward": 0}},
		fakeTrial{task: "crash", kwargs: limited, exception: "MuxonCrashed"},
		fakeTrial{task: "provider", kwargs: limited, exception: "NonZeroAgentExitCodeError", rewards: pass},
		fakeTrial{task: "unlisted", kwargs: limited, exception: "GribbleError"},
		fakeTrial{task: "other", agent: "gribble", rewards: pass},
		fakeTrial{task: "ungraded", kwargs: limited},
	))
	if err != nil {
		t.Fatal(err)
	}
	if len(job.Entries) != 1 || len(job.Entries[0].Tasks) != 2 || job.Entries[0].Tasks[0].Passed+job.Entries[0].Tasks[1].Passed != 0 {
		t.Errorf("entries = %+v, want the timeout and the crash as failures", job.Entries)
	}
	left := strings.Join(job.LeftOut, "\n")
	for _, want := range []string{"provider__c: ", "GribbleError", "it ran gribble, not muxon", "no valid reward"} {
		if !strings.Contains(left, want) {
			t.Errorf("left out = %q, want %q", left, want)
		}
	}
}

func TestHarborJobRefusesWorthlessScores(t *testing.T) {
	t.Parallel()
	pass := map[string]float64{"reward": 1}
	tests := []struct {
		name, dir, want string
	}{
		{name: "open internet", want: "internet", dir: writeHarborJob(t, "a", "2026-01-01", true, fakeTrial{task: "a", rewards: pass})},
		{name: "scripted", want: "script", dir: writeHarborJob(t, "b", "2026-01-01", true, fakeTrial{task: "a", rewards: pass, kwargs: map[string]any{"allow_hosts": "x", "script": "s.json"}})},
		{name: "unfinished", want: "not finished", dir: writeHarborJob(t, "c", "2026-01-01", false)},
		{name: "not a job", want: "not a Harbor job", dir: t.TempDir()},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := LoadHarborJob(tt.dir); err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("LoadHarborJob() error = %v, want %q", err, tt.want)
			}
		})
	}
}

func TestHarborTrialModel(t *testing.T) {
	for _, tc := range []struct{ name, provider, wantProvider, wantID string }{
		{"some-model", "some-host", "some-host", "some-model"},
		{"org/some-model", "some-host", "some-host", "org/some-model"},
		{"unheard-of/some-model", "", "unheard-of", "some-model"},
		{"unheard-of/org/some-model", "", "unheard-of", "org/some-model"},
		{"some-model", "", "", "some-model"},
	} {
		var trial harborTrial
		trial.AgentInfo.ModelInfo.Name = tc.name
		trial.AgentInfo.ModelInfo.Provider = tc.provider
		provider, id := trial.model()
		if provider != tc.wantProvider || id != tc.wantID {
			t.Errorf("model %q of %q = %q, %q; want %q, %q", tc.name, tc.provider, provider, id, tc.wantProvider, tc.wantID)
		}
	}
}
