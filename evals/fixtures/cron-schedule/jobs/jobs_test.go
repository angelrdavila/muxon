package jobs

import (
	"slices"
	"strings"
	"testing"
	"time"
)

func TestDue(t *testing.T) {
	start := time.Date(2026, 3, 6, 8, 0, 0, 0, time.UTC) // a Friday
	table, err := NewTable("# reports\nreport: 0 9 * * mon-fri\nsync: */10 * * * *\n", start)
	if err != nil {
		t.Fatal(err)
	}
	for _, step := range []struct {
		after time.Duration
		want  []string
	}{
		{9 * time.Minute, nil},
		{25 * time.Minute, []string{"sync"}},
		{time.Hour, []string{"report", "sync"}},
		{26 * time.Hour, []string{"sync"}},
	} {
		if got := table.Due(start.Add(step.after)); !slices.Equal(got, step.want) {
			t.Errorf("due after %s = %v, want %v", step.after, got, step.want)
		}
	}
}

func TestNewTableNamesTheLine(t *testing.T) {
	_, err := NewTable("ok: 0 0 * * *\nbad: 0 99 * * *\n", time.Time{})
	if err == nil || !strings.Contains(err.Error(), "line 2") {
		t.Fatalf("error = %v", err)
	}
}
