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

	"github.com/angelrdavila/muxon/harness/internal/browser"
	"github.com/angelrdavila/muxon/harness/internal/provider"
	"github.com/angelrdavila/muxon/harness/internal/testutil"
)

// TestRunEndsTheBrowser checks that muxon run leaves no browser behind, whether the goal
// ends, muxon is told to end, or muxon crashes.
func TestRunEndsTheBrowser(t *testing.T) {
	testutil.NeedBrowser(t, browser.Find)
	bin := buildMuxon(t)
	for name, sig := range map[string]os.Signal{
		"end of the goal": nil, "interrupt": os.Interrupt, "terminate": syscall.SIGTERM, "hang up": syscall.SIGHUP, "crash": os.Kill,
	} {
		t.Run(name, func(t *testing.T) {
			if sig != nil && sig != os.Kill && runtime.GOOS == "windows" {
				t.Skip("Windows can't send signals")
			}
			t.Parallel()
			page := testutil.NewLivePage(t, `<p id="p"></p><script>setTimeout(() => { p.textContent = "ready" }, 4000)</script>`)
			dir, home := t.TempDir(), t.TempDir()
			temp, err := os.MkdirTemp("", "muxon-test-")
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.RemoveAll(temp) })
			call := func(tool string, args map[string]any) provider.Response {
				raw, err := json.Marshal(args)
				if err != nil {
					t.Fatal(err)
				}
				return provider.Response{ToolCalls: []provider.ToolCall{{ID: "1", Name: tool, Arguments: raw}}, FinishReason: "tool_calls"}
			}
			script := []provider.Response{
				call("browser", map[string]any{"action": "open", "url": page.URL}),
				call("browser", map[string]any{"action": "wait", "text": "ready"}),
			}
			if sig != nil {
				script = append(script, call("shell", map[string]any{"argv": testutil.Program(t, "wait")}))
			}
			raw, err := json.Marshal(append(script, call("finish", map[string]any{"summary": "done"})))
			if err != nil {
				t.Fatal(err)
			}
			file := filepath.Join(home, "script.json")
			if err := os.WriteFile(file, raw, 0o600); err != nil {
				t.Fatal(err)
			}
			var out strings.Builder
			cmd := exec.Command(bin, "run", "-p", "look at it", "--trust", "--yolo", "--directory", dir)
			cmd.Env = append(os.Environ(), "MUXON_HOME="+home, "MUXON_SCRIPTED_PROVIDER_FILE="+file, "TMPDIR="+temp, "TMP="+temp, "TEMP="+temp)
			cmd.Stdout, cmd.Stderr = &out, &out
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			shown := false
			for deadline := time.Now().Add(30 * time.Second); !shown && time.Now().Before(deadline); {
				shown = page.Shown()
			}
			if !shown {
				t.Error("the page is not shown while muxon runs")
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
			if page.Shown() {
				t.Error("the page is still shown after muxon run ended")
			}
			// Nobody is left to delete the profile after a crash.
			if left, err := os.ReadDir(temp); err != nil || len(left) > 0 && sig != os.Kill {
				t.Errorf("left in the temporary folder: %v, %v", left, err)
			}
		})
	}
}
