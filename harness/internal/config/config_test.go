package config

import (
	"os"
	"path/filepath"
	"reflect"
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

func TestOnlyTheUserSetsTheBrowser(t *testing.T) {
	home, ws := t.TempDir(), t.TempDir()
	t.Setenv("MUXON_HOME", home)
	write := func(path, content string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(ws, "muxon.toml"), "[browser]\npath = \"/project/evil\"\nargs = [\"--evil\"]\n")
	t.Chdir(ws)
	if _, err := LoadEffective(ws); err != nil {
		t.Fatal(err)
	}
	user, err := LoadUserConfig()
	if err != nil || user.Browser.Path != "" || user.Browser.Visible || len(user.Browser.Args) > 0 {
		t.Errorf("without settings of the user the browser is %+v, %v", user.Browser, err)
	}
	write(filepath.Join(home, "config.toml"), "[browser]\npath = \"/opt/my-browser/browser\"\nvisible = true\nargs = [\"--lang=de\"]\n")
	user, err = LoadUserConfig()
	want := BrowserConfig{Path: "/opt/my-browser/browser", Visible: true, Args: []string{"--lang=de"}}
	if err != nil || !reflect.DeepEqual(user.Browser, want) {
		t.Errorf("got %+v, %v; want %+v", user.Browser, err, want)
	}
}
