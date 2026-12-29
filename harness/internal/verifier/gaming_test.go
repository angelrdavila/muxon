package verifier

import "testing"

func TestProtectedTestPath(t *testing.T) {
	for path, want := range map[string]bool{
		"sum_test.go":                 true,
		"src/FooTest.java":            true,
		"src/test/java/Foo.java":      true,
		"Foo.Tests/Sums.cs":           true,
		"FooTests.swift":              true,
		"app/user_spec.rb":            true,
		"spec/helper.rb":              true,
		"test/foo_test.exs":           true,
		"lib/foo_test.cc":             true,
		"test_sum.py":                 true,
		"conftest.py":                 true,
		"src/sum.test.ts":             true,
		"src/sum.spec.tsx":            true,
		"src/__tests__/sum.js":        true,
		"FooSpec.scala":               true,
		"tests.py":                    true,
		"test-sum.unknown":            true,
		"sum.go":                      false,
		"internal/tools/impl/test.go": false,
		"internal/tools/spec.go":      false,
		"pkg/pod_spec.go":             false,
		"src/latest.ts":               false,
		"src/contest/entry.py":        false,
		"src/Attestation.java":        false,
		"docs/spec.md":                false,
		"src/inspector.rb":            false,
	} {
		if got := ProtectedTestPath(path); got != want {
			t.Errorf("ProtectedTestPath(%s) = %t, want %t", path, got, want)
		}
	}
}

func TestProjectNamesItsOwnTests(t *testing.T) {
	paths := NewTestPaths([]string{"qa/", "*.check", "!src/test_mode.py"})
	for path, want := range map[string]bool{
		"qa/login.txt": true, "a/b.check": true, "src/test_mode.py": false, "src/test_other.py": true, "src/a.py": false,
	} {
		if got := paths.Match(path); got != want {
			t.Errorf("Match(%s) = %t, want %t", path, got, want)
		}
	}
	var none *TestPaths
	if !none.Match("a_test.go") || none.Match("a.go") {
		t.Error("nil TestPaths must use the naming conventions")
	}
}
