package patch

import (
	"fmt"
	"slices"
	"strings"
)

// Replacement is one SEARCH/REPLACE pair.
type Replacement struct {
	Search  string `json:"search"`
	Replace string `json:"replace"`
}

// ApplySearchReplaceExact applies exact unique replacements in order.
func ApplySearchReplaceExact(content string, reps []Replacement) ([]byte, string, error) {
	out := content
	for _, r := range reps {
		if r.Search == "" {
			return nil, "", fmt.Errorf("empty search block")
		}
		if strings.Count(out, r.Search) != 1 {
			return nil, "", fmt.Errorf("search block must match exactly once")
		}
		out = strings.Replace(out, r.Search, r.Replace, 1)
	}
	return []byte(out), "exact", nil
}

// ApplyUDiffExact applies a unified diff. The strategy is "exact" when every hunk
// matches at its stated line and "fuzzy" when one had to be moved.
func ApplyUDiffExact(content string, diff string) ([]byte, string, error) {
	hunks, err := parseHunks(diff)
	if err != nil {
		return nil, "", err
	}
	lines := strings.Split(content, "\n")
	var out []string
	next := 0
	strategy := "exact"
	for i, h := range hunks {
		old := h.oldLines()
		at := h.index()
		if at < next || !matchesAt(lines, old, at) {
			at, err = locate(lines, old, next)
			if err != nil {
				return nil, "", fmt.Errorf("hunk %d: %w", i+1, err)
			}
			strategy = "fuzzy"
		}
		out = append(out, lines[next:at]...)
		for _, hl := range h.lines {
			if hl.kind != '-' {
				out = append(out, hl.text)
			}
		}
		next = at + len(old)
	}
	out = append(out, lines[next:]...)
	return []byte(strings.Join(out, "\n")), strategy, nil
}

func matchesAt(lines, old []string, at int) bool {
	if at < 0 || at+len(old) > len(lines) {
		return false
	}
	return slices.Equal(lines[at:at+len(old)], old)
}

func locate(lines, old []string, from int) (int, error) {
	if len(old) == 0 {
		return 0, fmt.Errorf("line number is out of range")
	}
	found := -1
	for i := from; i+len(old) <= len(lines); i++ {
		if !matchesAt(lines, old, i) {
			continue
		}
		if found >= 0 {
			return 0, fmt.Errorf("lines match in more than one place")
		}
		found = i
	}
	if found < 0 {
		return 0, fmt.Errorf("lines don't match the file")
	}
	return found, nil
}

type hunkLine struct {
	kind byte
	text string
}

type hunk struct {
	oldStart int
	addOnly  bool
	lines    []hunkLine
}

func (h hunk) index() int {
	if h.addOnly {
		return h.oldStart
	}
	return h.oldStart - 1
}

func (h hunk) oldLines() []string {
	var old []string
	for _, hl := range h.lines {
		if hl.kind != '+' {
			old = append(old, hl.text)
		}
	}
	return old
}

func parseHunks(diff string) ([]hunk, error) {
	var hunks []hunk
	for _, line := range strings.Split(strings.TrimRight(diff, "\r\n"), "\n") {
		if strings.HasPrefix(line, "@@") {
			h, err := parseHeader(line)
			if err != nil {
				return nil, err
			}
			hunks = append(hunks, h)
			continue
		}
		if len(hunks) == 0 {
			continue
		}
		h := &hunks[len(hunks)-1]
		if line == "" {
			h.lines = append(h.lines, hunkLine{kind: ' '})
			continue
		}
		if strings.IndexByte(" +-", line[0]) >= 0 {
			h.lines = append(h.lines, hunkLine{kind: line[0], text: line[1:]})
		}
	}
	if len(hunks) == 0 {
		return nil, fmt.Errorf("no hunk found")
	}
	for i, h := range hunks {
		if len(h.lines) == 0 {
			return nil, fmt.Errorf("hunk %d: empty", i+1)
		}
	}
	return hunks, nil
}

func parseHeader(line string) (hunk, error) {
	parts := strings.Fields(line)
	if len(parts) < 2 || !strings.HasPrefix(parts[1], "-") {
		return hunk{}, fmt.Errorf("bad hunk header")
	}
	start, count, hasCount := strings.Cut(parts[1][1:], ",")
	n, err := parseInt(start)
	if err != nil {
		return hunk{}, err
	}
	return hunk{oldStart: n, addOnly: hasCount && count == "0"}, nil
}

func parseInt(s string) (int, error) {
	var n int
	for _, c := range s {
		if c < '0' || c > '9' {
			return 0, fmt.Errorf("bad number")
		}
		n = n*10 + int(c-'0')
	}
	return n, nil
}
