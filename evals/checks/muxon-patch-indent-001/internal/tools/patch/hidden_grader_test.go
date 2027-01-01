package patch_test

import (
	"testing"

	"github.com/angelrdavila/muxon/harness/internal/tools/patch"
)

func TestHiddenWhitespaceStep(t *testing.T) {
	pair := func(search, replace string) []patch.Replacement {
		return []patch.Replacement{{Search: search, Replace: replace}}
	}
	tests := []struct {
		name    string
		content string
		reps    []patch.Replacement
		want    string
	}{
		{
			name:    "python body moves to its block",
			content: "class A:\n    def f(self):\n        return 1\n\n    def g(self):\n        return 2\n",
			reps:    pair("def f(self):\n    return 1", "def f(self):\n    if self.x:\n        return 3\n    return 1"),
			want:    "class A:\n    def f(self):\n        if self.x:\n            return 3\n        return 1\n\n    def g(self):\n        return 2\n",
		},
		{
			name:    "search indented deeper than the file",
			content: "a:\n  b: 1\n  c: 2\n",
			reps:    pair("      b: 1\n      c: 2", "      b: 1\n      c: 3\n      d: 4"),
			want:    "a:\n  b: 1\n  c: 3\n  d: 4\n",
		},
		{
			name:    "crlf file stays crlf",
			content: "one\r\n\ttwo\r\n\tthree\r\nfour\r\n",
			reps:    pair("two\nthree", "two\nnew\nthree"),
			want:    "one\r\n\ttwo\r\n\tnew\r\n\tthree\r\nfour\r\n",
		},
		{
			name:    "trailing whitespace elsewhere survives",
			content: "keep  \n\n\n  a\n  b\nend\t",
			reps:    pair("a\nb", "a\nc"),
			want:    "keep  \n\n\n  a\n  c\nend\t",
		},
		{
			name:    "no newline at end of file",
			content: "x\n  a\n  b",
			reps:    pair("a\nb\n", "a\nc\n"),
			want:    "x\n  a\n  c",
		},
		{
			name:    "empty replacement deletes the lines",
			content: "x\n  a\n  b\ny\n",
			reps:    pair("a\nb", ""),
			want:    "x\ny\n",
		},
		{
			name:    "blank replacement lines stay blank",
			content: "x\n\ta\n\tb\ny\n",
			reps:    pair("a\nb", "a\n\nb"),
			want:    "x\n\ta\n\n\tb\ny\n",
		},
		{
			name:    "exact pair next to a tolerant pair",
			content: "\tcall(1, 2)\n\tif x {\n\t\ty()\n\t}\n",
			reps: []patch.Replacement{
				{Search: "(1, 2)", Replace: "(3)"},
				{Search: "if x {\n\ty()\n}", Replace: "if x {\n\tz()\n}"},
			},
			want: "\tcall(3)\n\tif x {\n\t\tz()\n\t}\n",
		},
		{
			name:    "later pair sees the earlier edit",
			content: "\ta\n\tb\n\tend\n",
			reps: []patch.Replacement{
				{Search: "a\nb", Replace: "c\nd"},
				{Search: "c\nd\nend", Replace: "e\nend"},
			},
			want: "\te\n\tend\n",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			out, strategy, err := patch.ApplySearchReplace(tt.content, tt.reps)
			if err != nil {
				t.Fatal(err)
			}
			if strategy != "whitespace" {
				t.Errorf("strategy = %q, want whitespace", strategy)
			}
			if string(out) != tt.want {
				t.Errorf("got  %q\nwant %q", out, tt.want)
			}
		})
	}
}

func TestHiddenLadderStillRejects(t *testing.T) {
	const twice = "\tif a {\n\t\tx()\n\t}\n\tif b {\n\t\tx()\n\t}\n"
	for name, search := range map[string]string{
		"two places": "    x()\n    }",
		"blank":      "  \n\t",
	} {
		if out, strategy, err := patch.ApplySearchReplace(twice, []patch.Replacement{{Search: search, Replace: "gone"}}); err == nil {
			t.Errorf("%s: applied with %q: %q", name, strategy, out)
		}
	}
	out, strategy, err := patch.ApplySearchReplace("a b\nc\n", []patch.Replacement{{Search: "b\nc", Replace: "d"}})
	if err != nil || strategy != "exact" || string(out) != "a d\n" {
		t.Errorf("exact edit = %q, %q, %v", out, strategy, err)
	}
}
