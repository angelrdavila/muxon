package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/angelrdavila/muxon/harness/internal/app"
	"github.com/angelrdavila/muxon/harness/internal/config"
	"github.com/angelrdavila/muxon/harness/internal/testutil"
)

func TestLocalModelCommands(t *testing.T) {
	t.Setenv("MUXON_HOME", t.TempDir())
	testutil.LlamaServer(t, testutil.LlamaWorks)
	t.Cleanup(app.StopServers)
	testutil.NewModelHub(t, map[string][]byte{"ada/zorp/zorp-Q1.gguf": testutil.ModelFile(1, nil), "ada/zorp/zorp-Q2.gguf": testutil.ModelFile(2, nil)})
	mine := filepath.Join(t.TempDir(), "mine.gguf")
	if err := os.WriteFile(mine, testutil.ModelFile(1, nil), 0o600); err != nil {
		t.Fatal(err)
	}
	run := func(c *cobra.Command, args ...string) (string, error) {
		var out bytes.Buffer
		c.SetOut(&out)
		c.SetErr(&out)
		c.SetContext(t.Context())
		err := c.RunE(c, args)
		return out.String(), err
	}
	steps := []struct {
		command *cobra.Command
		args    []string
		want    []string
		fails   bool
	}{
		{modelsLocalCmd, nil, []string{"no models yet"}, false},
		{modelsAddCmd, []string{"ada/zorp"}, []string{"has 2 models", "muxon models add http"}, true},
		{modelsAddCmd, []string{"ada/zorp:Q2"}, []string{"Downloading zorp-Q2", "Added zorp-Q2.", "/providers llamacpp", `--model "llamacpp/zorp-Q2"`}, false},
		{modelsAddCmd, []string{mine}, []string{"Added mine."}, false},
		{modelsLocalCmd, nil, []string{"zorp-Q2  (", "downloaded by muxon", mine, "  llamacpp/mine"}, false},
		{modelsRemoveCmd, []string{"llamacpp/mine"}, []string{"Nothing was deleted"}, false},
		{modelsRemoveCmd, []string{"zorp-Q2"}, []string{"Deleted zorp-Q2"}, false},
		{modelsRemoveCmd, []string{"zorp-Q2"}, nil, true},
		{modelsLocalCmd, nil, []string{"no models yet"}, false},
	}
	for _, step := range steps {
		out, err := run(step.command, step.args...)
		if (err != nil) != step.fails {
			t.Errorf("%s %q: %v", step.command.Name(), step.args, err)
		}
		for _, want := range step.want {
			if !strings.Contains(out, want) {
				t.Errorf("%s %q says %q, want %q", step.command.Name(), step.args, out, want)
			}
		}
	}
	if _, err := os.Stat(mine); err != nil {
		t.Errorf("the file of the user is gone: %v", err)
	}
}

func TestRunWithALocalModel(t *testing.T) {
	t.Setenv("MUXON_HOME", t.TempDir())
	testutil.LlamaServer(t, testutil.LlamaWorks)
	t.Cleanup(app.StopServers)
	mine := filepath.Join(t.TempDir(), "mine.gguf")
	if err := os.WriteFile(mine, testutil.ModelFile(1, nil), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := app.AddModels(t.Context(), "llamacpp", mine, func(string) {}); err != nil {
		t.Fatal(err)
	}
	manifest, err := config.LoadMergedManifest()
	if err != nil {
		t.Fatal(err)
	}
	if p, id, err := loadRunProvider(t.Context(), manifest, "llamacpp/mine"); err != nil || p == nil || id == "" {
		t.Errorf("loadRunProvider = %v, %q, %v", p, id, err)
	}
	if _, _, err := loadRunProvider(t.Context(), manifest, "llamacpp/gone"); err == nil {
		t.Error("a model that is not there was found")
	}
}
