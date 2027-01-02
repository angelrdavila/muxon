package index

import (
	"math"
	"path"
	"strings"
	"unicode/utf8"

	"github.com/angelrdavila/muxon/harness/internal/verifier"
)

const (
	// maxGoalWords bounds the work for a goal with a long pasted log.
	maxGoalWords = 100
	minWordRunes = 3
	// similarWord is how much a word counts that only resembles one of the goal.
	similarWord = 0.5
	// mentionWeight is how much more a path in the goal counts than a word.
	mentionWeight = 3
)

// goalMatcher finds what a goal mentions in paths and symbols. The zero value matches nothing.
type goalMatcher struct {
	words    []string
	mentions []string
	// weights has one weight for each word and then for each mention: the fewer files have
	// it, the more it counts. That makes "the" worth little without a list of such words.
	weights []float64
}

func newGoalMatcher(goal string) goalMatcher {
	var g goalMatcher
	seen := map[string]bool{}
	add := func(list *[]string, s string) {
		if !seen[s] && utf8.RuneCountInString(s) >= minWordRunes && len(*list) < maxGoalWords {
			seen[s] = true
			*list = append(*list, s)
		}
	}
	previous := ""
	for _, field := range strings.Fields(goal) {
		field = strings.ReplaceAll(strings.Trim(field, "`'\"“”‘’()[]{}<>,;:!?.@"), `\`, "/")
		if mention := strings.Trim(path.Clean(field), "/"); strings.ContainsAny(mention, "./") {
			if line := strings.LastIndex(mention, ":"); line > strings.LastIndex(mention, "/") {
				mention = mention[:line]
			}
			add(&g.mentions, strings.ToLower(mention))
		}
		words := splitWords(field)
		for _, w := range words {
			add(&g.words, w)
		}
		if len(words) == 1 && previous != "" {
			add(&g.words, previous+words[0])
		}
		previous = ""
		if len(words) == 1 {
			previous = words[0]
		}
	}
	return g
}

// splitWords returns the words of a name, and the whole name as one if it has several:
// "parse", "url" and "parseurl" for parseURL.
func splitWords(name string) []string {
	words := verifier.NameWords(name)
	if len(words) > 1 {
		words = append(words, strings.Join(words, ""))
	}
	return words
}

// hits says how well each word and mention of a goal matches, from 0 to 1.
type hits []float32

func (h hits) add(other hits) {
	for i, v := range other {
		h[i] = max(h[i], v)
	}
}

// wordHits remembers the hits of words that were looked up before. Use one per goroutine.
type wordHits struct {
	goal  *goalMatcher
	known map[string]hits
}

func (g *goalMatcher) lookup() wordHits { return wordHits{goal: g, known: map[string]hits{}} }

// addName adds the hits of the words in name to h.
func (w wordHits) addName(h hits, name string) {
	for _, word := range splitWords(name) {
		found, ok := w.known[word]
		if !ok {
			found = w.goal.match(word)
			w.known[word] = found
		}
		h.add(found)
	}
}

func (w wordHits) addPath(h hits, rel string) {
	for part := range strings.SplitSeq(rel, "/") {
		w.addName(h, strings.TrimSuffix(part, path.Ext(part)))
	}
	whole := "/" + strings.ToLower(rel) + "/"
	for i, mention := range w.goal.mentions {
		if strings.Contains(whole, "/"+mention+"/") {
			h[len(w.goal.words)+i] = 1
		}
	}
	if !verifier.ProtectedTestPath(rel) {
		return
	}
	for i, word := range w.goal.words {
		if strings.Contains(word, "test") {
			h[i] = 1
		}
	}
}

// match returns nil for a word that is not in the goal.
func (g *goalMatcher) match(word string) hits {
	var found hits
	for i, w := range g.words {
		strength := float32(0)
		if w == word {
			strength = 1
		} else if similar(w, word) {
			strength = similarWord
		}
		if strength > 0 {
			if found == nil {
				found = make(hits, g.size())
			}
			found[i] = strength
		}
	}
	return found
}

func (g *goalMatcher) size() int { return len(g.words) + len(g.mentions) }

// similar reports whether two words are likely forms of one, such as "pagination" and
// "paginate": most of the longer one is the same, and the shorter one ends right after it.
func similar(a, b string) bool {
	if len(a) > len(b) {
		a, b = b, a
	}
	same := 0
	for same < len(a) && a[same] == b[same] {
		same++
	}
	return same >= minWordRunes+1 && same >= len(a)-1 && 2*same > len(b)
}

// weigh sets the weights from the number of files, and of those that have each word. A word
// that every file has says nothing and weighs nothing.
func (g *goalMatcher) weigh(files int, having []int) {
	g.weights = make([]float64, g.size())
	for i := range g.weights {
		g.weights[i] = math.Log((1 + float64(files)/float64(max(having[i], 1))) / 2)
		if i >= len(g.words) {
			g.weights[i] *= mentionWeight
		}
	}
}

func (g *goalMatcher) score(h hits) float64 {
	score := 0.0
	for i, v := range h {
		score += float64(v) * g.weights[i]
	}
	return score
}
