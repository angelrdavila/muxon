//go:build unix

package e2e

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"syscall"
	"testing"
	"time"

	"github.com/angelrdavila/muxon/harness/internal/provider"
)

const pidFileKey = "MUXON_TEST_PID_FILE"

// TestQuietServer is the program that muxon keeps running. It prints nothing after the
// start, so it does not notice that muxon is gone.
func TestQuietServer(t *testing.T) {
	file := os.Getenv(pidFileKey)
	if file == "" {
		t.Skip("only runs as a subprocess")
	}
	if err := os.WriteFile(file, []byte(strconv.Itoa(os.Getpid())), 0o600); err != nil {
		t.Fatal(err)
	}
	time.Sleep(time.Minute)
}

func TestRunStopsProcessesWhenItIsAskedToEnd(t *testing.T) {
	bin := buildMuxon(t)
	for _, sig := range []syscall.Signal{syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP} {
		t.Run(sig.String(), func(t *testing.T) {
			t.Parallel()
			home := t.TempDir()
			var script []provider.Response
			for _, args := range []map[string]any{
				{"action": "start", "name": "web", "argv": []string{os.Args[0], "-test.run=^TestQuietServer$"}},
				{"action": "read", "name": "web", "wait_seconds": 30},
			} {
				raw, err := json.Marshal(args)
				if err != nil {
					t.Fatal(err)
				}
				script = append(script, provider.Response{ToolCalls: []provider.ToolCall{{ID: "1", Name: "process", Arguments: raw}}, FinishReason: "tool_calls"})
			}
			raw, err := json.Marshal(script)
			if err != nil {
				t.Fatal(err)
			}
			replay, pidFile := filepath.Join(home, "script.json"), filepath.Join(home, "pid")
			if err := os.WriteFile(replay, raw, 0o600); err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command(bin, "run", "-p", "start it", "--trust", "--yolo", "--directory", t.TempDir())
			cmd.Env = append(os.Environ(), "MUXON_HOME="+home, "MUXON_SCRIPTED_PROVIDER_FILE="+replay, pidFileKey+"="+pidFile)
			var out bytes.Buffer
			cmd.Stdout, cmd.Stderr = &out, &out
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			pid := readPID(t, pidFile)
			t.Cleanup(func() { _ = syscall.Kill(pid, syscall.SIGKILL) })
			if err := cmd.Process.Signal(sig); err != nil {
				t.Fatal(err)
			}
			if err := cmd.Wait(); cmd.ProcessState.ExitCode() != 130 {
				t.Errorf("muxon run ended with %v, want exit code 130:\n%s", err, out.String())
			}
			if err := syscall.Kill(pid, 0); err == nil {
				t.Error("the server still runs")
			}
		})
	}
}

func readPID(t *testing.T, file string) int {
	t.Helper()
	for end := time.Now().Add(30 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		raw, err := os.ReadFile(file)
		if err != nil {
			continue
		}
		if pid, err := strconv.Atoi(string(raw)); err == nil {
			return pid
		}
	}
	t.Fatal("the server did not start")
	return 0
}
