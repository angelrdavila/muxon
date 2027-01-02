package ui

import (
	"slices"
	"strings"
	"testing"

	"github.com/angelrdavila/muxon/harness/desktop/internal/recent"
)

func TestCollapseAllAndShowAll(t *testing.T) {
	w := openProjects(t, Options{})
	first, second := trustedFolder(t), trustedFolder(t)
	saveSession(t, first, "1", "One")
	saveSession(t, second, "2", "Two")
	w.addProjects(first, second)
	w.lists("0: One 1: Two")
	if text := w.text(); !strings.Contains(text, "Hide the sessions of every project") {
		t.Errorf("the window shows:\n%s", text)
	}

	w.click("collapse-all")
	w.lists("0: ▸ 1: ▸")
	if collapsed, err := recent.Collapsed(); err != nil || !slices.Contains(collapsed, first) || !slices.Contains(collapsed, second) {
		t.Errorf("collapsed: %v, %v", collapsed, err)
	}
	if text := w.text(); !strings.Contains(text, "Show the sessions of every project") {
		t.Errorf("the window shows:\n%s", text)
	}

	again := open(t, Options{})
	again.lists("0: ▸ 1: ▸")
	again.click("collapse-all")
	again.lists("0: One 1: Two")
	if collapsed, err := recent.Collapsed(); err != nil || len(collapsed) > 0 {
		t.Errorf("still collapsed: %v, %v", collapsed, err)
	}
	if len(w.problems())+len(again.problems()) > 0 {
		t.Errorf("errors: %v %v", w.problems(), again.problems())
	}
}
