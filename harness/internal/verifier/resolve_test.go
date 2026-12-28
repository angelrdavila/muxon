package verifier

import (
	"os"
	"path/filepath"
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

func TestVerifyFailureKeepsOutputWithoutParsedTests(t *testing.T) {
	output := "Error: build failed\n./src/page.tsx:41:41\nParameter 't' implicitly has an 'any' type."
	got := FormatVerifyFailure(Result{Excerpt: output}, ParseGoTest(output))
	if !strings.Contains(got, "./src/page.tsx:41:41") {
		t.Fatalf("FormatVerifyFailure() = %q, want the file and line", got)
	}
}
