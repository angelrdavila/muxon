package tui

import (
	"strings"
	"testing"
)

func TestFooterShowsVersion(t *testing.T) {
	t.Parallel()
	tests := []struct{ version, want string }{
		{"", "muxon dev "},
		{"dev", "muxon dev "},
		{"0.1.0", "muxon v0.1.0 "},
		{"v0.1.0", "muxon v0.1.0 "},
		{"0.2.0-gamma", "muxon v0.2.0-gamma "},
		{"0.1.0-10-g3802c35", "muxon v0.1.0-10 "},
	}
	for _, tt := range tests {
		m := sessionModel(t.TempDir())
		m.opt.Version = tt.version
		if got := m.footerView(76); !strings.Contains(got, tt.want) {
			t.Errorf("footerView() with version %q = %q, want it to contain %q", tt.version, got, tt.want)
		}
	}
}
