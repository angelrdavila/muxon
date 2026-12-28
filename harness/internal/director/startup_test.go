package director

import (
	"testing"

	"github.com/PLACEHOLDER/muxon/harness/internal/tools"
	"github.com/PLACEHOLDER/muxon/harness/internal/verifier"
)

func TestStartupWanted(t *testing.T) {
	on, off := true, false
	tests := []struct {
		name    string
		cfg     Config
		setting *bool
		opt     verifier.ResolveOptions
		user    string
		want    bool
	}{
		{name: "detected command", want: true},
		{name: "turned off", setting: &off},
		{name: "command from config", opt: verifier.ResolveOptions{ConfigCmd: "npm test"}},
		{name: "command from flag", opt: verifier.ResolveOptions{CLIOverride: "npm test"}},
		{name: "command from user", user: "npm test"},
		{name: "own command, turned on", opt: verifier.ResolveOptions{ConfigCmd: "npm test"}, setting: &on, want: true},
		{name: "benchmark", cfg: Config{BenchmarkPolicy: &tools.BenchmarkPolicy{}}, setting: &on},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := startupWanted(tt.cfg, tt.setting, tt.opt, tt.user); got != tt.want {
				t.Errorf("startupWanted() = %t, want %t", got, tt.want)
			}
		})
	}
}
