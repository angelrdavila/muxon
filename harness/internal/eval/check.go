package eval

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
)

// Section is the one part of muxon that a small check tests.
type Section string

// Sections a small check can belong to.
const (
	SectionEdit    Section = "edit"
	SectionSearch  Section = "search"
	SectionTools   Section = "tools"
	SectionReact   Section = "react"
	SectionFinish  Section = "finish"
	SectionCompact Section = "compact"
	SectionHistory Section = "history"
)

var sectionTitles = map[Section]string{
	SectionEdit:    "change exactly the right lines of a file",
	SectionSearch:  "find the right code",
	SectionTools:   "write tool calls muxon can read",
	SectionReact:   "fix code after a test fails",
	SectionFinish:  "stop when the work is done",
	SectionCompact: "keep working after old context is shortened",
	SectionHistory: "use what was said earlier in the chat",
}

// Sections lists every section in display order.
func Sections() []Section {
	return []Section{SectionEdit, SectionSearch, SectionTools, SectionReact, SectionFinish, SectionCompact, SectionHistory}
}

// Title says what the section tests.
func (s Section) Title() string { return sectionTitles[s] }

// SectionNames lists every section as one comma-separated string.
func SectionNames() string {
	names := make([]string, 0, len(Sections()))
	for _, section := range Sections() {
		names = append(names, string(section))
	}
	return strings.Join(names, ", ")
}

// SmallCheck turns a task into a check of one section. It starts in the middle
// of a session: muxon replays the frozen calls for real, then the model takes a
// few turns, then the result is graded.
type SmallCheck struct {
	Section Section `json:"section"`
	// History is the chat before the prompt.
	History []CheckMessage `json:"history,omitempty"`
	// Frozen are tool calls made before the model takes over.
	Frozen []CheckCall `json:"frozen,omitempty"`
	// Turns is how many turns the model gets.
	Turns int `json:"turns"`
	// Interactive lets the model answer in plain text.
	Interactive bool `json:"interactive,omitempty"`
	// ContextWindow replaces the model's window, to force compaction.
	ContextWindow int    `json:"context_window,omitempty"`
	Expect        Expect `json:"expect,omitzero"`
	// Good and Wrong are replies that must pass and fail. They prove the grading
	// without a model, and they are not part of what a model is asked.
	Good  []CheckReply `json:"-"`
	Wrong []CheckReply `json:"-"`
	// Files is the workspace, by slash-separated path.
	Files map[string]string `json:"files,omitempty"`
	// Hidden are files added to the workspace for grading only.
	Hidden map[string]string `json:"hidden,omitempty"`
}

// CheckMessage is one earlier chat message.
type CheckMessage struct {
	Role string `json:"role"`
	Text string `json:"text"`
}

// CheckCall is one tool call.
type CheckCall struct {
	Tool string         `json:"tool"`
	Args map[string]any `json:"args"`
}

// CheckReply is one scripted model turn: a tool call or plain text.
type CheckReply struct {
	CheckCall
	Text string `json:"text,omitempty"`
}

// Expect holds what must be true of the model's turns. Every set field must
// hold. The hidden test of the task, if any, must pass as well.
type Expect struct {
	// Saw is text that the output of a tool call must contain.
	Saw string `json:"saw,omitempty"`
	// Called lists tools, one of which must have run without an error.
	Called []string `json:"called,omitempty"`
	// NoErrors means that no tool call was rejected or failed.
	NoErrors bool `json:"no_errors,omitempty"`
	// Ended is the reason the session must have ended with.
	Ended string `json:"ended,omitempty"`
	// Answer is a pattern that the model's text must match.
	Answer string `json:"answer,omitempty"`
	// Unchanged means that the model must not change a file.
	Unchanged bool `json:"unchanged,omitempty"`
}

func (e Expect) empty() bool {
	return e.Saw == "" && len(e.Called) == 0 && !e.NoErrors && e.Ended == "" && e.Answer == "" && !e.Unchanged
}

type checkFile struct {
	ID        string   `json:"id"`
	Prompt    string   `json:"prompt"`
	VerifyCmd []string `json:"verify_cmd"`
	CheckCmd  []string `json:"check_cmd"`
	SmallCheck
	Good  []CheckReply `json:"good"`
	Wrong []CheckReply `json:"wrong"`
}

// DefaultCheckGlob finds the small checks from the repository root or harness/.
func DefaultCheckGlob() string {
	return findGlob(filepath.Join("evals", "small", "*", "*.txt"))
}

// LoadChecks reads the small checks matched by pattern, in section order.
func LoadChecks(pattern string) ([]PreparedTask, error) {
	paths, err := filepath.Glob(pattern)
	if err != nil {
		return nil, err
	}
	if len(paths) == 0 {
		return nil, fmt.Errorf("no checks match %s", pattern)
	}
	var checks []PreparedTask
	seen := map[string]bool{}
	for _, path := range paths {
		data, err := os.ReadFile(path) //nolint:gosec // G304: path matches the operator's pattern
		if err != nil {
			return nil, err
		}
		task, err := parseCheck(data)
		if err != nil {
			return nil, fmt.Errorf("check %s: %w", path, err)
		}
		if seen[task.ID] {
			return nil, fmt.Errorf("check %s: duplicate id %q", path, task.ID)
		}
		seen[task.ID] = true
		checks = append(checks, PreparedTask{Task: task, TaskDir: filepath.Dir(path)})
	}
	sort.SliceStable(checks, func(i, j int) bool {
		return slices.Index(Sections(), checks[i].Task.Small.Section) < slices.Index(Sections(), checks[j].Task.Small.Section)
	})
	return checks, nil
}

// parseCheck reads a check: a JSON header, then files, each after a line
// "-- path --". Paths start with work/ (the workspace), hidden/ (for grading
// only) or data/. An argument "@name" stands for the content of data/name.
func parseCheck(data []byte) (Task, error) {
	header, files := splitArchive(data)
	var file checkFile
	dec := json.NewDecoder(bytes.NewReader(header))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&file); err != nil {
		return Task{}, fmt.Errorf("header: %w", err)
	}
	small := file.SmallCheck
	small.Good, small.Wrong = file.Good, file.Wrong
	small.Files, small.Hidden = map[string]string{}, map[string]string{}
	saved := map[string]string{}
	for name, content := range files {
		kind, rest, _ := strings.Cut(name, "/")
		if !filepath.IsLocal(filepath.FromSlash(rest)) {
			return Task{}, fmt.Errorf("file %q is outside the workspace", name)
		}
		switch kind {
		case "work":
			small.Files[rest] = content
		case "hidden":
			small.Hidden[rest] = content
		case "data":
			saved[rest] = content
		default:
			return Task{}, fmt.Errorf("file %q must start with work/, hidden/ or data/", name)
		}
	}
	for i := range small.Frozen {
		if err := expandArgs(small.Frozen[i].Args, saved); err != nil {
			return Task{}, err
		}
	}
	for _, replies := range [][]CheckReply{small.Good, small.Wrong} {
		for i := range replies {
			if err := expandArgs(replies[i].Args, saved); err != nil {
				return Task{}, err
			}
		}
	}
	applyCheckDefaults(&file, small)
	task := Task{
		ID: string(small.Section) + "/" + file.ID, Prompt: file.Prompt, VerifyCmd: file.VerifyCmd,
		Check: Check{Cmd: file.CheckCmd}, Small: &small, TimeoutS: checkTimeoutS,
	}
	return task, validateCheck(file.ID, task)
}

// applyCheckDefaults fills in what checks with Go files share: a go.mod, and go
// test as both the visible and the hidden test. Other checks say what runs them.
func applyCheckDefaults(file *checkFile, small SmallCheck) {
	if !hasGoFile(small.Files) {
		return
	}
	goTest := []string{"go", "test", "-count=1", "./..."}
	if len(file.VerifyCmd) == 0 {
		file.VerifyCmd = goTest
	}
	if len(file.CheckCmd) == 0 && len(small.Hidden) > 0 {
		file.CheckCmd = goTest
	}
	if _, ok := small.Files["go.mod"]; !ok {
		small.Files["go.mod"] = "module example.com/m\n\ngo 1.22\n"
	}
}

func hasGoFile(files map[string]string) bool {
	for name := range files {
		if strings.HasSuffix(name, ".go") {
			return true
		}
	}
	return false
}

const checkTimeoutS = 300

// CheckDataset is the dataset name of runs of small checks.
const CheckDataset = "muxon-checks"

func validateCheck(id string, task Task) error {
	small := task.Small
	switch {
	case id == "" || task.Prompt == "":
		return errors.New("needs an id and a prompt")
	case small.Section.Title() == "":
		return fmt.Errorf("unknown section %q: use %s", small.Section, SectionNames())
	case len(task.VerifyCmd) == 0:
		return errors.New("needs a verify_cmd: only checks with Go files have a default")
	case len(small.Hidden) > 0 && len(task.Check.Cmd) == 0:
		return errors.New("needs a check_cmd to run the hidden files")
	case small.Turns < 1:
		return errors.New("turns must be at least 1")
	case len(task.Check.Cmd) == 0 && small.Expect.empty():
		return errors.New("needs hidden files, a check_cmd or an expect")
	case len(small.Good) == 0 || len(small.Wrong) == 0:
		return errors.New("needs good and wrong replies")
	}
	_, err := regexp.Compile(small.Expect.Answer)
	return err
}

func expandArgs(args map[string]any, saved map[string]string) error {
	for key, value := range args {
		text, ok := value.(string)
		if !ok || !strings.HasPrefix(text, "@") {
			continue
		}
		content, ok := saved[text[1:]]
		if !ok {
			return fmt.Errorf("argument %s names the missing file data/%s", key, text[1:])
		}
		args[key] = content
	}
	return nil
}

func splitArchive(data []byte) ([]byte, map[string]string) {
	files := map[string]string{}
	var header, current strings.Builder
	name := ""
	flush := func() {
		if name != "" {
			files[name] = current.String()
		}
		current.Reset()
	}
	text := strings.ReplaceAll(string(data), "\r\n", "\n")
	for _, line := range strings.SplitAfter(text, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "-- ") && strings.HasSuffix(trimmed, " --") && len(trimmed) > 6 {
			flush()
			name = strings.TrimSpace(trimmed[3 : len(trimmed)-3])
			continue
		}
		if name == "" {
			header.WriteString(line)
		} else {
			current.WriteString(line)
		}
	}
	flush()
	return []byte(header.String()), files
}

// FilterSections keeps the checks of the named sections, or every check when
// names is empty.
func FilterSections(checks []PreparedTask, names []string) ([]PreparedTask, error) {
	if len(names) == 0 {
		return checks, nil
	}
	wanted := map[Section]bool{}
	for _, name := range names {
		section := Section(strings.TrimSpace(name))
		if section.Title() == "" {
			return nil, fmt.Errorf("unknown section %q: use %s", name, SectionNames())
		}
		wanted[section] = true
	}
	var kept []PreparedTask
	for _, check := range checks {
		if check.Task.Small != nil && wanted[check.Task.Small.Section] {
			kept = append(kept, check)
		}
	}
	if len(kept) == 0 {
		return nil, fmt.Errorf("no selected check is in %s", strings.Join(names, " or "))
	}
	return kept, nil
}

func writeFiles(root string, files map[string]string) ([]string, error) {
	var written []string
	for name, content := range files {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil { //nolint:gosec // G301: a grading container must read the workspace
			return written, err
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil { //nolint:gosec // G306: a grading container must read the workspace
			return written, err
		}
		written = append(written, path)
	}
	return written, nil
}
