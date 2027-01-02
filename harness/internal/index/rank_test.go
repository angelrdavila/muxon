package index

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/angelrdavila/muxon/harness/internal/security"
)

// order returns the paths of the map of files for goal, best first.
func order(t *testing.T, files map[string]string, goal string) []string {
	t.Helper()
	m, err := Build(writeFiles(t, files), goal, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	var paths []string
	for _, f := range m.files {
		paths = append(paths, f.path)
	}
	return paths
}

func wantBefore(t *testing.T, paths []string, first, second string) {
	t.Helper()
	a, b := slices.Index(paths, first), slices.Index(paths, second)
	if a < 0 || b < 0 || a > b {
		t.Errorf("order = %q, want %s before %s", paths, first, second)
	}
}

func TestUsedFileBeatsUnusedOnes(t *testing.T) {
	t.Parallel()
	files := map[string]string{
		"a_unused.zorp": "proc drawMoon(a) {\n}\n",
		"z_used.zorp":   "proc loadConfig(a) {\n}\n",
	}
	for i := range 5 {
		files[fmt.Sprintf("m%d.zorp", i)] = fmt.Sprintf("proc stepNumber%d(a) {\n  loadConfig(a)\n}\n", i)
	}
	if got := order(t, files, ""); got[0] != "z_used.zorp" {
		t.Errorf("order = %q, want the used file first", got)
	}
}

func TestCommonNamesDoNotDominate(t *testing.T) {
	t.Parallel()
	files := map[string]string{"core.py": "def load_ledger():\n    pass\n"}
	for i := range 20 {
		files[fmt.Sprintf("cmd%02d.py", i)] = fmt.Sprintf("def run_main():\n    pass\n\ndef only_%d():\n    run_main()\n    load_ledger()\n", i)
	}
	if got := order(t, files, ""); got[0] != "core.py" {
		t.Errorf("order = %q, want the one definition of a name before those of a name everyone defines", got)
	}
}

func TestWordsInCommentsDoNotDominate(t *testing.T) {
	t.Parallel()
	files := map[string]string{
		"a_words.js": "function still() {\n}\nfunction more() {\n}\n",
		"store.js":   "function openStore() {\n}\n",
	}
	for i := range 10 {
		files[fmt.Sprintf("m%d.js", i)] = fmt.Sprintf("// This is still one more part.\nfunction part%dOf() {\n  openStore()\n}\n", i)
	}
	wantBefore(t, order(t, files, ""), "store.js", "a_words.js")
}

func TestGoalPutsWhatItMentionsFirst(t *testing.T) {
	t.Parallel()
	files := map[string]string{
		"hub.go":                  "func loadEverything() {\n}\n",
		"results.go":              "func PaginateResults() {\n  cutSlices()\n}\n",
		"slices.go":               "func cutSlices() {\n}\n",
		"other.go":                "func drawMoon() {\n}\n",
		"lib/pagination_helper.q": "proc turn_over(a) {\n}\n",
		"lib/read-file.sh":        "print-lines() {\n}\n",
		"sum_test.go":             "func checkSum() {\n}\n",
		"notes/plan.txt":          "nothing\n",
	}
	for i := range 6 {
		files[fmt.Sprintf("m%d.go", i)] = fmt.Sprintf("// the bug\nfunc step%dNow() {\n  loadEverything()\n}\n", i)
	}
	for _, tt := range []struct{ goal, first string }{
		{"", "hub.go"},
		{"zzz qqq", "hub.go"},
		{"call PaginateResults twice", "results.go"},
		{"where do we paginate results?", "results.go"},
		{"fix the lib/pagination_helper.q file", "lib/pagination_helper.q"},
		{"look at `slices.go`, please", "slices.go"},
		{"it fails at ./slices.go:12", "slices.go"},
		{`what is in notes\plan.txt?`, "notes/plan.txt"},
		{"print lines", "lib/read-file.sh"},
		{"the tests fail", "sum_test.go"},
	} {
		if got := order(t, files, tt.goal); got[0] != tt.first {
			t.Errorf("goal %q: order = %q, want %s first", tt.goal, got, tt.first)
		}
	}
	paginated := order(t, files, "fix the pagination bug")
	if top := paginated[:2]; !slices.Contains(top, "results.go") || !slices.Contains(top, "lib/pagination_helper.q") {
		t.Errorf("order = %q, want both files about pagination first", paginated)
	}
	wantBefore(t, paginated, "slices.go", "other.go")
}

func TestSimilarWords(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		a, b string
		want bool
	}{
		{"pagination", "paginate", true},
		{"configure", "configuration", true},
		{"test", "tests", true},
		{"rank", "ranking", true},
		{"context", "contest", false},
		{"port", "portrait", false},
		{"the", "them", false},
		{"cat", "dog", false},
	} {
		if got := similar(tt.a, tt.b); got != tt.want || similar(tt.b, tt.a) != tt.want {
			t.Errorf("similar(%q, %q) = %v, want %v both ways", tt.a, tt.b, got, tt.want)
		}
	}
}

func TestReferences(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		text string
		want []string
	}{
		{"x := load_it(a.Name, 0xff, 12ab)", []string{"x", "load_it", "a", "Name"}},
		{"größe = 大きさ + $el", []string{"größe", "大きさ", "$el"}},
		{"print-all-lines a - b --flag x-1", []string{"print", "all", "lines", "print-all-lines", "a", "b", "flag", "x"}},
		{"", nil},
		{"-", nil},
		{"a-", []string{"a"}},
	} {
		var got []string
		eachIdentifier(tt.text, func(name string) { got = append(got, name) })
		if !slices.Equal(got, tt.want) {
			t.Errorf("identifiers in %q = %q, want %q", tt.text, got, tt.want)
		}
	}
	for symbol, want := range map[string]string{"self.run": "run", "App::User": "User", `App\User`: "User", "name?": "name", "read-file": "read-file"} {
		if got := referredName(symbol); got != want {
			t.Errorf("referredName(%q) = %q, want %q", symbol, got, want)
		}
	}
	many := strings.Builder{}
	for i := range 3 * maxReferences {
		fmt.Fprintf(&many, "name%d\n", i)
	}
	if got := extractReferences("data.zorp", many.String()).len(); got != maxReferences {
		t.Errorf("references of a huge file = %d, want %d", got, maxReferences)
	}
}

func TestSameFilesAndGoalGiveTheSameMap(t *testing.T) {
	t.Parallel()
	dir := writeFiles(t, largeRepo())
	const goal = "fix the order service"
	first, err := LoadOrBuild(dir, goal, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	for range 5 {
		again, err := LoadOrBuild(dir, goal, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		for _, size := range []int{1000, 4000, 1 << 20} {
			if first.Render(size) != again.Render(size) {
				t.Fatalf("the map of %d bytes differs", size)
			}
		}
	}
}

func TestReferencesComeFromTheCache(t *testing.T) {
	t.Parallel()
	files := map[string]string{"a_moon.py": "def draw_moon():\n", "z_used.py": "def load_all():\n"}
	for i := range 4 {
		files[fmt.Sprintf("m%d.py", i)] = fmt.Sprintf("def step_%d():\n    load_all()\n", i)
	}
	dir := writeFiles(t, files)
	first := func() string {
		t.Helper()
		m, err := LoadOrBuild(dir, "", nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		return m.files[0].path
	}
	if got := first(); got != "z_used.py" {
		t.Fatalf("first file = %s, want z_used.py", got)
	}
	rewrite := func(later time.Duration) {
		for i := range 4 {
			path := filepath.Join(dir, fmt.Sprintf("m%d.py", i))
			write(t, path, fmt.Sprintf("def step_%d():\n    draw_moon(\n", i), modified(t, path).Add(later))
		}
	}
	rewrite(0)
	if got := first(); got != "z_used.py" {
		t.Errorf("first file = %s, want z_used.py from the cache, because the files look unchanged", got)
	}
	rewrite(time.Hour)
	if got := first(); got != "a_moon.py" {
		t.Errorf("first file = %s, want a_moon.py after the files changed", got)
	}
}

func TestHiddenFilesDoNotCount(t *testing.T) {
	t.Parallel()
	files := map[string]string{
		".gitignore": "private/\n", ".env": "def env_secret():\n",
		"private/plans.py": "def secret_plan():\n    draw_moon()\n",
		"id_rsa.pem":       "def key_of_all():\n",
		"a_moon.py":        "def draw_moon():\n", "z_used.py": "def load_all():\n",
		"m.py": "def step_one():\n    load_all()\n    secret_plan()\n",
	}
	dir := writeFiles(t, files)
	pol := security.NewPolicy()
	ign, err := security.LoadIgnore(dir, pol)
	if err != nil {
		t.Fatal(err)
	}
	m, err := LoadOrBuild(dir, "secret plans in private/plans.py and .env", ign, pol)
	if err != nil {
		t.Fatal(err)
	}
	for _, size := range []int{220, 250, 300, 10_000} {
		for _, hidden := range []string{"private", "secret", "env", "id_rsa", "key_of_all"} {
			if text := m.Render(size); strings.Contains(text, hidden) {
				t.Errorf("map of %d bytes has %q:\n%s", size, hidden, text)
			}
		}
	}
	paths := []string{}
	for _, f := range m.files {
		paths = append(paths, f.path)
	}
	wantBefore(t, paths, "z_used.py", "a_moon.py")
}
