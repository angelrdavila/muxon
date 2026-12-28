package sum

import "testing"

func TestSumHidden(t *testing.T) {
	tests := []struct {
		name string
		a    int
		b    int
		want int
	}{
		{name: "positive", a: 2, b: 3, want: 5},
		{name: "negative and positive", a: -1, b: 4, want: 3},
		{name: "both negative", a: -2, b: -3, want: -5},
		{name: "zero identity", a: 0, b: 7, want: 7},
		{name: "commuted", a: 9, b: 2, want: 11},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Sum(tt.a, tt.b); got != tt.want {
				t.Fatalf("Sum(%d, %d) = %d, want %d", tt.a, tt.b, got, tt.want)
			}
		})
	}
}
