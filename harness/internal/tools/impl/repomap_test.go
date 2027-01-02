package impl

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func TestRepoMapOfALargeProject(t *testing.T) {
	t.Parallel()
	files := map[string]string{}
	for i := range 900 {
		files[fmt.Sprintf("part%d/file%d.zorp", i%9, i)] = fmt.Sprintf("proc firstStep%d(a) {\n}\nproc nextStep%d(a) {\n}\n", i, i)
	}
	env := toolEnv(t, files)
	run := func(args string) string {
		t.Helper()
		result, err := NewRepoMap().Run(t.Context(), env, json.RawMessage(args))
		if err != nil || !result.OK {
			t.Fatalf("repo-map %s: %v, %q", args, err, result.Text)
		}
		return result.Text
	}
	all := run(`{}`)
	for i := range 9 {
		if folder := fmt.Sprintf("part%d/", i); !strings.Contains(all, folder) {
			t.Errorf("the map misses %s", folder)
		}
	}
	if len(all) > repoMapBytes+200 || !strings.Contains(all, "Not everything fits") {
		t.Errorf("map of %d bytes does not say that something is missing", len(all))
	}
	part := run(`{"path":"part3"}`)
	if strings.Contains(part, "part4/") || strings.Count(part, "firstStep") != 100 {
		t.Errorf("map of part3 = %q, want its 100 files and no others", part)
	}
	if none := run(`{"path":"nowhere"}`); !strings.Contains(none, "No text files") {
		t.Errorf("map of a missing folder = %q", none)
	}
}
