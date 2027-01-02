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

	"github.com/angelrdavila/muxon/harness/internal/atomicfile"
	"github.com/angelrdavila/muxon/harness/internal/security"
	"github.com/angelrdavila/muxon/harness/internal/verifier"
)

const (
	stateDir = ".muxon"

	// mapVersion changes when the same files would give a different map, or the cache
	// has another format.
	mapVersion = 3

	maxFileBytes = 1 << 20
	sniffBytes   = 8000
)

// Symbol is one name defined in a file. A text file in which no names were found
// has one Symbol without Name and Line.
type Symbol struct {
	Path string `json:"-"`
	Name string `json:"name,omitempty"`
	Line int    `json:"line,omitempty"`
}

// RepoMap is the cache on disk. Files has every file that could be read, by its path from
// the root with slashes.
type RepoMap struct {
	Version     int                   `json:"version"`
	GeneratedAt time.Time             `json:"generated_at"`
	Files       map[string]cachedFile `json:"files"`
}

// cachedFile has the symbols of a file and how it looked just before it was read. A binary
// file has no symbols.
type cachedFile struct {
	// Modified is in nanoseconds since 1970.
	Modified int64    `json:"modified"`
	Size     int64    `json:"size"`
	Symbols  []Symbol `json:"symbols,omitempty"`
}

// CachePath returns the workspace cache file path.
func CachePath(workspaceRoot string) string {
	return filepath.Join(workspaceRoot, stateDir, "index", "repomap.json")
}

// LoadOrBuild is [Build], but reads only files that are new or changed since the cache was
// written. It works without a usable cache, and when the cache can't be written.
func LoadOrBuild(workspaceRoot, goal string, ign *security.IgnoreRules, pol *security.Policy) ([]Symbol, error) {
	cache := CachePath(workspaceRoot)
	files, err := listFiles(workspaceRoot, ign, pol)
	if err != nil {
		return nil, err
	}
	syms, entries, changed := extractAll(files, loadCache(cache))
	if changed {
		_ = saveCache(cache, entries) // Without a cache the next call is only slower.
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
	syms, _, _ := extractAll(files, nil)
	rankSymbols(syms, goal)
	return syms, nil
}

type sourceFile struct {
	abs, rel string
	modified int64
	size     int64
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
		files = append(files, sourceFile{abs: abs, rel: rel, modified: info.ModTime().UnixNano(), size: info.Size()})
		return nil
	})
	return files, err
}

// extractAll returns the symbols of files in their order, and the entries for the next
// cache. It takes unchanged files from cached and reads the others on every processor.
// changed is set when entries differ from cached.
func extractAll(files []sourceFile, cached map[string]cachedFile) (syms []Symbol, entries map[string]cachedFile, changed bool) {
	perFile := make([][]Symbol, len(files))
	entries = make(map[string]cachedFile, len(files))
	var stale []int
	for i, f := range files {
		entry, ok := cached[f.rel]
		if !ok || entry.Modified != f.modified || entry.Size != f.size {
			stale = append(stale, i)
			continue
		}
		perFile[i], entries[f.rel] = entry.Symbols, entry
	}
	changed = len(entries) != len(cached)

	failed := make([]bool, len(files))
	next := make(chan int)
	var wg sync.WaitGroup
	for range min(runtime.GOMAXPROCS(0), len(stale)) {
		wg.Go(func() {
			for i := range next {
				found, err := extractFile(files[i])
				perFile[i], failed[i] = found, err != nil
			}
		})
	}
	for _, i := range stale {
		next <- i
	}
	close(next)
	wg.Wait()

	for _, i := range stale {
		if !failed[i] {
			f := files[i]
			entries[f.rel] = cachedFile{Modified: f.modified, Size: f.size, Symbols: perFile[i]}
			changed = true
		}
	}
	return slices.Concat(perFile...), entries, changed
}

func extractFile(f sourceFile) ([]Symbol, error) {
	b, err := os.ReadFile(f.abs)
	if err != nil {
		return nil, err
	}
	if bytes.IndexByte(b[:min(len(b), sniffBytes)], 0) >= 0 {
		return nil, nil
	}
	if found := extractSymbols(f.rel, string(b)); len(found) > 0 {
		return found, nil
	}
	return []Symbol{{Path: f.rel}}, nil
}

// loadCache returns the files of the cache, or none if it is missing, damaged or from
// another version.
func loadCache(cache string) map[string]cachedFile {
	b, err := os.ReadFile(cache) //nolint:gosec // G304: muxon's own cache file in the workspace
	if err != nil {
		return nil
	}
	var m RepoMap
	if err := json.Unmarshal(b, &m); err != nil || m.Version != mapVersion {
		return nil
	}
	for rel, entry := range m.Files {
		for i := range entry.Symbols {
			entry.Symbols[i].Path = rel
		}
	}
	return m.Files
}

func saveCache(cache string, entries map[string]cachedFile) error {
	if err := os.MkdirAll(filepath.Dir(cache), 0o755); err != nil {
		return err
	}
	b, err := json.Marshal(RepoMap{Version: mapVersion, GeneratedAt: time.Now().UTC(), Files: entries})
	if err != nil {
		return err
	}
	return atomicfile.Write(cache, b, 0o644)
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
