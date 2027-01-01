package eval

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
)

func TestFilterAreas(t *testing.T) {
	t.Parallel()
	tasks := []PreparedTask{
		{Task: Task{ID: "one", Areas: []Area{AreaEdit}}},
		{Task: Task{ID: "two", Areas: []Area{AreaSearch, AreaPlanning}}},
		{Task: Task{ID: "three"}},
	}
	tests := []struct {
		name    string
		areas   []string
		want    []string
		wantErr string
	}{
		{name: "no areas", want: []string{"one", "two", "three"}},
		{name: "one area", areas: []string{"edit"}, want: []string{"one"}},
		{name: "a task in two areas runs once", areas: []string{"search", "planning"}, want: []string{"two"}},
		{name: "unknown area", areas: []string{"edits"}, wantErr: "use edit, search, planning, verify"},
		{name: "area without tasks", areas: []string{"verify"}, wantErr: "no selected task is tagged verify"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			kept, err := FilterAreas(tasks, tt.areas)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("error = %v, want %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, task := range kept {
				got = append(got, task.Task.ID)
			}
			if diff := cmp.Diff(tt.want, got); diff != "" {
				t.Fatalf("tasks (-want +got):\n%s", diff)
			}
		})
	}
}

func TestEveryBasketTaskHasAnArea(t *testing.T) {
	t.Parallel()
	tasks, err := LoadTasks(filepath.Join("..", "..", "..", "evals", "tasks", "*.json"))
	if err != nil {
		t.Fatal(err)
	}
	tagged := map[Area]bool{}
	for _, task := range tasks {
		if len(task.Task.Areas) == 0 {
			t.Errorf("task %s has no areas", task.Task.ID)
		}
		for _, area := range task.Task.Areas {
			tagged[area] = true
		}
	}
	for _, area := range Areas() {
		if !tagged[area] {
			t.Errorf("no task tests %s", area)
		}
	}
}

func TestAreasDoNotChangeTheTaskHash(t *testing.T) {
	t.Parallel()
	task := Task{ID: "one", Prompt: "Fix it"}
	want := TaskContentHash(task)
	task.Areas = []Area{AreaEdit}
	if got := TaskContentHash(task); got != want {
		t.Fatalf("hash = %s, want %s", got, want)
	}
}
