package director

import (
	"fmt"
	"log/slog"
	"strings"

	"github.com/PLACEHOLDER/muxon/harness/internal/browser"
	"github.com/PLACEHOLDER/muxon/harness/internal/config"
	"github.com/PLACEHOLDER/muxon/harness/internal/process"
	"github.com/PLACEHOLDER/muxon/harness/internal/tools"
)

const (
	permissionEdit = "edit"
	permissionFull = "full"
)

// commandsOffered reports whether the model gets tools that run commands.
func commandsOffered(cfg Config) bool {
	return approvedToolsOffered(cfg, cfg.AskCommand != nil)
}

// sitesOffered reports whether the model gets tools that open web addresses.
func sitesOffered(cfg Config) bool {
	return approvedToolsOffered(cfg, cfg.AskSite != nil)
}

// approvedToolsOffered reports whether the model gets tools whose calls need approval.
// The edit tier needs a user to give it, which canAsk stands for. A headless session
// needs the full tier and auto-approval.
func approvedToolsOffered(cfg Config, canAsk bool) bool {
	if cfg.BenchmarkPolicy.Enabled() {
		return false
	}
	switch cfg.Permission {
	case "", permissionEdit:
		return cfg.Interactive && canAsk
	case permissionFull:
		return cfg.Interactive || cfg.AutoApprove
	default:
		return false
	}
}

// browserOptions reads how the user wants the browser to start.
func browserOptions() (browser.Options, error) {
	uc, err := config.LoadUserConfig()
	return browser.Options{Path: uc.Browser.Path, Visible: uc.Browser.Visible, Args: uc.Browser.Args}, err
}

func closeBrowser(b *browser.Browser) {
	if err := b.Close(); err != nil {
		slog.Warn("could not end the browser", "err", err)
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

// runningNote tells the model at the start of a goal what still runs from an earlier
// one. noBaseline says that the check before the first edit was left out for that: it
// could fail because of them, or break them.
func runningNote(running []*process.Process, noBaseline bool) string {
	if len(running) == 0 {
		return ""
	}
	names := make([]string, len(running))
	for i, p := range running {
		info := p.Info()
		names[i] = fmt.Sprintf("%s (%s)", info.Name, tools.FormatCommand(info.Argv))
	}
	note := "Still running in the background: " + strings.Join(names, ", ") + ".\n"
	if noBaseline {
		note += "The checks did not run before your edits because of that, so a failure may be older than them.\n"
	}
	return note
}
