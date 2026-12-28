package director

import (
	"context"

	"github.com/PLACEHOLDER/muxon/harness/internal/observability"
	"github.com/PLACEHOLDER/muxon/harness/internal/verifier"
)

// startupWanted reports whether a web app is also started once its verify
// command passes. Without a setting, muxon does that only when it chose the
// verify command itself, because a command from the user is the whole check.
func startupWanted(cfg Config, setting *bool, opt verifier.ResolveOptions, userCommand string) bool {
	if cfg.BenchmarkPolicy.Enabled() {
		return false
	}
	if setting != nil {
		return *setting
	}
	return opt.CLIOverride == "" && opt.ConfigCmd == "" && len(cfg.VerifyArgv) == 0 && userCommand == ""
}

// checkStartup starts the app when it is a web project muxon knows. ran is false
// when there was nothing to start or the check was skipped. The error is non-nil
// only when ctx ends.
func checkStartup(ctx context.Context, root string, scrubKeys []string, details bool, emit func(observability.Event)) (res verifier.Result, ran bool, err error) {
	startup, ok := verifier.ResolveStartup(root)
	if !ok {
		return verifier.Result{}, false, nil
	}
	check, err := verifier.CheckStartup(ctx, root, startup, scrubKeys)
	if err != nil {
		return verifier.Result{}, false, err
	}
	if check.Skipped != "" {
		emit(observability.StartupSkippedEvent(check.Skipped))
		return verifier.Result{}, false, nil
	}
	ev := observability.VerifyRunEvent(check.Command, check.ExitCode, check.Passed, check.DurationMS)
	ev.Kind = observability.KindStartup
	if details {
		ev.Output = traceText(check.Excerpt)
	}
	emit(ev)
	return check.Result, true, nil
}
