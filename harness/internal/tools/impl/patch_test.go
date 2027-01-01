package impl

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/angelrdavila/muxon/harness/internal/tools"
	"github.com/angelrdavila/muxon/harness/internal/workspace"
)

func TestPatchFormatChangesSpec(t *testing.T) {
	t.Parallel()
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

func TestPatchSpecNamesReplacementKeys(t *testing.T) {
	t.Parallel()
	for _, format := range []string{EditFormatAny, EditFormatSearchReplace} {
		var schema struct {
			Properties struct {
				Replacements struct {
					Items struct {
						Properties map[string]any `json:"properties"`
						Required   []string       `json:"required"`
					} `json:"items"`
				} `json:"replacements"`
			} `json:"properties"`
		}
		if err := json.Unmarshal(NewPatchFormat(format).Spec().Parameters, &schema); err != nil {
			t.Fatalf("format %q: %v", format, err)
		}
		items := schema.Properties.Replacements.Items
		if items.Properties["search"] == nil || items.Properties["replace"] == nil || len(items.Required) != 2 {
			t.Errorf("format %q: replacement items = %+v, want required search and replace", format, items)
		}
	}
}

func TestPatchNamesKeysWhenSearchIsMissing(t *testing.T) {
	t.Parallel()
	env := toolEnv(t, map[string]string{"a.txt": "hello\n"})
	res := runTool(t, NewPatch(), env, `{"path":"a.txt","replacements":[{"old_string":"hello","new_string":"bye"}]}`)
	if res.OK || !strings.Contains(res.Text, `"search"`) || !strings.Contains(res.Text, `"replace"`) {
		t.Fatalf("result = %+v, want a rejection naming both keys", res)
	}
}
