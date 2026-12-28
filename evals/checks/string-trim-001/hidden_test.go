package text

import "testing"

func TestClean(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{name: "spaces", input: " a ", want: "a"},
		{name: "tabs and newlines", input: "\t\n a \r\n", want: "a"},
		{name: "unicode whitespace", input: "\u2003a\u00a0", want: "a"},
		{name: "empty", input: "", want: ""},
		{name: "only whitespace", input: " \t\n", want: ""},
		{name: "already clean", input: "alpha", want: "alpha"},
		{name: "preserve internal whitespace", input: "  alpha beta\tgamma  ", want: "alpha beta\tgamma"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Clean(tt.input); got != tt.want {
				t.Fatalf("Clean(%q) = %q, want %q", tt.input, got, tt.want)
			}
		})
	}
}
