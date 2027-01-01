package security

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	ignore "github.com/sabhiram/go-gitignore"

	"github.com/angelrdavila/muxon/harness/internal/mockup"
)

const (
	gitDir        = ".git"
	gitIgnoreFile = ".gitignore"
	ownIgnoreFile = ".muxonignore"
)

// dependencyDirs hold other people's code, so search and the repo map skip them
// even when they are committed.
var dependencyDirs = []string{"node_modules", "vendor", ".venv"}

// outputDirs usually hold generated files. The names are also used for source
// code, so they are skipped only in a project without a .gitignore, which would
// say what is generated.
var outputDirs = []string{"dist", "build", "target"}

// IgnoreRules decides which paths search, list and the repo map leave out. Later
// rules win, as in a .gitignore: muxon's defaults, .gitignore, .muxonignore. A
// line such as "!vendor/" in .muxonignore shows a directory again. The rules don't
// count for mock-ups, which are ignored only to keep them out of commits.
type IgnoreRules struct {
	rules  *ignore.GitIgnore
	root   string
	policy *Policy

	mu     sync.Mutex
	nested map[string]*ignore.GitIgnore
}

// LoadIgnore loads .gitignore and .muxonignore from the workspace root. The
// .gitignore files of subdirectories are read when a path below them is checked.
func LoadIgnore(root string, policy *Policy) (*IgnoreRules, error) {
	lines := append([]string(nil), dependencyDirs...)
	project, ok := readLines(filepath.Join(root, gitIgnoreFile))
	if !ok {
		lines = append(lines, outputDirs...)
	}
	own, _ := readLines(filepath.Join(root, ownIgnoreFile))
	lines = append(append(lines, project...), own...)
	return &IgnoreRules{
		rules: ignore.CompileIgnoreLines(lines...), root: root, policy: policy,
		nested: map[string]*ignore.GitIgnore{},
	}, nil
}

// IsIgnoreFile reports whether a workspace path holds ignore rules.
func IsIgnoreFile(path string) bool {
	name := filepath.Base(path)
	return name == gitIgnoreFile || name == ownIgnoreFile
}

func readLines(path string) ([]string, bool) {
	b, err := os.ReadFile(path) //nolint:gosec // G304: an ignore file inside the workspace
	if err != nil {
		return nil, false
	}
	return strings.Split(strings.ReplaceAll(string(b), "\r\n", "\n"), "\n"), true
}

// IsBulkDir reports a directory name that a listing shows as one row with a
// count when the directory is skipped.
func IsBulkDir(name string) bool {
	return name == gitDir || slices.Contains(dependencyDirs, name) || slices.Contains(outputDirs, name)
}

// SkipInSearchList reports whether search and list leave out the file rel.
func (r *IgnoreRules) SkipInSearchList(rel string) bool {
	return r.skip(filepath.ToSlash(filepath.Clean(rel)))
}

// SkipDir reports whether search and list leave out everything in the directory rel.
func (r *IgnoreRules) SkipDir(rel string) bool {
	rel = filepath.ToSlash(filepath.Clean(rel))
	return rel != "." && r.skip(rel+"/")
}

func (r *IgnoreRules) skip(rel string) bool {
	if rel == "." {
		return false
	}
	if slices.Contains(strings.Split(rel, "/"), gitDir) {
		return true
	}
	if r == nil {
		return false
	}
	if r.policy != nil && r.policy.DenyRead(strings.TrimSuffix(rel, "/")) {
		return true
	}
	if mockup.Named(rel) {
		return rel == mockup.IgnoreFile
	}
	return r.rules.MatchesPath(rel) || r.nestedMatch(rel)
}

func (r *IgnoreRules) nestedMatch(rel string) bool {
	for i, c := range rel {
		if c != '/' || i == len(rel)-1 {
			continue
		}
		if rules := r.rulesIn(rel[:i]); rules != nil && rules.MatchesPath(rel[i+1:]) {
			return true
		}
	}
	return false
}

func (r *IgnoreRules) rulesIn(dir string) *ignore.GitIgnore {
	r.mu.Lock()
	defer r.mu.Unlock()
	rules, seen := r.nested[dir]
	if !seen {
		if lines, ok := readLines(filepath.Join(r.root, filepath.FromSlash(dir), gitIgnoreFile)); ok {
			rules = ignore.CompileIgnoreLines(lines...)
		}
		r.nested[dir] = rules
	}
	return rules
}

// CountDirEntries counts files under a directory (for collapse label).
func CountDirEntries(absDir string) int {
	n := 0
	_ = filepath.WalkDir(absDir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if path == absDir {
			return nil
		}
		n++
		if d.IsDir() && IsBulkDir(d.Name()) {
			return filepath.SkipDir
		}
		return nil
	})
	return n
}
