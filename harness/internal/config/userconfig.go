package config

import (
	"os"
	"path/filepath"

	"github.com/BurntSushi/toml"
)

// UserConfig is ~/.muxon/config.toml (user-level only).
type UserConfig struct {
	Providers struct {
		Catalog string `toml:"catalog"`
	} `toml:"providers"`
	Session struct {
		MaxToolRounds int `toml:"max_tool_rounds"`
		// TokenBudget limits the uncached input and the output of one goal. Zero keeps
		// the default.
		TokenBudget              int     `toml:"token_budget"`
		CostBudgetUSD            float64 `toml:"cost_budget_usd"`
		EscalateAfterVerifyFails int     `toml:"escalate_after_verify_fails"`
		// MaxEscalations is nil when unset. Zero turns escalation off.
		MaxEscalations *int `toml:"max_escalations"`
	} `toml:"session"`
	Browser  BrowserConfig  `toml:"browser"`
	LlamaCpp LlamaCppConfig `toml:"llamacpp"`
}

// LlamaCppConfig says which llama-server runs the models on this computer, and how. A
// project can't set it, because Path is a program that muxon runs.
type LlamaCppConfig struct {
	// Path is the program, or its name if it is in PATH. Empty means the one in PATH, or
	// else one that muxon downloads.
	Path string `toml:"path"`
	// Args are extra flags for the program.
	Args []string `toml:"args"`
}

// BrowserConfig says which browser muxon drives for the model, and how it starts. A
// project can't set it, because Path is a program that muxon runs.
type BrowserConfig struct {
	// Path is the program, or its name if it is in PATH. Empty means the first common
	// browser that is found.
	Path string `toml:"path"`
	// Visible shows the window of the browser.
	Visible bool `toml:"visible"`
	// Args are extra flags for the browser.
	Args []string `toml:"args"`
}

// LoadUserConfig reads user config when present.
func LoadUserConfig() (UserConfig, error) {
	home, err := MuxonHome()
	if err != nil {
		return UserConfig{}, err
	}
	path := filepath.Join(home, "config.toml")
	if _, err := os.Stat(path); err != nil {
		if os.IsNotExist(err) {
			return UserConfig{}, nil
		}
		return UserConfig{}, err
	}
	var uc UserConfig
	if _, err := toml.DecodeFile(path, &uc); err != nil {
		return UserConfig{}, err
	}
	return uc, nil
}
