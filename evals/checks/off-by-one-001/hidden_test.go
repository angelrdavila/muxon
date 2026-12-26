package seq

import "testing"

func TestLast(t *testing.T) {
	tests := []struct {
		n    int
		want int
	}{
		{n: 0, want: -1},
		{n: 1, want: 0},
		{n: 2, want: 1},
		{n: 5, want: 4},
		{n: 100, want: 99},
	}
	for _, tt := range tests {
		if got := Last(tt.n); got != tt.want {
			t.Errorf("Last(%d) = %d, want %d", tt.n, got, tt.want)
		}
	}
}
