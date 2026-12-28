package patch

import (
	"fmt"
	"strings"
)

// ApplySearchReplace runs the patch ladder for SEARCH/REPLACE edits.
func ApplySearchReplace(content string, reps []Replacement) ([]byte, string, error) {
	out, strat, err := ApplySearchReplaceExact(content, reps)
	if err == nil {
		return out, strat, nil
	}
	out, strat, err = applySearchReplaceWhitespace(content, reps)
	if err == nil {
		return out, strat, nil
	}
	out, strat, err = applySearchReplaceFuzzy(content, reps)
	if err == nil {
		return out, strat, nil
	}
	return nil, "", rejectWithContext(content, reps)
}

func applySearchReplaceWhitespace(content string, reps []Replacement) ([]byte, string, error) {
	out := content
	for _, r := range reps {
		if r.Search == "" {
			return nil, "", fmt.Errorf("empty search block")
		}
		if strings.Count(out, r.Search) == 1 {
			out = strings.Replace(out, r.Search, r.Replace, 1)
			continue
		}
		next, err := replaceLines(out, r)
		if err != nil {
			return nil, "", err
		}
		out = next
	}
	return []byte(out), "whitespace", nil
}

func replaceLines(content string, r Replacement) (string, error) {
	if strings.TrimSpace(r.Search) == "" {
		return "", fmt.Errorf("whitespace: blank search block")
	}
	lines := strings.SplitAfter(content, "\n")
	search := blockLines(r.Search)
	start := -1
	for i := 0; i+len(search) <= len(lines); i++ {
		if !sameLines(lines[i:i+len(search)], search) {
			continue
		}
		if start >= 0 {
			return "", fmt.Errorf("whitespace: not unique")
		}
		start = i
	}
	if start < 0 {
		return "", fmt.Errorf("whitespace: no match")
	}
	end := start + len(search)
	from, to := indentShift(lines[start:end], search)
	ending := "\n"
	if strings.HasSuffix(lines[start], "\r\n") {
		ending = "\r\n"
	}
	var b strings.Builder
	b.WriteString(strings.Join(lines[:start], ""))
	replace := blockLines(r.Replace)
	for i, line := range replace {
		if strings.TrimSpace(line) == "" {
			line = ""
		} else if strings.HasPrefix(line, from) {
			line = to + line[len(from):]
		}
		b.WriteString(line)
		if i < len(replace)-1 || strings.HasSuffix(lines[end-1], "\n") {
			b.WriteString(ending)
		}
	}
	b.WriteString(strings.Join(lines[end:], ""))
	return b.String(), nil
}

func blockLines(block string) []string {
	if block == "" {
		return nil
	}
	block = strings.TrimSuffix(strings.ReplaceAll(block, "\r\n", "\n"), "\n")
	return strings.Split(block, "\n")
}

func sameLines(file, search []string) bool {
	for i := range search {
		if strings.TrimSpace(file[i]) != strings.TrimSpace(search[i]) {
			return false
		}
	}
	return true
}

func indentShift(file, search []string) (from, to string) {
	for i, line := range search {
		if strings.TrimSpace(line) != "" {
			return indentOf(line), indentOf(file[i])
		}
	}
	return "", ""
}

func indentOf(line string) string {
	return line[:len(line)-len(strings.TrimLeft(line, " \t"))]
}

func applySearchReplaceFuzzy(content string, reps []Replacement) ([]byte, string, error) {
	out := content
	for _, r := range reps {
		if r.Search == "" {
			return nil, "", fmt.Errorf("empty search block")
		}
		idx, score := uniqueFuzzyMatch(out, r.Search)
		if idx < 0 || score < 0.85 {
			return nil, "", fmt.Errorf("fuzzy: no unique match")
		}
		out = out[:idx] + r.Replace + out[idx+len(r.Search):]
	}
	return []byte(out), "fuzzy", nil
}

func rejectWithContext(content string, reps []Replacement) error {
	if len(reps) == 0 {
		return fmt.Errorf("patch rejected")
	}
	search := reps[0].Search
	idx := strings.Index(content, search)
	if idx < 0 {
		idx = 0
	}
	start := max(0, idx-40)
	end := min(len(content), idx+len(search)+40)
	snippet := content[start:end]
	return fmt.Errorf("patch rejected; nearest lines:\n%s", snippet)
}

func normalizeEOL(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	lines := strings.Split(s, "\n")
	for i := range lines {
		lines[i] = strings.TrimSpace(lines[i])
	}
	return strings.Join(lines, "\n")
}

func uniqueFuzzyMatch(content, search string) (int, float64) {
	if strings.Count(content, search) == 1 {
		return strings.Index(content, search), 1.0
	}
	bestIdx := -1
	bestScore := 0.0
	count := 0
	for i := 0; i+len(search) <= len(content); i++ {
		window := content[i : i+len(search)]
		sc := similarity(window, search)
		if sc >= 0.85 {
			if sc > bestScore {
				bestScore = sc
				bestIdx = i
				count = 1
			} else if sc == bestScore && i != bestIdx {
				count++
			}
		}
	}
	if count != 1 {
		return -1, 0
	}
	return bestIdx, bestScore
}

func similarity(a, b string) float64 {
	if a == b {
		return 1
	}
	na := normalizeEOL(a)
	nb := normalizeEOL(b)
	if na == nb {
		return 1
	}
	if len(na) == 0 || len(nb) == 0 {
		return 0
	}
	matches := 0
	for i := 0; i < len(na) && i < len(nb); i++ {
		if na[i] == nb[i] {
			matches++
		}
	}
	denom := len(na)
	if len(nb) > denom {
		denom = len(nb)
	}
	return float64(matches) / float64(denom)
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func max(a, b int) int {
	if a > b {
		return a
	}
	return b
}

// ApplyUDiff runs the patch ladder for unified diffs.
func ApplyUDiff(content string, diff string) ([]byte, string, error) {
	out, strat, err := ApplyUDiffExact(content, diff)
	if err == nil {
		return out, strat, nil
	}
	return nil, "", fmt.Errorf("patch rejected: %v", err)
}
