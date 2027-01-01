package eval

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestValidateTask(t *testing.T) {
	t.Parallel()
	requireGit(t)
	const wrong = "solutions/value.wrong.patch"
	strict := []string{"git", "grep", "-q", "fixed", "--", "value.txt"}
	tests := []struct {
		name    string
		check   []string
		verify  []string
		control ControlExpectation
		patches map[string]string
		wantErr string
	}{
		{name: "strict grader", check: strict},
		{name: "grader accepts the untouched fixture", check: []string{"git", "--version"}, wantErr: "base control"},
		{name: "grader accepts a wrong answer", check: []string{"git", "grep", "-q", "-v", "broken", "--", "value.txt"}, wantErr: "wrong-answer control"},
		{name: "reference does not solve the task", check: strict, patches: map[string]string{"solutions/value.patch": valuePatch("other")}, wantErr: "reference control"},
		{name: "wrong solution is missing", check: strict, patches: map[string]string{wrong: ""}, wantErr: "value.wrong.patch"},
		{name: "wrong solution does not apply", check: strict, patches: map[string]string{wrong: "not a patch\n"}, wantErr: "apply value.wrong.patch"},
		{name: "strict verify command", check: strict, verify: strict},
		{name: "verify command accepts the untouched fixture", check: strict, verify: []string{"git", "--version"}, wantErr: "verify_cmd on the untouched fixture"},
		{name: "verify command rejects the reference", check: strict, verify: []string{"git", "grep", "-q", "other", "--", "value.txt"}, wantErr: "verify_cmd on the reference"},
		{name: "unknown expectation", check: strict, control: ControlExpectation{Base: "maybe"}, wantErr: "unknown expectation"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			files := map[string]string{
				"fixtures/value/value.txt": "broken\n",
				"solutions/value.patch":    valuePatch("fixed"),
				wrong:                      valuePatch("wrong"),
			}
			for name, body := range tt.patches {
				files[name] = body
			}
			for name, body := range files {
				if body != "" {
					writeCandidateTestFile(t, root, name, body)
				}
			}
			taskDir := filepath.Join(root, "tasks")
			if err := os.MkdirAll(taskDir, 0o750); err != nil {
				t.Fatal(err)
			}
			task := PreparedTask{TaskDir: taskDir, Task: Task{
				ID: "value-001", Prompt: "fix the value", Fixture: "value",
				VerifyCmd: tt.verify, Check: Check{Cmd: tt.check}, Control: tt.control, Solution: "../solutions/value.patch",
			}}
			err := ValidateTask(context.Background(), task, ValidationOptions{Repeat: 1})
			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("ValidateTask() error = %v, want nil", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("ValidateTask() error = %v, want %q", err, tt.wantErr)
			}
		})
	}
}

func TestValidateTaskRequiresCheckAndContainedSolution(t *testing.T) {
	t.Parallel()
	task := PreparedTask{TaskDir: t.TempDir(), Task: Task{ID: "t"}}
	if err := ValidateTask(context.Background(), task, ValidationOptions{}); err == nil || !strings.Contains(err.Error(), "independent check") {
		t.Fatalf("ValidateTask(no check) error = %v", err)
	}
	task.Task.Check.Cmd = []string{"git", "--version"}
	if err := ValidateTask(context.Background(), task, ValidationOptions{}); err == nil || !strings.Contains(err.Error(), "reference solution") {
		t.Fatalf("ValidateTask(no solution) error = %v", err)
	}
	task.Task.Solution = "../../outside.patch"
	if err := ValidateTask(context.Background(), task, ValidationOptions{}); err == nil || !strings.Contains(err.Error(), "escapes eval root") {
		t.Fatalf("ValidateTask(escaping solution) error = %v", err)
	}
}

func valuePatch(value string) string {
	return "diff --git a/value.txt b/value.txt\n--- a/value.txt\n+++ b/value.txt\n@@ -1 +1 @@\n-broken\n+" + value + "\n"
}
