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
