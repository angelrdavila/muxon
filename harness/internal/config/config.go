package config

import (
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/BurntSushi/toml"
)

// EffectiveConfig is merged user + project settings.
type EffectiveConfig struct {
	MaxPermission string
	Permission    string
	VerifyCommand string
	FilterCommand string
	// AffectedCommand runs only the tests that a change affects.
	AffectedCommand string
	// TestFiles are patterns that add to or, with a leading "!", take away from the
	// files muxon treats as tests.
	TestFiles   []string
	AllowCommit bool
	// VerifyTimeout is how long one run of the check may take. Zero means the default.
	VerifyTimeout time.Duration
	// DesignFile is the path of the file that says how the project looks, relative to the
	// workspace. Empty means the default.
	DesignFile string
	// WorktreeSetup is a command that prepares a new worktree, for example by installing what
	// the project needs. WorktreeTimeout is how long it may take. Zero means the default.
	WorktreeSetup   string
	WorktreeTimeout time.Duration
}

// LoadEffective merges config layers for a workspace.
func LoadEffective(workspaceRoot string) (EffectiveConfig, error) {
	out := userLayer()
	mergeFile(&out, filepath.Join(workspaceRoot, "muxon.toml"), true)
	out.Permission = CapPermission(out.Permission, out.MaxPermission)
	return out, nil
}

// LoadUserEffective is [LoadEffective] without the settings of a project, for one that is
// not trusted.
func LoadUserEffective() EffectiveConfig {
	out := userLayer()
	out.Permission = CapPermission(out.Permission, out.MaxPermission)
	return out
}

// userLayer returns the defaults with the settings of the user.
func userLayer() EffectiveConfig {
	out := EffectiveConfig{
		MaxPermission: "full",
		Permission:    "edit",
	}
	if home, err := MuxonHome(); err == nil {
		mergeFile(&out, filepath.Join(home, "config.toml"), false)
	}
	return out
}

type fileConfig struct {
	Security struct {
		Permission    string `toml:"permission"`
		MaxPermission string `toml:"max_permission"`
	} `toml:"security"`
	Verify struct {
		Command         string   `toml:"command"`
		FilterCommand   string   `toml:"filter_command"`
		AffectedCommand string   `toml:"affected_command"`
		TestFiles       []string `toml:"test_files"`
		Timeout         string   `toml:"timeout"`
	} `toml:"verify"`
	Git struct {
		AllowCommit bool `toml:"allow_commit"`
	} `toml:"git"`
	Design struct {
		File string `toml:"file"`
	} `toml:"design"`
	Worktree struct {
		Setup   string `toml:"setup"`
		Timeout string `toml:"timeout"`
	} `toml:"worktree"`
}

func mergeFile(out *EffectiveConfig, path string, project bool) {
	var fc fileConfig
	meta, err := toml.DecodeFile(path, &fc)
	if err != nil {
		return
	}
	if v := fc.Security.MaxPermission; v != "" {
		if project {
			v = CapPermission(v, out.MaxPermission)
		}
		out.MaxPermission = v
	}
	if v := fc.Security.Permission; v != "" {
		if project {
			v = CapPermission(v, out.Permission)
		}
		out.Permission = v
	}
	if fc.Verify.Command != "" {
		out.VerifyCommand = fc.Verify.Command
	}
	if fc.Verify.FilterCommand != "" {
		out.FilterCommand = fc.Verify.FilterCommand
	}
	if v := strings.TrimSpace(fc.Verify.AffectedCommand); v != "" {
		out.AffectedCommand = v
	}
	out.TestFiles = append(out.TestFiles, fc.Verify.TestFiles...)
	mergeTimeout(&out.VerifyTimeout, fc.Verify.Timeout, "verify", path)
	if v := strings.TrimSpace(fc.Worktree.Setup); v != "" {
		out.WorktreeSetup = v
	}
	mergeTimeout(&out.WorktreeTimeout, fc.Worktree.Timeout, "worktree", path)
	if fc.Git.AllowCommit {
		out.AllowCommit = true
	}
	if v := strings.TrimSpace(fc.Design.File); v != "" {
		out.DesignFile = v
	}
	if meta.IsDefined("verify", "baseline") {
		slog.Warn("[verify] baseline has no effect any more, because muxon runs the check only after a change; remove it", "file", path)
	}
}

// mergeTimeout sets out to the timeout of a table in the file at path, if it has one.
func mergeTimeout(out *time.Duration, value, table, path string) {
	if value == "" {
		return
	}
	d, err := time.ParseDuration(value)
	if err != nil || d <= 0 {
		slog.Warn("ignoring ["+table+`] timeout; write it like "90s" or "15m"`, "file", path, "value", value)
		return
	}
	*out = d
}

// CapPermission returns tier, or ceiling when tier is above it. An unknown tier
// counts as read-only.
func CapPermission(tier, ceiling string) string {
	rank := map[string]int{"read-only": 0, "edit": 1, "full": 2}
	p := rank[normalizePerm(tier)]
	c := rank[normalizePerm(ceiling)]
	if p > c {
		return ceiling
	}
	return tier
}

func normalizePerm(p string) string {
	p = strings.ToLower(strings.TrimSpace(p))
	if p == "" {
		return "edit"
	}
	return p
}

// VerifyCommandFromEnv returns CLI/env override.
func VerifyCommandFromEnv() string {
	if v := os.Getenv("MUXON_VERIFY_CMD"); v != "" {
		return v
	}
	return ""
}
