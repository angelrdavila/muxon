package llamacpp

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/angelrdavila/muxon/harness/internal/testutil"
)

func TestMain(m *testing.M) { testutil.RunWithTempHome(m) }

// testEngine returns an engine with a home of its own, and a stand-in for llama-server.
func testEngine(t *testing.T, how string) *Engine {
	t.Helper()
	t.Setenv("MUXON_HOME", t.TempDir())
	testutil.LlamaServer(t, how)
	checked.Clear()
	e := newEngine("llamacpp")
	e.web.pause = time.Millisecond
	t.Cleanup(e.Stop)
	return e
}

func writeFiles(t *testing.T, dir string, files map[string][]byte) {
	t.Helper()
	for name, content := range files {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, content, 0o600); err != nil {
			t.Fatal(err)
		}
	}
}
