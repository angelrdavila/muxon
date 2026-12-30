package config

import (
	"bytes"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestVerifyTimeout(t *testing.T) {
	tests := []struct {
		value string
		want  time.Duration
	}{
		{`"90s"`, 90 * time.Second},
		{`"15m"`, 15 * time.Minute},
		{`"soon"`, 0},
		{`"-1s"`, 0},
	}
	for _, tt := range tests {
		t.Setenv("MUXON_HOME", t.TempDir())
		dir := t.TempDir()
		body := "[verify]\ntimeout = " + tt.value + "\ncommand = \"zorp check\"\n"
		if err := os.WriteFile(filepath.Join(dir, "muxon.toml"), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		eff, err := LoadEffective(dir)
		if err != nil {
			t.Fatal(err)
		}
		if eff.VerifyTimeout != tt.want || len(eff.VerifyCommand) == 0 {
			t.Errorf("timeout %s = %v with command %v, want %v and the command", tt.value, eff.VerifyTimeout, eff.VerifyCommand, tt.want)
		}
	}
}

func TestTheRemovedBaselineSettingIsNamed(t *testing.T) {
	var logged bytes.Buffer
	before := slog.Default()
	t.Cleanup(func() { slog.SetDefault(before) })
	slog.SetDefault(slog.New(slog.NewTextHandler(&logged, nil)))
	for _, setting := range []string{"", "baseline = true\n", "baseline = false\n"} {
		t.Setenv("MUXON_HOME", t.TempDir())
		logged.Reset()
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "muxon.toml"), []byte("[verify]\n"+setting+"command = \"zorp check\"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		eff, err := LoadEffective(dir)
		if err != nil || eff.VerifyCommand != "zorp check" {
			t.Errorf("%q: LoadEffective() = %+v, %v, want the command", setting, eff, err)
		}
		if got := strings.Contains(logged.String(), "[verify] baseline has no effect"); got != (setting != "") {
			t.Errorf("%q: logged %q", setting, logged.String())
		}
	}
}

func TestCatalogSetsTheEscalatedModel(t *testing.T) {
	home := t.TempDir()
	t.Setenv("MUXON_HOME", home)
	cat := `{"escalated": "zorp-9", "models": [{"id": "zorp-9", "provider": "deepinfra", "model": "zorp/9"}]}`
	if err := os.WriteFile(filepath.Join(home, "catalog.json"), []byte(cat), 0o600); err != nil {
		t.Fatal(err)
	}
	m, err := LoadMergedManifest()
	if err != nil {
		t.Fatal(err)
	}
	if md, err := m.ResolveRole("escalated"); err != nil || md.Model != "zorp/9" {
		t.Errorf("escalated = %+v, %v, want zorp/9", md, err)
	}
	if md, err := m.ResolveRole("worker"); err != nil || md.Model == "zorp/9" {
		t.Errorf("worker = %+v, %v, want it unchanged", md, err)
	}
}
