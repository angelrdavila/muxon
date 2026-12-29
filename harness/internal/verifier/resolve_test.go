package verifier

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestResolveNodeProject(t *testing.T) {
	const (
		testAndBuild = `{"scripts":{"test":"vitest run","build":"next build"}}`
		buildOnly    = `{"scripts":{"build":"next build"}}`
		placeholder  = `{"scripts":{"test":"echo \"Error: no test specified\" && exit 1","build":"next build"}}`
	)
	tests := []struct {
		name  string
		files map[string]string
		want  string
	}{
		{name: "test script", files: map[string]string{"package.json": testAndBuild}, want: "npm test"},
		{name: "build only", files: map[string]string{"package.json": buildOnly, "pnpm-lock.yaml": ""}, want: "pnpm run build"},
		{name: "npm init placeholder", files: map[string]string{"package.json": placeholder, "yarn.lock": ""}, want: "yarn run build"},
		{name: "other tests beat a build", files: map[string]string{"package.json": buildOnly, "go.mod": "module m\n"}, want: "go test ./..."},
		{name: "no scripts", files: map[string]string{"package.json": `{}`}, want: ""},
		{name: "broken package.json", files: map[string]string{"package.json": `{"scripts":`}, want: "npm test"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			for name, content := range tt.files {
				if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			argv, ok := ResolveCommand(dir)
			if got := strings.Join(argv, " "); got != tt.want || ok != (tt.want != "") {
				t.Fatalf("ResolveCommand() = %q, %v, want %q", got, ok, tt.want)
			}
		})
	}
}

func TestResolveReadsWhatTheProjectSays(t *testing.T) {
	const tests = `{"scripts":{"test":"run-tests"}}`
	cases := []struct {
		name  string
		files map[string]string
		want  string
	}{
		{name: "pinned package manager", files: map[string]string{"package.json": `{"packageManager":"pnpm@9.1.0","scripts":{"test":"x"}}`}, want: "pnpm test"},
		{name: "bun runs the script", files: map[string]string{"package.json": tests, "bun.lock": ""}, want: "bun run test"},
		{name: "pytest configured", files: map[string]string{"pyproject.toml": "[tool.pytest.ini_options]\n"}, want: "pytest -q"},
		{name: "Python without pytest", files: map[string]string{"pyproject.toml": "[project]\nname = \"x\"\n"}, want: ""},
		{name: "make test", files: map[string]string{"Makefile": "test: build\n\tgo test\n"}, want: "make test"},
		{name: "make target that ends in test", files: map[string]string{"Makefile": "latest:\n\techo\n"}, want: ""},
		{name: "make variable", files: map[string]string{"Makefile": "test := a\n"}, want: ""},
		{name: "unknown build file", files: map[string]string{"build.unknown": "test\n"}, want: ""},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			for name, content := range tt.files {
				if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			if argv, _ := ResolveCommand(dir); strings.Join(argv, " ") != tt.want {
				t.Fatalf("ResolveCommand() = %q, want %q", argv, tt.want)
			}
		})
	}
}

func TestSplitCommand(t *testing.T) {
	for in, want := range map[string][]string{
		`go test ./...`:                 {"go", "test", "./..."},
		`  run  "two words" 'a "b"' `:   {"run", "two words", `a "b"`},
		`C:\tools\check.exe --name=""`:  {`C:\tools\check.exe`, "--name="},
		`"C:\Program Files\x.exe" test`: {`C:\Program Files\x.exe`, "test"},
		``:                              nil,
	} {
		if got := SplitCommand(in); !slices.Equal(got, want) {
			t.Errorf("SplitCommand(%q) = %q, want %q", in, got, want)
		}
	}
}
