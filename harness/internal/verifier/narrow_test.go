package verifier

import (
	"slices"
	"strings"
	"testing"
)

func TestAffectedArgv(t *testing.T) {
	t.Parallel()
	change := ChangeSet{Base: "abc", Files: []string{"-x.zz", "a b.zz"}}
	for _, tt := range []struct {
		command string
		change  ChangeSet
		want    []string
	}{
		{"zorp --since={base}", change, []string{"zorp", "--since=abc"}},
		{"zorp {files} end", change, []string{"zorp", "./-x.zz", "a b.zz", "end"}},
		{"zorp --file={files}", change, []string{"zorp", "--file=./-x.zz", "--file=a b.zz"}},
		{"zorp", ChangeSet{}, []string{"zorp"}},
		{"zorp {base}", ChangeSet{Files: change.Files}, nil},
		{"zorp {files}", ChangeSet{}, nil},
		{"zorp {files}", ChangeSet{Files: change.Files, Deleted: true}, nil},
		{"zorp {files}", ChangeSet{Files: change.Files, Incomplete: true}, nil},
		{"zorp {files}", ChangeSet{Files: []string{strings.Repeat("a", 200_000)}}, nil},
	} {
		got, err := AffectedArgv(tt.command, tt.change)
		if !slices.Equal(got, tt.want) || (err == nil) != (tt.want != nil) {
			t.Errorf("AffectedArgv(%q) = %q, %v, want %q", tt.command, got, err, tt.want)
		}
	}
}

func TestNames(t *testing.T) {
	t.Parallel()
	const file, content = "pkg/blip_test.zz", "check FlorpWorks\n"
	for pick, want := range map[string]bool{
		"pkg/blip_test.zz::one": true, `pkg\blip_test.zz`: true, "pkg": true, "./pkg/...": true, "./...": true,
		"FlorpWorks": true, "^FlorpWorks$": true, "Florp": false, "pkg/other_test.zz": false, "other": false, "pk": false,
	} {
		if got := Names([]string{pick}, file, []byte(content)); got != want {
			t.Errorf("Names(%q) = %t, want %t", pick, got, want)
		}
	}
}
