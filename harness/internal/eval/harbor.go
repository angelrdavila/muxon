package eval

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// HarborJob is what muxon scored in one job of the Harbor benchmark runner.
type HarborJob struct {
	Entries []ScoreEntry
	// LeftOut says for each trial that doesn't count why it doesn't.
	LeftOut []string
}

// harborFailures are the exceptions that are muxon's own failure. After any
// other, a trial says nothing about muxon. evals/harbor/muxon_agent.py raises
// the second one.
var harborFailures = []string{"AgentTimeoutError", "MuxonCrashed"}

// harborPlainOptions are the adapter options that don't make a separate row.
var harborPlainOptions = []string{"allow_hosts", "catalog", "cost_budget_usd", "script"}

type harborJobResult struct {
	ID         string  `json:"id"`
	StartedAt  string  `json:"started_at"`
	FinishedAt *string `json:"finished_at"`
}

type harborJobConfig struct {
	Datasets []struct {
		Name    string `json:"name"`
		Version string `json:"version"`
		Ref     string `json:"ref"`
	} `json:"datasets"`
}

type harborTrial struct {
	TaskName     string    `json:"task_name"`
	TrialName    string    `json:"trial_name"`
	Source       string    `json:"source"`
	TaskChecksum string    `json:"task_checksum"`
	StartedAt    time.Time `json:"started_at"`
	RewardValid  *bool     `json:"reward_valid"`
	Config       struct {
		Agent struct {
			Kwargs map[string]any `json:"kwargs"`
		} `json:"agent"`
	} `json:"config"`
	AgentInfo struct {
		Name      string `json:"name"`
		Version   string `json:"version"`
		ModelInfo struct {
			Name     string `json:"name"`
			Provider string `json:"provider"`
		} `json:"model_info"`
	} `json:"agent_info"`
	AgentResult struct {
		CostUSD float64 `json:"cost_usd"`
	} `json:"agent_result"`
	VerifierResult struct {
		Rewards map[string]float64 `json:"rewards"`
	} `json:"verifier_result"`
	ExceptionInfo *struct {
		Type string `json:"exception_type"`
	} `json:"exception_info"`
}

// LoadHarborJob reads the folder of a finished Harbor job. Only a full reward
// counts as passed. It refuses a job in which muxon could use the internet or
// followed a script, because its score says nothing about the model.
func LoadHarborJob(dir string) (HarborJob, error) {
	var result harborJobResult
	if err := readJSONFile(filepath.Join(dir, "result.json"), &result); err != nil {
		return HarborJob{}, fmt.Errorf("%s is not a Harbor job: %w", dir, err)
	}
	if result.ID == "" {
		return HarborJob{}, fmt.Errorf("%s is not a Harbor job: result.json has no id", dir)
	}
	if result.FinishedAt == nil {
		return HarborJob{}, fmt.Errorf("the job in %s has not finished", dir)
	}
	var config harborJobConfig
	if err := readJSONFile(filepath.Join(dir, "config.json"), &config); err != nil {
		return HarborJob{}, err
	}
	paths, err := filepath.Glob(filepath.Join(globLiteral(dir), "*", "result.json"))
	if err != nil {
		return HarborJob{}, err
	}

	var job HarborJob
	entries := map[string]*ScoreEntry{}
	tallies := map[string]map[string]*ScoredTask{}
	for _, path := range paths {
		var trial harborTrial
		if err := readJSONFile(path, &trial); err != nil {
			return HarborJob{}, err
		}
		if reason := trial.leaveOut(); reason != "" {
			job.LeftOut = append(job.LeftOut, trial.TrialName+": "+reason)
			continue
		}
		options := trial.Config.Agent.Kwargs
		if hosts, _ := options["allow_hosts"].(string); strings.TrimSpace(hosts) == "" {
			return HarborJob{}, errors.New("muxon could use the internet in this job, so it may have found the published answers; run it with allow_hosts")
		}
		if options["script"] != nil {
			return HarborJob{}, errors.New("this job followed a script instead of a model")
		}
		entry := trial.entry(result.ID, config)
		key := entry.ArmID
		if entries[key] == nil {
			entries[key], tallies[key] = &entry, map[string]*ScoredTask{}
		} else if entry.StartedAt.Before(entries[key].StartedAt) {
			entries[key].StartedAt = entry.StartedAt
		}
		task := tallies[key][trial.TaskName]
		if task == nil {
			task = &ScoredTask{TaskTally: TaskTally{TaskID: trial.TaskName}, TaskHash: trial.TaskChecksum}
			tallies[key][trial.TaskName] = task
		}
		task.Trials++
		task.CostUSD += trial.AgentResult.CostUSD
		if trial.VerifierResult.Rewards["reward"] >= 1 {
			task.Passed++
		}
	}
	for _, key := range slices.Sorted(maps.Keys(entries)) {
		for _, id := range slices.Sorted(maps.Keys(tallies[key])) {
			entries[key].Tasks = append(entries[key].Tasks, *tallies[key][id])
		}
		job.Entries = append(job.Entries, *entries[key])
	}
	return job, nil
}

func (t harborTrial) leaveOut() string {
	if t.AgentInfo.Name != "muxon" {
		return "it ran " + firstNonEmpty(t.AgentInfo.Name, "an unknown agent") + ", not muxon"
	}
	if t.Source == "" {
		return "its task belongs to no benchmark"
	}
	if t.ExceptionInfo != nil {
		if slices.Contains(harborFailures, t.ExceptionInfo.Type) {
			return ""
		}
		return "the run broke with " + t.ExceptionInfo.Type
	}
	if _, ok := t.VerifierResult.Rewards["reward"]; !ok || t.RewardValid != nil && !*t.RewardValid {
		return "it has no valid reward"
	}
	return ""
}

// model splits the model of the trial into provider and id. Harbor leaves the
// name as <provider>/<id> when it does not know the provider.
func (t harborTrial) model() (provider, id string) {
	info := t.AgentInfo.ModelInfo
	if info.Provider == "" {
		if provider, id, ok := strings.Cut(info.Name, "/"); ok {
			return provider, id
		}
	}
	return info.Provider, info.Name
}

func (t harborTrial) entry(runID string, config harborJobConfig) ScoreEntry {
	provider, model := t.model()
	entry := ScoreEntry{
		RunID: runID, StartedAt: t.StartedAt, Benchmark: t.Source,
		Provider: provider, ModelID: model,
		Muxon: harnessVersion(RunHeader{HarnessSHA: t.AgentInfo.Version}),
	}
	for _, dataset := range config.Datasets {
		if version := firstNonEmpty(dataset.Version, dataset.Ref); dataset.Name == t.Source && version != "" {
			entry.Benchmark += "@" + version
		}
	}
	for name, value := range t.Config.Agent.Kwargs {
		if value == nil || slices.Contains(harborPlainOptions, name) {
			continue
		}
		if entry.Overrides == nil {
			entry.Overrides = map[string]string{}
		}
		entry.Overrides[name] = fmt.Sprint(value)
	}
	entry.ArmID = scoreName(entry) + " | " + entry.Benchmark
	return entry
}

func readJSONFile(path string, value any) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(data, value); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	return nil
}

// globLiteral keeps brackets and stars in a folder name from acting as a pattern.
func globLiteral(dir string) string {
	return strings.NewReplacer("[", "[[]", "*", "[*]", "?", "[?]").Replace(dir)
}
