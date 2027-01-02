package index

import (
	"cmp"
	"math"
	"slices"

	"github.com/angelrdavila/muxon/harness/internal/verifier"
)

const (
	// damping is the share of a file's rank that it passes on to the files it uses. The rest
	// comes from the start ranks, so a lower value keeps the map closer to the goal.
	damping = 0.7
	// rankRounds is enough for the ranks to change by less than one percent.
	rankRounds = 12
	// goalShare is the part of the start ranks that goes to files which the goal matches. The
	// other files share the rest, so that a goal with misleading words still gives a useful map.
	goalShare = 0.9
	// matchPower makes one file that matches several words of the goal count for more than
	// several files that match one.
	matchPower = 3
	// distinctName is how much more a name of several words counts, such as loadCache. One word
	// alone, such as load, is often just a word in a comment.
	distinctName = 30
)

// Map is the repo map of a workspace, with its files ranked for a goal. It is not safe for
// concurrent use.
type Map struct {
	files []*mapFile
	goal  goalMatcher

	renderedFor int
	rendered    string
}

// mapFile is a text file with the symbols defined in it, in the order of their lines.
type mapFile struct {
	path    string
	symbols []mapSymbol
	rank    float64
	matches float64
	names   []int32
}

type mapSymbol struct {
	Symbol
	// rank is what the symbol adds to the rank of its file.
	rank float64
}

// newMap ranks the files in entries for goal. The same files and goal give the same map.
func newMap(files []sourceFile, entries map[string]cachedFile, goal string) *Map {
	m := &Map{goal: newGoalMatcher(goal)}
	refs := make([]references, 0, len(files))
	for _, f := range files {
		entry := entries[f.rel]
		if len(entry.Symbols) == 0 {
			continue
		}
		file := &mapFile{path: f.rel}
		for _, s := range entry.Symbols {
			if s.Name != "" {
				file.symbols = append(file.symbols, mapSymbol{Symbol: s})
			}
		}
		m.files = append(m.files, file)
		refs = append(refs, entry.References)
	}
	m.matchGoal(refs)
	m.rankByUse(refs)
	slices.SortStableFunc(m.files, func(a, b *mapFile) int {
		if c := cmp.Compare(a.group(), b.group()); c != 0 {
			return c
		}
		return cmp.Or(cmp.Compare(b.rank, a.rank), cmp.Compare(a.path, b.path))
	})
	return m
}

// group puts files last that have nothing to show but their path, unless the goal is about
// them.
func (f *mapFile) group() int {
	if len(f.symbols) == 0 && f.matches == 0 {
		return 1
	}
	return 0
}

// matchGoal sets how well each file matches the goal.
func (m *Map) matchGoal(refs []references) {
	size := m.goal.size()
	if size == 0 {
		return
	}
	inGoal := map[uint32][]int{}
	for i, word := range m.goal.words {
		inGoal[hashName(word)] = append(inGoal[hashName(word)], i)
	}
	const batch = 256
	batches := (len(m.files) + batch - 1) / batch
	found := make([]hits, len(m.files))
	mentioned := make([][]bool, len(m.files))
	onEveryProcessor(batches, func(b int) {
		lookup := m.goal.lookup()
		for i := b * batch; i < min((b+1)*batch, len(m.files)); i++ {
			h := make(hits, size)
			lookup.addPath(h, m.files[i].path)
			for _, s := range m.files[i].symbols {
				lookup.addName(h, s.Name)
			}
			has := make([]bool, size)
			for w, v := range h {
				has[w] = v > 0
			}
			for r := range refs[i].len() {
				for _, w := range inGoal[refs[i].at(r)] {
					has[w] = true
				}
			}
			found[i], mentioned[i] = h, has
		}
	})
	having := make([]int, size)
	for _, has := range mentioned {
		for w, ok := range has {
			if ok {
				having[w]++
			}
		}
	}
	m.goal.weigh(len(m.files), having)
	for i, h := range found {
		m.files[i].matches = m.goal.score(h)
	}
}

// rankByUse ranks files like PageRank ranks pages: a file is important if important files use
// what it defines. A name that many files use or define says less about each of them, so it
// carries less.
func (m *Map) rankByUse(refs []references) {
	definers := m.definers()
	uses := m.uses(refs, definers)
	weights := definers.weights(uses)
	totals := make([]float64, len(m.files))
	for i, names := range uses {
		for _, n := range names {
			totals[i] += weights[n]
		}
	}

	start := m.startRanks()
	ranks := slices.Clone(start)
	passed := make([]float64, len(weights))
	for range rankRounds {
		clear(passed)
		kept := 0.0
		for i, names := range uses {
			if totals[i] == 0 {
				kept += ranks[i]
				continue
			}
			share := ranks[i] / totals[i]
			for _, n := range names {
				passed[n] += share * weights[n]
			}
		}
		for i := range ranks {
			ranks[i] = (1 - damping + damping*kept) * start[i]
		}
		for n, files := range definers.files {
			for _, f := range files {
				ranks[f] += damping * passed[n] / float64(len(files))
			}
		}
	}
	for i, f := range m.files {
		f.rank = ranks[i]
		for s := range f.symbols {
			if n := f.names[s]; n >= 0 {
				f.symbols[s].rank = passed[n] / float64(len(definers.files[n]))
			}
		}
		f.names = nil
	}
}

// definitions gives each defined name a number. files has the files that define it, and
// distinct how much its form says that it is no ordinary word.
type definitions struct {
	numbers  map[uint32]int32
	files    [][]int32
	distinct []float64
}

func (m *Map) definers() definitions {
	d := definitions{numbers: map[uint32]int32{}}
	for i, f := range m.files {
		file := int32(i) //nolint:gosec // G115: a workspace has fewer files and names
		f.names = make([]int32, len(f.symbols))
		for s, symbol := range f.symbols {
			name := referredName(symbol.Name)
			if len(name) < minNameBytes {
				f.names[s] = -1
				continue
			}
			h := hashName(name)
			n, ok := d.numbers[h]
			if !ok {
				n = int32(len(d.files)) //nolint:gosec // G115: as above
				d.numbers[h] = n
				d.files = append(d.files, nil)
				d.distinct = append(d.distinct, 1)
				if len(verifier.NameWords(name)) > 1 {
					d.distinct[n] = distinctName
				}
			}
			f.names[s] = n
			if files := d.files[n]; len(files) == 0 || files[len(files)-1] != file {
				d.files[n] = append(files, file)
			}
		}
	}
	return d
}

// weights returns how much each name carries, from the names that each file uses.
func (d definitions) weights(uses [][]int32) []float64 {
	usedBy := make([]float64, len(d.files))
	for _, names := range uses {
		for _, n := range names {
			usedBy[n]++
		}
	}
	weights := make([]float64, len(usedBy))
	for n, files := range usedBy {
		if files > 0 {
			weights[n] = d.distinct[n] / (math.Sqrt(files) * float64(len(d.files[n])))
		}
	}
	return weights
}

// uses returns for each file the names it uses that another file defines.
func (m *Map) uses(refs []references, d definitions) [][]int32 {
	uses := make([][]int32, len(m.files))
	onEveryProcessor(len(m.files), func(i int) {
		for r := range refs[i].len() {
			n, ok := d.numbers[refs[i].at(r)]
			if ok && (len(d.files[n]) > 1 || d.files[n][0] != int32(i)) { //nolint:gosec // G115: as above
				uses[i] = append(uses[i], n)
			}
		}
	})
	return uses
}

// startRanks returns where the ranks come from before files pass them on. They add up to 1.
func (m *Map) startRanks() []float64 {
	total := 0.0
	for _, f := range m.files {
		total += math.Pow(f.matches, matchPower)
	}
	even := 1 / float64(max(len(m.files), 1))
	start := make([]float64, len(m.files))
	for i, f := range m.files {
		start[i] = even
		if total > 0 {
			start[i] = (1-goalShare)*even + goalShare*math.Pow(f.matches, matchPower)/total
		}
	}
	return start
}
