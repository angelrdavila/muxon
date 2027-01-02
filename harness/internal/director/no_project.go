package director

import "github.com/angelrdavila/muxon/harness/internal/config"

// effectiveConfig returns the settings for a goal. Without a project they are those of the user,
// without the commands that build or check a project.
func effectiveConfig(cfg Config, root string) config.EffectiveConfig {
	if !cfg.NoProject {
		settings, _ := config.LoadEffective(root)
		return settings
	}
	settings := config.LoadUserEffective()
	settings.VerifyCommand, settings.FilterCommand, settings.AffectedCommand = "", "", ""
	return settings
}
