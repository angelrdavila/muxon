package e2e

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/PLACEHOLDER/muxon/harness/internal/provider"
	"github.com/PLACEHOLDER/muxon/harness/internal/testutil"
)

// TestRunStopsProcesses checks that muxon run leaves nothing behind, whether the goal
// ends or muxon is told to end.
func TestRunStopsProcesses(t *testing.T) {
	bin := buildMuxon(t)
	for name, sig := range map[string]os.Signal{"end of the goal": nil, "interrupt": os.Interrupt, "terminate": syscall.SIGTERM, "hang up": syscall.SIGHUP} {
		t.Run(name, func(t *testing.T) {
			if sig != nil && runtime.GOOS == "windows" {
				t.Skip("Windows can't send signals")
			}
			t.Parallel()
			dir, home := t.TempDir(), t.TempDir()
			call := func(tool string, args map[string]any) provider.Response {
				raw, err := json.Marshal(args)
				if err != nil {
					t.Fatal(err)
				}
				return provider.Response{ToolCalls: []provider.ToolCall{{ID: "1", Name: tool, Arguments: raw}}, FinishReason: "tool_calls"}
			}
			address := filepath.Join(home, "address")
			script := []provider.Response{
				call("process", map[string]any{"action": "start", "name": "web", "argv": testutil.Program(t, "child", "serve="+address, "wait")}),
			}
			if sig != nil {
				script = append(script, call("shell", map[string]any{"argv": testutil.Program(t, "wait")}))
			}
			script = append(script, call("finish", map[string]any{"summary": "done"}))
			raw, err := json.Marshal(script)
			if err != nil {
				t.Fatal(err)
			}
			file := filepath.Join(home, "script.json")
			if err := os.WriteFile(file, raw, 0o600); err != nil {
				t.Fatal(err)
			}
			var out strings.Builder
			cmd := exec.Command(bin, "run", "-p", "start it", "--trust", "--yolo", "--directory", dir)
			cmd.Env = append(os.Environ(), "MUXON_HOME="+home, "MUXON_SCRIPTED_PROVIDER_FILE="+file)
			cmd.Stdout, cmd.Stderr = &out, &out
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			url := waitForFile(t, address)
			if !testutil.Answers(url) {
				t.Errorf("%s does not answer while muxon runs", url)
			}
			if sig != nil {
				if err := cmd.Process.Signal(sig); err != nil {
					t.Fatal(err)
				}
			}
			err = cmd.Wait()
			if (err == nil) != (sig == nil) {
				t.Errorf("muxon run ended with %v:\n%s", err, out.String())
			}
			if testutil.Answers(url) {
				t.Errorf("%s still answers after muxon run ended", url)
			}
		})
	}
}

func waitForFile(t *testing.T, path string) string {
	t.Helper()
	for deadline := time.Now().Add(30 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if data, err := os.ReadFile(path); err == nil && len(data) > 0 {
			return string(data)
		}
	}
	t.Fatalf("%s was not written", path)
	return ""
}
