package eval

import (
	"context"
	"strings"
	"testing"

	"github.com/angelrdavila/muxon/harness/internal/config"
	"github.com/angelrdavila/muxon/harness/internal/director"
	"github.com/angelrdavila/muxon/harness/internal/provider"
	"github.com/angelrdavila/muxon/harness/internal/provider/scripted"
	"github.com/angelrdavila/muxon/harness/internal/testutil"
)

func TestParseFeatureControlsRejectsUnknown(t *testing.T) {
	t.Parallel()
	if _, err := ParseFeatureControls(map[string]bool{"magic": true}); err == nil {
		t.Fatal("unknown feature accepted")
	}
	controls, err := ParseFeatureControls(map[string]bool{"salvage": false, "compaction": false})
	if err != nil {
		t.Fatal(err)
	}
	if controls.Salvage || controls.Compaction || !controls.LoopDetection {
		t.Fatalf("controls = %+v", controls)
	}
	if !controls.Explicit("salvage") || controls.Explicit("escalation") {
		t.Fatalf("explicit flags = %+v", controls.explicit)
	}
}

func TestValidateArmFeaturesRejectsUnsupportedCombinations(t *testing.T) {
	t.Parallel()
	if err := ValidateArmFeatures(ModelSpec{Overrides: map[string]string{"structured_output": "json_object"}}, "native"); err == nil {
		t.Fatal("structured output accepted for native protocol")
	}
	if err := ValidateArmFeatures(ModelSpec{Features: map[string]bool{"salvage": false}}, "native"); err == nil {
		t.Fatal("salvage toggle accepted for native protocol")
	}
	if err := ValidateArmFeatures(ModelSpec{Overrides: map[string]string{"edit_format": "whole_file"}}, "native"); err == nil {
		t.Fatal("unknown edit format accepted")
	}
	if err := ValidateArmFeatures(ModelSpec{
		Overrides: map[string]string{"structured_output": "json_object", "edit_format": "udiff"},
		Features:  map[string]bool{"salvage": false},
	}, "two_step"); err != nil {
		t.Fatalf("valid two_step arm rejected: %v", err)
	}
}

func TestFeatureTogglesChangeArmIdentity(t *testing.T) {
	t.Parallel()
	a := ModelSpec{ModelID: "m", Features: map[string]bool{"loop_detection": true}}
	b := ModelSpec{ModelID: "m", Features: map[string]bool{"loop_detection": false}}
	if a.effectiveArmID() == b.effectiveArmID() {
		t.Fatal("feature change did not change arm identity")
	}
}

func TestEditFormatOverrideChangesRenderedRequest(t *testing.T) {
	t.Parallel()
	manifest, err := config.LoadEmbeddedManifest()
	if err != nil {
		t.Fatal(err)
	}
	manifest, err = applyOverrides(manifest, "m0-worker", map[string]string{"edit_format": "udiff"})
	if err != nil {
		t.Fatal(err)
	}
	providerStub := scripted.New([]provider.Response{{Text: "plain reply", Usage: provider.Usage{InputTokens: 1, OutputTokens: 1, Complete: true, Present: true}}})
	_, _ = director.Run(context.Background(), director.Config{
		Goal: "do it", Workspace: testutil.CopyFixture(t, "go-failing-test"), Trusted: true,
		Provider: providerStub, Manifest: manifest, VerifyArgv: []string{"go", "test", "."},
		TracePath: t.TempDir() + "/trace.jsonl", WorkerModelOverride: "m0-worker",
	})
	requests := providerStub.Requests()
	if len(requests) == 0 || len(requests[0].Tools) == 0 {
		t.Fatal("no request captured")
	}
	found := false
	for _, tool := range requests[0].Tools {
		if tool.Name == "patch" {
			found = true
			if !strings.Contains(strings.ToLower(tool.Description), "unified diff") {
				t.Fatalf("patch description = %q, want udiff wording", tool.Description)
			}
			if !strings.Contains(string(tool.Parameters), "udiff") {
				t.Fatalf("patch parameters = %s, want udiff enum", tool.Parameters)
			}
		}
	}
	if !found {
		t.Fatal("patch tool missing from rendered request")
	}
}

func TestStructuredOutputOverrideChangesRenderedRequest(t *testing.T) {
	t.Parallel()
	manifest, err := config.LoadEmbeddedManifest()
	if err != nil {
		t.Fatal(err)
	}
	manifest, err = applyOverrides(manifest, "m0-worker", map[string]string{
		"tool_protocol": "two_step", "structured_output": "json_object",
	})
	if err != nil {
		t.Fatal(err)
	}
	providerStub := scripted.New([]provider.Response{
		{Text: `{"tool":"read"}`, Usage: provider.Usage{InputTokens: 1, OutputTokens: 1, Complete: true, Present: true}},
	})
	_, _ = director.Run(context.Background(), director.Config{
		Goal: "do it", Workspace: testutil.CopyFixture(t, "go-failing-test"), Trusted: true,
		Provider: providerStub, Manifest: manifest, VerifyArgv: []string{"go", "test", "."},
		TracePath: t.TempDir() + "/trace.jsonl", WorkerModelOverride: "m0-worker",
	})
	requests := providerStub.Requests()
	if len(requests) == 0 {
		t.Fatal("no request captured")
	}
	if requests[0].ResponseFormat.Kind != provider.FormatJSONObject {
		t.Fatalf("response format = %q, want json_object", requests[0].ResponseFormat.Kind)
	}
}
