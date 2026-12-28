package calc

import "testing"

func TestAdd(t *testing.T) {
	tests := []struct {
		name string
		a    int
		b    int
		want int
	}{
		{name: "positive", a: 1, b: 2, want: 3},
		{name: "negative", a: -4, b: 2, want: -2},
		{name: "zero", a: 0, b: 0, want: 0},
		{name: "commuted", a: 7, b: -3, want: 4},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Add(tt.a, tt.b); got != tt.want {
				t.Fatalf("Add(%d, %d) = %d, want %d", tt.a, tt.b, got, tt.want)
			}
		})
	}
}

func TestDouble(t *testing.T) {
	tests := []struct {
		n    int
		want int
	}{
		{n: 3, want: 6},
		{n: 0, want: 0},
		{n: -4, want: -8},
		{n: 101, want: 202},
	}
	for _, tt := range tests {
		if got := Double(tt.n); got != tt.want {
			t.Errorf("Double(%d) = %d, want %d", tt.n, got, tt.want)
		}
	}
}
