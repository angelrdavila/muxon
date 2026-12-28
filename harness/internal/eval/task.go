package eval

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// Check is the hidden grader. Files are copied in only after the agent exits.
type Check struct {
	Cmd   []string `json:"cmd,omitempty"`
	Files string   `json:"files,omitempty"`
}

// Task is a self-graded eval fixture descriptor.
type Task struct {
	ID        string   `json:"id"`
	Prompt    string   `json:"prompt"`
	Fixture   string   `json:"fixture,omitempty"`
	VerifyCmd []string `json:"verify_cmd,omitempty"`
	Directory string   `json:"directory,omitempty"`
	Check     Check    `json:"check,omitempty"`
	TimeoutS  int      `json:"timeout_s,omitempty"`
	Tags      []string `json:"tags,omitempty"`
	// Areas are the parts of muxon the task puts under load, to select tasks by.
	Areas      []Area             `json:"areas,omitempty"`
	Repository string             `json:"repository,omitempty"`
	Cluster    string             `json:"cluster,omitempty"`
	Stratum    string             `json:"stratum,omitempty"`
	Control    ControlExpectation `json:"control,omitempty"`
	Solution   string             `json:"solution,omitempty"`
	// ProtectedPaths are workspace-relative files or directories the candidate
	// may not create, modify, delete, or restore during a benchmark trial.
	ProtectedPaths []string `json:"protected_paths,omitempty"`
	// Small makes the task a check of one section instead of a whole job.
	Small *SmallCheck `json:"small,omitempty"`
}

// PreparedTask is a task plus the directory its check files are relative to.
type PreparedTask struct {
	Task    Task
	TaskDir string
}

// LoadTask reads a task JSON file.
func LoadTask(path string) (Task, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return Task{}, err
	}
	var t Task
	if err := json.Unmarshal(b, &t); err != nil {
		return Task{}, err
	}
	if t.ID == "" {
		return Task{}, fmt.Errorf("task %s: missing id", path)
	}
	if t.Prompt == "" {
		return Task{}, fmt.Errorf("task %s: missing prompt", path)
	}
	if err := checkAreas(t.Areas); err != nil {
		return Task{}, fmt.Errorf("task %s: %w", path, err)
	}
	return t, nil
}

// LoadTasks reads every JSON task matched by pattern.
func LoadTasks(pattern string) ([]PreparedTask, error) {
	matches, err := filepath.Glob(pattern)
	if err != nil {
		return nil, err
	}
	if len(matches) == 0 {
		return nil, fmt.Errorf("no tasks match %s", pattern)
	}
	var tasks []PreparedTask
	for _, match := range matches {
		task, err := LoadPrepared(match)
		if err != nil {
			return nil, err
		}
		tasks = append(tasks, task)
	}
	return tasks, nil
}

// LoadPrepared reads a task and remembers its directory.
func LoadPrepared(path string) (PreparedTask, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return PreparedTask{}, err
	}
	t, err := LoadTask(abs)
	if err != nil {
		return PreparedTask{}, err
	}
	return PreparedTask{Task: t, TaskDir: filepath.Dir(abs)}, nil
}

// AppendResult appends one eval row to a results.jsonl file.
func AppendResult(path string, row ResultRow) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	if row.RecordedAt.IsZero() {
		row.RecordedAt = time.Now().UTC()
	}
	b, err := json.Marshal(row)
	if err != nil {
		return err
	}
	_, err = f.Write(append(b, '\n'))
	return err
}
