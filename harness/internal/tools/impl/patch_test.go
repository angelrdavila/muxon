package impl

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/PLACEHOLDER/muxon/harness/internal/tools"
	"github.com/PLACEHOLDER/muxon/harness/internal/workspace"
)

func TestPatchFormatChangesSpec(t *testing.T) {
	udiff := NewPatchFormat(EditFormatUDiff).Spec()
	search := NewPatchFormat(EditFormatSearchReplace).Spec()
	if !strings.Contains(strings.ToLower(udiff.Description), "unified diff") {
		t.Fatalf("udiff description = %q", udiff.Description)
	}
	if !strings.Contains(string(udiff.Parameters), "udiff") {
		t.Fatalf("udiff parameters = %s", udiff.Parameters)
	}
	if !strings.Contains(strings.ToLower(search.Description), "search/replace") {
		t.Fatalf("search description = %q", search.Description)
	}
	if string(udiff.Parameters) == string(search.Parameters) {
		t.Fatal("edit formats render identical tool parameters")
	}
}

func TestPatchFormatRejectsOtherFormatBeforeWriting(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	ws, err := workspace.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	env := &tools.Env{Workspace: ws, Trusted: true, Session: &tools.SessionState{}}
	args, _ := json.Marshal(map[string]interface{}{
		"path": "a.txt", "format": "search_replace",
		"replacements": []map[string]string{{"search": "a", "replace": "b"}},
	})
	res, err := NewPatchFormat(EditFormatUDiff).Run(context.Background(), env, args)
	if err != nil {
		t.Fatal(err)
	}
	if res.OK || !strings.Contains(res.Text, "disabled") {
		t.Fatalf("result = %+v, want format rejection", res)
	}
}

func TestPatchSearchReplaceStillDefaults(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	ws, err := workspace.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := ws.WriteFile("a.txt", []byte("hello\n")); err != nil {
		t.Fatal(err)
	}
	env := &tools.Env{Workspace: ws, Trusted: true, Session: &tools.SessionState{}}
	args, _ := json.Marshal(map[string]interface{}{
		"path": "a.txt", "replacements": []map[string]string{{"search": "hello", "replace": "bye"}},
	})
	res, err := NewPatch().Run(context.Background(), env, args)
	if err != nil {
		t.Fatal(err)
	}
	if !res.OK {
		t.Fatalf("result = %+v", res)
	}
}
