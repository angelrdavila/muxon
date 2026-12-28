package rename

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRenamed(t *testing.T) {
	tests := []struct {
		name string
		got  string
	}{
		{name: "renamed function", got: NewName()},
		{name: "updated call site", got: DisplayName()},
		{name: "updated variable initializer", got: DefaultName},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.got != "new" {
				t.Fatalf("got %q, want %q", tt.got, "new")
			}
		})
	}
}

func TestOldNameRemoved(t *testing.T) {
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(fset, filepath.Join(".", name), nil, 0)
		if err != nil {
			t.Fatalf("parse %s: %v", name, err)
		}
		ast.Inspect(file, func(node ast.Node) bool {
			ident, ok := node.(*ast.Ident)
			if ok && ident.Name == "OldName" {
				t.Errorf("%s still declares or references OldName", name)
			}
			return true
		})
	}
}
