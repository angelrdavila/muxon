package lint

import "testing"

func TestConsistent(t *testing.T) {
	tests := []struct {
		name string
		got  int
		want int
	}{
		{name: "A", got: A(), want: 1},
		{name: "B", got: B(), want: 1},
		{name: "Total call site", got: Total(), want: 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.got != tt.want {
				t.Fatalf("got %d, want %d", tt.got, tt.want)
			}
		})
	}
}
