package tools

import "testing"

func TestPatchRejectedInPlanning(t *testing.T) {
	r := NewRegistry()
	if err := r.Check("patch", PhasePlanning); err == nil {
		t.Fatal("expected error")
	}
	if err := r.Check("patch", PhaseEditing); err != nil {
		t.Fatal(err)
	}
}

func TestToolsAllowedInBothPhases(t *testing.T) {
	for _, phase := range []string{PhasePlanning, PhaseEditing} {
		for _, tool := range []string{"web_search", "fetch", "skill", "preview"} {
			if err := CheckPhase(phase, tool); err != nil {
				t.Errorf("%s rejected in %s: %v", tool, phase, err)
			}
		}
	}
}
