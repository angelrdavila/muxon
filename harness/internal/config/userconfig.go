package config

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"sync"

	"github.com/BurntSushi/toml"
)

// UserConfig is ~/.muxon/config.toml (user-level only).
type UserConfig struct {
	Providers struct {
		Catalog string `toml:"catalog"`
	} `toml:"providers"`
	Models struct {
		// Catalog is the address of the public catalog that says what models cost when their
		// provider does not. Empty means models.dev, and "off" means none.
		Catalog string `toml:"catalog"`
	} `toml:"models"`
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
	Browser   BrowserConfig   `toml:"browser"`
	LlamaCpp  LlamaCppConfig  `toml:"llamacpp"`
	Dictation DictationConfig `toml:"dictation"`
	Worktree  struct {
		// Always gives every new chat a git worktree of its own, where there can be one.
		Always bool `toml:"always"`
	} `toml:"worktree"`
}

// DictationConfig says how muxon turns speech into text, which it does only on this computer. A
// project can't set it, because Recorder is a program that muxon runs.
type DictationConfig struct {
	// Model is a speech model for llama.cpp: a link, a file, or owner/model:precision. Empty
	// means the one that muxon suggests.
	Model string `toml:"model"`
	// Prompt goes to the model with each recording. Models that only write down speech need
	// none, and others have to be told.
	Prompt string `toml:"prompt"`
	// Recorder is a program with its arguments that records instead of muxon. It writes raw
	// samples to its output: 16 kHz, mono, signed 16-bit, little-endian.
	Recorder []string `toml:"recorder"`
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
	path, err := UserConfigPath()
	if err != nil {
		return UserConfig{}, err
	}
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

// NoModelCatalog turns the public catalog of models off, in the setting or in the variable
// that [ModelCatalog] reads.
const NoModelCatalog = "off"

// ModelCatalog returns what the user set as the address of the public catalog of models:
// MUXON_MODEL_CATALOG, or else the setting in config.toml.
func ModelCatalog() (string, error) {
	if set := os.Getenv("MUXON_MODEL_CATALOG"); set != "" {
		return set, nil
	}
	user, err := LoadUserConfig()
	return user.Models.Catalog, err
}

// UserConfigPath returns the path of config.toml, which may not exist.
func UserConfigPath() (string, error) {
	home, err := MuxonHome()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, "config.toml"), nil
}

// userConfigFile keeps two changes in this process from losing each other.
var userConfigFile sync.Mutex

// SetAlwaysWorktree saves whether every new chat gets a git worktree of its own.
func SetAlwaysWorktree(on bool) error { return setUserSwitch("worktree", "always", on) }

// setUserSwitch changes one setting in config.toml that is true or false. The rest of the file
// stays as the user wrote it, with its comments. A file in which that can't be done safely is
// not changed.
func setUserSwitch(table, key string, on bool) error {
	userConfigFile.Lock()
	defer userConfigFile.Unlock()
	path, err := UserConfigPath()
	if err != nil {
		return err
	}
	before, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	want := map[string]any{}
	if _, err := toml.Decode(string(before), &want); err != nil {
		return fmt.Errorf("%s has a mistake, so it was not changed: %w", path, err)
	}
	section, ok := want[table].(map[string]any)
	if !ok {
		section = map[string]any{}
		want[table] = section
	}
	section[key] = on
	after := withSwitch(string(before), table, key, on, ok)
	got := map[string]any{}
	if _, err := toml.Decode(after, &got); err != nil || !reflect.DeepEqual(got, want) {
		return fmt.Errorf("muxon can't change %s without touching other settings. Set %s = %t under [%s] there yourself", path, key, on, table)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(after), 0o644)
}

// withSwitch returns text with the setting on the line that has it, or else on a new line of
// its table. exists says whether text has that table. withSwitch knows the usual way to write
// one, and leaves text as it is if the table is written in another way, so the caller checks
// the result.
func withSwitch(text, table, key string, on, exists bool) string {
	header := regexp.MustCompile(`^\s*\[\s*` + regexp.QuoteMeta(table) + `\s*\]\s*(#.*)?$`)
	setting := regexp.MustCompile(`^(\s*` + regexp.QuoteMeta(key) + `\s*=\s*)(?:true|false)\b`)
	end := "\n"
	if strings.Contains(text, "\r\n") {
		end = "\r\n"
	}
	line := fmt.Sprintf("%s = %t", key, on)
	lines := strings.Split(text, "\n")
	at := slices.IndexFunc(lines, header.MatchString)
	if at < 0 {
		if exists {
			return text
		}
		if text != "" {
			text = strings.TrimRight(text, "\r\n") + end + end
		}
		return text + "[" + table + "]" + end + line + end
	}
	for i := at + 1; i < len(lines) && !strings.HasPrefix(strings.TrimSpace(lines[i]), "["); i++ {
		if setting.MatchString(lines[i]) {
			lines[i] = setting.ReplaceAllString(lines[i], fmt.Sprintf("${1}%t", on))
			return strings.Join(lines, "\n")
		}
	}
	lines[at] = strings.TrimRight(lines[at], "\r") + end + line + strings.TrimSuffix(end, "\n")
	return strings.Join(lines, "\n")
}
