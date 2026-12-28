package lookup

import "testing"

func TestLabel(t *testing.T) {
	tests := []struct {
		key  string
		want string
	}{
		{key: "a", want: "alpha"},
		{key: "z", want: "unknown"},
		{key: "", want: "unknown"},
		{key: "A", want: "unknown"},
		{key: "alpha", want: "unknown"},
	}
	for _, tt := range tests {
		if got := Label(tt.key); got != tt.want {
			t.Errorf("Label(%q) = %q, want %q", tt.key, got, tt.want)
		}
	}
}
