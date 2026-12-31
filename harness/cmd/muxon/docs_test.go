package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/pflag"
)

func TestDocsCommands(t *testing.T) {
	t.Setenv("MUXON_HOME", t.TempDir())
	project := t.TempDir()
	put := func(name, content string) string {
		t.Helper()
		file := filepath.Join(project, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		return file
	}
	plan := put("plan.md", "# Zorp")
	put(".muxon/mockups/zorp/index.html", "<p>zorp")
	run := func(args ...string) (string, error) {
		t.Helper()
		var out bytes.Buffer
		rootCmd.SetOut(&out)
		rootCmd.SetErr(&out)
		rootCmd.SetArgs(append([]string{"--directory", project, "docs"}, args...))
		t.Cleanup(func() { rootCmd.SetArgs(nil) })
		err := rootCmd.Execute()
		for _, cmd := range append(docsCmd.Commands(), docsCmd) {
			cmd.Flags().VisitAll(func(f *pflag.Flag) { _ = f.Value.Set(f.DefValue); f.Changed = false })
		}
		return out.String(), err
	}
	want := func(text string, args ...string) {
		t.Helper()
		if out, err := run(args...); err != nil || !strings.Contains(out, text) {
			t.Errorf("docs %q = %v\n%s\nwant %q", args, err, out, text)
		}
	}
	refused := func(text string, args ...string) {
		t.Helper()
		if _, err := run(args...); err == nil || !strings.Contains(err.Error(), text) {
			t.Errorf("docs %q = %v, want %q", args, err, text)
		}
	}

	want("zorp   Mock-up")
	want("added plan.md", "add", plan)
	refused("only files in the folder", "add", filepath.Join(t.TempDir(), "x.md"))
	want("", "rename", "plan.md", "The quux")
	want("", "move", "the QUUX", "Plans")
	want("Plans/\n  The quux")
	want("Plans/\n  The quux", "quux")
	want("no documents", "nothing")
	want(filepath.Base(project), "--all")
	out, err := run("--json")
	var rows []map[string]any
	if err != nil || json.Unmarshal([]byte(out), &rows) != nil || len(rows) != 2 {
		t.Errorf("docs --json = %v\n%s", err, out)
	}

	want("", "folder", "Plans", "Ideas")
	want("Ideas/\n  The quux")
	want("", "folder", "Ideas", "--remove")
	if out, err := run(); err != nil || strings.Contains(out, "/\n") {
		t.Errorf("after the folder is gone: %v\n%s", err, out)
	}

	file := filepath.Join(t.TempDir(), "quux.docx")
	want("wrote "+file, "export", "The quux", file)
	refused("already there", "export", "The quux", file)
	want("wrote "+file, "export", "The quux", file, "--replace")
	refused(".pdf and .docx", "export", "The quux", file+".zorp")

	refused("--yes", "remove", "zorp")
	want("", "remove", "zorp", "--yes")
	want("", "remove", "The quux")
	want("no documents")
	if _, err := os.Stat(plan); err != nil {
		t.Errorf("the file of a removed document: %v", err)
	}
}
