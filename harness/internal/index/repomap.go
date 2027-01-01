// Package index builds the repo map: the names a project defines and where.
package index

import (
	"bytes"
	"encoding/json"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/angelrdavila/muxon/harness/internal/security"
	"github.com/angelrdavila/muxon/harness/internal/verifier"
)

const (
	stateDir = ".muxon"

	// mapVersion changes when the same files would give a different map.
	mapVersion = 2

	maxFileBytes = 1 << 20
	sniffBytes   = 8000
)

// Symbol is one name defined in a file. A text file in which no names were found
// has one Symbol without Name and Line.
type Symbol struct {
	Path string `json:"path"`
	Name string `json:"name,omitempty"`
	Line int    `json:"line,omitempty"`
}

// RepoMap is a ranked symbol list on disk.
type RepoMap struct {
	Version     int       `json:"version"`
	GeneratedAt time.Time `json:"generated_at"`
	Symbols     []Symbol  `json:"symbols"`
}

// CachePath returns the workspace cache file path.
func CachePath(workspaceRoot string) string {
	return filepath.Join(workspaceRoot, stateDir, "index", "repomap.json")
}

// LoadOrBuild returns ranked symbols, using JSON cache when fresh enough.
func LoadOrBuild(workspaceRoot, goal string, ign *security.IgnoreRules, pol *security.Policy) ([]Symbol, error) {
	cache := CachePath(workspaceRoot)
	files, err := listFiles(workspaceRoot, ign, pol)
	if err != nil {
		return nil, err
	}
	syms, ok := loadCache(cache, files)
	if !ok {
		syms = extractAll(files)
		_ = saveCache(cache, syms)
	}
	rankSymbols(syms, goal)
	return syms, nil
}

// Build returns the symbols of every text file in the workspace, ranked for goal.
func Build(workspaceRoot, goal string, ign *security.IgnoreRules, pol *security.Policy) ([]Symbol, error) {
	files, err := listFiles(workspaceRoot, ign, pol)
	if err != nil {
		return nil, err
	}
	syms := extractAll(files)
	rankSymbols(syms, goal)
	return syms, nil
}

type sourceFile struct {
	abs, rel string
	modified time.Time
}

// listFiles returns the files that search would look at. Hidden ones are left
// out, and with them muxon's own state, which holds a copy of every file it edits.
func listFiles(root string, ign *security.IgnoreRules, pol *security.Policy) ([]sourceFile, error) {
	var files []sourceFile
	err := filepath.WalkDir(root, func(abs string, d os.DirEntry, err error) error {
		if err != nil || abs == root {
			return nil
		}
		rel, err := filepath.Rel(root, abs)
		if err != nil {
			return nil
		}
		rel = filepath.ToSlash(rel)
		hidden := strings.HasPrefix(d.Name(), ".")
		if d.IsDir() {
			if hidden || ign.SkipDir(rel) {
				return filepath.SkipDir
			}
			return nil
		}
		if hidden || !d.Type().IsRegular() || ign.SkipInSearchList(rel) || pol != nil && pol.DenyRead(rel) {
			return nil
		}
		info, err := d.Info()
		if err != nil || info.Size() > maxFileBytes {
			return nil
		}
		files = append(files, sourceFile{abs: abs, rel: rel, modified: info.ModTime()})
		return nil
	})
	return files, err
}

// extractAll reads the files on every processor and keeps their order.
func extractAll(files []sourceFile) []Symbol {
	perFile := make([][]Symbol, len(files))
	next := make(chan int)
	var wg sync.WaitGroup
	for range min(runtime.GOMAXPROCS(0), len(files)) {
		wg.Go(func() {
			for i := range next {
				perFile[i] = extractFile(files[i])
			}
		})
	}
	for i := range files {
		next <- i
	}
	close(next)
	wg.Wait()
	return slices.Concat(perFile...)
}

func extractFile(f sourceFile) []Symbol {
	b, err := os.ReadFile(f.abs)
	if err != nil || bytes.IndexByte(b[:min(len(b), sniffBytes)], 0) >= 0 {
		return nil
	}
	if found := extractSymbols(f.rel, string(b)); len(found) > 0 {
		return found
	}
	return []Symbol{{Path: f.rel}}
}

// loadCache returns the cached symbols unless one of files is newer, or a file
// of the map is gone.
func loadCache(cache string, files []sourceFile) ([]Symbol, bool) {
	info, err := os.Stat(cache)
	if err != nil {
		return nil, false
	}
	b, err := os.ReadFile(cache) //nolint:gosec // G304: muxon's own cache file in the workspace
	if err != nil {
		return nil, false
	}
	var m RepoMap
	if err := json.Unmarshal(b, &m); err != nil || m.Version != mapVersion {
		return nil, false
	}
	present := make(map[string]bool, len(files))
	for _, f := range files {
		if f.modified.After(info.ModTime()) {
			return nil, false
		}
		present[f.rel] = true
	}
	for _, s := range m.Symbols {
		if !present[s.Path] {
			return nil, false
		}
	}
	return m.Symbols, true
}

func saveCache(cache string, syms []Symbol) error {
	if err := os.MkdirAll(filepath.Dir(cache), 0o755); err != nil {
		return err
	}
	b, err := json.Marshal(RepoMap{Version: mapVersion, GeneratedAt: time.Now().UTC(), Symbols: syms})
	if err != nil {
		return err
	}
	return os.WriteFile(cache, b, 0o644)
}

// rankSymbols puts names that match the goal first and files without names last.
func rankSymbols(syms []Symbol, goal string) {
	words := goalWords(goal)
	scores := make(map[Symbol]int, len(syms))
	for _, s := range syms {
		scores[s] = scoreSymbol(s, words)
	}
	sort.SliceStable(syms, func(i, j int) bool {
		if a, b := scores[syms[i]], scores[syms[j]]; a != b {
			return a > b
		}
		return syms[i].Name != "" && syms[j].Name == ""
	})
}

func goalWords(goal string) []string {
	var words []string
	for _, w := range strings.Fields(strings.ToLower(goal)) {
		if len(w) >= 3 {
			words = append(words, w)
		}
	}
	return words
}

func scoreSymbol(s Symbol, goal []string) int {
	score := 0
	low := strings.ToLower(s.Path + " " + s.Name)
	aboutTests := false
	for _, w := range goal {
		if strings.Contains(low, w) {
			score += 10
		}
		aboutTests = aboutTests || strings.Contains(w, "test")
	}
	if aboutTests && verifier.ProtectedTestPath(s.Path) {
		score += 5
	}
	return score
}

// FormatSymbols renders one path:name:line per symbol, and only the path of a
// file without symbols.
func FormatSymbols(syms []Symbol, maxBytes int) string {
	var b strings.Builder
	for _, s := range syms {
		line := path.Clean(s.Path)
		if s.Name != "" {
			line += ":" + s.Name + ":" + strconv.Itoa(s.Line)
		}
		line += "\n"
		if maxBytes > 0 && b.Len()+len(line) > maxBytes {
			break
		}
		b.WriteString(line)
	}
	return b.String()
}
