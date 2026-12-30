package subproc

import (
	"strings"
	"testing"
)

func TestTailKeepsTheEnd(t *testing.T) {
	tail := NewTail(5)
	for _, part := range []string{"abc", "def", "gh"} {
		if n, err := tail.Write([]byte(part)); n != len(part) || err != nil {
			t.Fatalf("Write(%q) = %d, %v", part, n, err)
		}
	}
	if got := tail.String(); !strings.HasSuffix(got, "\ndefgh") || !strings.Contains(got, "dropped") {
		t.Errorf("String() = %q, want the last 5 bytes and a note", got)
	}
}

func TestTailFrom(t *testing.T) {
	tail := NewTail(5)
	var got []string
	var at int64
	read := func() {
		var out []byte
		out, at = tail.From(at)
		got = append(got, string(out))
	}
	read()
	for _, part := range []string{"abc", "de", "fghijkl"} {
		_, _ = tail.Write([]byte(part))
		read()
	}
	read()
	if want := "|abc|de|hijkl|"; strings.Join(got, "|") != want || at != 12 {
		t.Errorf("From() = %q up to %d, want %q up to 12", strings.Join(got, "|"), at, want)
	}
}
