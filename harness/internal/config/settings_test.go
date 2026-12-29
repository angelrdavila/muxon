package config

import (
	"os"
	"path/filepath"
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
