package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestProjectCannotExceedMaxPermission(t *testing.T) {
	home := t.TempDir()
	ws := t.TempDir()
	t.Setenv("MUXON_HOME", home)
	if err := os.WriteFile(filepath.Join(home, "config.toml"), []byte(`
[security]
max_permission = "edit"
permission = "edit"
`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ws, "muxon.toml"), []byte(`
[security]
permission = "full"
`), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadEffective(ws)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Permission != "edit" {
		t.Fatalf("got %q", cfg.Permission)
	}
}

func TestProjectCannotLoosenPermission(t *testing.T) {
	tests := []struct {
		name, user, project, permission, ceiling string
	}{
		{"project asks for full", "", "permission = \"full\"", "edit", "full"},
		{"project raises the ceiling", "max_permission = \"edit\"", "max_permission = \"full\"\npermission = \"full\"", "edit", "edit"},
		{"project tightens", "permission = \"full\"", "permission = \"read-only\"", "read-only", "full"},
		{"user chooses full", "permission = \"full\"", "", "full", "full"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			home, ws := t.TempDir(), t.TempDir()
			t.Setenv("MUXON_HOME", home)
			for path, body := range map[string]string{
				filepath.Join(home, "config.toml"): tt.user,
				filepath.Join(ws, "muxon.toml"):    tt.project,
			} {
				if err := os.WriteFile(path, []byte("[security]\n"+body+"\n"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			cfg, err := LoadEffective(ws)
			if err != nil {
				t.Fatal(err)
			}
			if cfg.Permission != tt.permission || cfg.MaxPermission != tt.ceiling {
				t.Errorf("got %s (max %s), want %s (max %s)", cfg.Permission, cfg.MaxPermission, tt.permission, tt.ceiling)
			}
		})
	}
}
