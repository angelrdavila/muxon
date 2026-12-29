package eval

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
)

// RunEnvironment records the toolchain and platform used by a run.
type RunEnvironment struct {
	OS            string `json:"os"`
	Arch          string `json:"arch"`
	GoVersion     string `json:"go_version"`
	PythonVersion string `json:"python_version,omitempty"`
}

// ArtifactState records whether the evidence required by the contract exists
// for one cell.
type ArtifactState struct {
	CellID     string   `json:"cell_id"`
	Dir        string   `json:"dir,omitempty"`
	Missing    []string `json:"missing,omitempty"`
	Unreadable []string `json:"unreadable,omitempty"`
}

func hashContent(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:16])
}

// TaskContentHash hashes the effective task descriptor so a changed task
// invalidates comparison with older evidence. Areas only select tasks, so
// tagging one doesn't change its hash.
func TaskContentHash(task Task) string {
	task.Areas = nil
	data, err := json.Marshal(task)
	if err != nil {
		return ""
	}
	return hashContent(data)
}

// GraderContentHash hashes the hidden grader command and check files.
func GraderContentHash(task Task, taskDir string) string {
	var parts []string
	parts = append(parts, strings.Join(task.Check.Cmd, "\x00"))
	if task.Check.Files != "" {
		src, err := findDir(task.Check.Files, []string{taskDir, filepath.Join(taskDir, ".."), "."})
		if err == nil {
			parts = append(parts, hashTreeForEvidence(src))
		}
	}
	return hashContent([]byte(strings.Join(parts, "\x01")))
}

// DatasetContentHash hashes the ordered task identities and their content.
func DatasetContentHash(tasks []PreparedTask) string {
	var parts []string
	for _, task := range tasks {
		parts = append(parts, task.Task.ID+"\x00"+TaskContentHash(task.Task))
	}
	return hashContent([]byte(strings.Join(parts, "\x01")))
}

// MatrixContentHash hashes arm identity, model ids, overrides, and features.
func MatrixContentHash(models []ModelSpec) string {
	type arm struct {
		ArmID     string            `json:"arm_id"`
		ModelID   string            `json:"model_id"`
		Overrides map[string]string `json:"overrides,omitempty"`
		Features  map[string]bool   `json:"features,omitempty"`
	}
	arms := make([]arm, 0, len(models))
	for _, model := range models {
		arms = append(arms, arm{
			ArmID: model.effectiveArmID(), ModelID: model.ModelID,
			Overrides: model.Overrides, Features: model.Features,
		})
	}
	sort.Slice(arms, func(i, j int) bool { return arms[i].ArmID < arms[j].ArmID })
	data, err := json.Marshal(arms)
	if err != nil {
		return ""
	}
	return hashContent(data)
}

// harnessPaths are the git paths whose edits make a different muxon. A recorded
// run writes the left out files, which must not mark the next run as edited.
var harnessPaths = []string{":/", ":(top,exclude)README.md", ":(top,exclude)evals/results.jsonl"}

// HarnessDirtyHash hashes the uncommitted harness diff, complementing the
// commit SHA with the exact working-tree state.
func HarnessDirtyHash(dir string) string {
	if dir == "" {
		dir, _ = os.Getwd()
	}
	out, err := exec.Command("git", append([]string{"-C", dir, "diff", "HEAD", "--binary", "--"}, harnessPaths...)...).Output() //nolint:gosec // G204: fixed git arguments on the harness directory
	if err != nil {
		return ""
	}
	return hashContent(out)
}

// RuntimeEnvironment captures the deterministic parts of the execution
// environment. It never reads credentials.
func RuntimeEnvironment() RunEnvironment {
	env := RunEnvironment{OS: runtime.GOOS, Arch: runtime.GOARCH, GoVersion: runtime.Version()}
	if path, err := exec.LookPath("python"); err == nil {
		if out, err := exec.Command(path, "--version").Output(); err == nil { //nolint:gosec // G204: python resolved from PATH with a fixed argument
			env.PythonVersion = strings.TrimSpace(string(out))
		}
	}
	return env
}

func hashTreeForEvidence(root string) string {
	var lines []string
	_ = filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil || info == nil {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return nil
		}
		rel = filepath.ToSlash(rel)
		if rel == "." {
			return nil
		}
		if info.IsDir() {
			if skipEvalDir(rel, info.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		if !info.Mode().IsRegular() {
			return nil
		}
		data, err := os.ReadFile(path) //nolint:gosec // G304: path comes from walking an evaluator-owned tree
		if err != nil {
			return nil
		}
		lines = append(lines, rel+"\x00"+hashContent(data))
		return nil
	})
	sort.Strings(lines)
	return hashContent([]byte(strings.Join(lines, "\n")))
}

// ValidateArtifacts reports missing or unreadable per-cell evidence. Rows that
// predate artifact retention have no directory and are skipped.
func ValidateArtifacts(rows []ResultRow) []ArtifactState {
	var states []ArtifactState
	for _, row := range rows {
		if row.ArtifactDir == "" {
			continue
		}
		state := ArtifactState{CellID: row.CellID, Dir: row.ArtifactDir}
		info, err := os.Stat(row.ArtifactDir)
		if err != nil || !info.IsDir() {
			state.Missing = append(state.Missing, row.ArtifactDir)
			states = append(states, state)
			continue
		}
		for _, name := range []string{"trace.jsonl", "original.patch", "candidate.patch", "cell.json"} {
			path := filepath.Join(row.ArtifactDir, name)
			if info, err := os.Stat(path); err != nil || info.IsDir() {
				state.Missing = append(state.Missing, name)
				continue
			}
			if _, err := os.ReadFile(path); err != nil { //nolint:gosec // G304: fixed artifact name in a recorded directory
				state.Unreadable = append(state.Unreadable, name)
			}
		}
		if row.GraderExitCode != nil {
			path := filepath.Join(row.ArtifactDir, "grader.log")
			if _, err := os.Stat(path); err != nil {
				state.Missing = append(state.Missing, "grader.log")
			}
		}
		if len(state.Missing) > 0 || len(state.Unreadable) > 0 {
			states = append(states, state)
		}
	}
	return states
}

func writeEvalJSON(dir, name string, value any) error {
	if dir == "" {
		return nil
	}
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	return writeEvalArtifactAlways(dir, name, string(data))
}
