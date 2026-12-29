package config

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/BurntSushi/toml"
)

// EffectiveConfig is merged user + project settings.
type EffectiveConfig struct {
	MaxPermission string
	Permission    string
	VerifyCommand string
	FilterCommand string
	// TestFiles are patterns that add to or, with a leading "!", take away from the
	// files muxon treats as tests.
	TestFiles   []string
	AllowCommit bool
	Baseline    bool
}

// LoadEffective merges config layers for a workspace.
func LoadEffective(workspaceRoot string) (EffectiveConfig, error) {
	out := EffectiveConfig{
		MaxPermission: "full",
		Permission:    "edit",
		Baseline:      true,
	}
	home, err := MuxonHome()
	if err == nil {
		mergeFile(&out, filepath.Join(home, "config.toml"), false)
	}
	mergeFile(&out, filepath.Join(workspaceRoot, "muxon.toml"), true)
	out.Permission = CapPermission(out.Permission, out.MaxPermission)
	return out, nil
}

type fileConfig struct {
	Security struct {
		Permission    string `toml:"permission"`
		MaxPermission string `toml:"max_permission"`
	} `toml:"security"`
	Verify struct {
		Command       string   `toml:"command"`
		FilterCommand string   `toml:"filter_command"`
		TestFiles     []string `toml:"test_files"`
		Baseline      *bool    `toml:"baseline"`
	} `toml:"verify"`
	Git struct {
		AllowCommit bool `toml:"allow_commit"`
	} `toml:"git"`
}

func mergeFile(out *EffectiveConfig, path string, project bool) {
	var fc fileConfig
	if _, err := toml.DecodeFile(path, &fc); err != nil {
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
	out.TestFiles = append(out.TestFiles, fc.Verify.TestFiles...)
	if fc.Git.AllowCommit {
		out.AllowCommit = true
	}
	if fc.Verify.Baseline != nil {
		out.Baseline = *fc.Verify.Baseline
	}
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
