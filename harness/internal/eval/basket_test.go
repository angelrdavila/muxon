package eval

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestLatestRunID(t *testing.T) {
	t.Parallel()
	start := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	type savedRun struct {
		id      string
		started time.Time
		raw     string
		changed time.Time
	}
	tests := []struct {
		name string
		runs []savedRun
		want string
	}{
		{
			name: "two runs in one second",
			runs: []savedRun{
				{id: "20260102T030405Z-ffffff", started: start.Add(time.Millisecond)},
				{id: "20260102T030405Z-000000", started: start.Add(2 * time.Millisecond)},
			},
			want: "20260102T030405Z-000000",
		},
		{
			name: "chosen names",
			runs: []savedRun{
				{id: "zebra", started: start},
				{id: "20260102T030505Z-000000", started: start.Add(time.Minute)},
				{id: "run-1767323000", started: start.Add(-time.Hour)},
			},
			want: "20260102T030505Z-000000",
		},
		{
			name: "same start",
			runs: []savedRun{{id: "b", started: start}, {id: "a", started: start}},
			want: "b",
		},
		{
			name: "newer run without a header",
			runs: []savedRun{{id: "b", started: start}, {id: "a", changed: start.Add(time.Hour)}},
			want: "a",
		},
		{
			name: "older run without a header",
			runs: []savedRun{{id: "a", started: start}, {id: "b", changed: start.Add(-time.Hour)}},
			want: "a",
		},
		{
			name: "newer run with a broken header",
			runs: []savedRun{{id: "b", started: start}, {id: "a", raw: "{", changed: start.Add(time.Hour)}},
			want: "a",
		},
		{
			name: "older run without a start time",
			runs: []savedRun{{id: "a", started: start}, {id: "b", raw: "{}", changed: start.Add(-time.Hour)}},
			want: "a",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := t.TempDir()
			for _, run := range tt.runs {
				dir := filepath.Join(root, "runs", run.id)
				if err := os.MkdirAll(dir, 0o750); err != nil {
					t.Fatal(err)
				}
				header := filepath.Join(dir, "run.json")
				if run.raw != "" {
					if err := os.WriteFile(header, []byte(run.raw), 0o600); err != nil {
						t.Fatal(err)
					}
				}
				if !run.started.IsZero() {
					if err := WriteRunHeader(header, RunHeader{RunID: run.id, StartedAt: run.started}); err != nil {
						t.Fatal(err)
					}
				}
				if !run.changed.IsZero() {
					if err := os.Chtimes(dir, run.changed, run.changed); err != nil {
						t.Fatal(err)
					}
				}
			}
			got, err := LatestRunID(root)
			if err != nil || got != tt.want {
				t.Fatalf("LatestRunID = %q, %v, want %q", got, err, tt.want)
			}
		})
	}
}

func TestLatestRunIDWithoutRuns(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "runs"), 0o750); err != nil {
		t.Fatal(err)
	}
	if id, err := LatestRunID(root); err == nil {
		t.Fatalf("LatestRunID = %q, want an error", id)
	}
}
