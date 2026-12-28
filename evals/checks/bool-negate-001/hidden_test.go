package bit

import "testing"

func TestNot(t *testing.T) {
	tests := []struct {
		input bool
		want  bool
	}{
		{input: true, want: false},
		{input: false, want: true},
	}
	for _, tt := range tests {
		if got := Not(tt.input); got != tt.want {
			t.Errorf("Not(%t) = %t, want %t", tt.input, got, tt.want)
		}
	}
}
