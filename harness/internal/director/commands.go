package director

import (
	"github.com/PLACEHOLDER/muxon/harness/internal/config"
)

const (
	permissionEdit = "edit"
	permissionFull = "full"
)

// commandsOffered reports whether the model gets tools that run commands. The
// edit tier needs a user to approve each command. A headless session needs the
// full tier and auto-approval.
func commandsOffered(cfg Config) bool {
	if cfg.BenchmarkPolicy.Enabled() {
		return false
	}
	switch cfg.Permission {
	case "", permissionEdit:
		return cfg.Interactive && cfg.AskCommand != nil
	case permissionFull:
		return cfg.Interactive || cfg.AutoApprove
	default:
		return false
	}
}

// providerKeyNames lists the environment variables that hold provider keys.
func providerKeyNames(manifest *config.Manifest) []string {
	var names []string
	for _, provider := range manifest.Providers {
		if provider.APIKeyEnv != "" {
			names = append(names, provider.APIKeyEnv)
		}
	}
	return names
}
