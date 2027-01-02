package subproc

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/angelrdavila/muxon/harness/internal/testutil"
)

func TestDenyBashC(t *testing.T) {
	err := validateArgv([]string{"bash", "-c", "echo hi"})
	if err == nil {
		t.Fatal("expected deny")
	}
}

func TestTimeoutKillsGroup(t *testing.T) {
	if os.Getenv("RUN_SUBPROC_TIMEOUT") != "1" {
		t.Skip("set RUN_SUBPROC_TIMEOUT=1 to run")
	}
	if runtime.GOOS == "windows" {
		t.Skip("uses a /bin/sh script")
	}
	script := filepath.Join(t.TempDir(), "slow.sh")
	body := "#!/bin/sh\nsleep 30 &\nwait\n"
	testutil.WriteExecutable(t, script, body)
	start := time.Now()
	_, _, err := RunWithTimeout(t.TempDir(), []string{script}, nil, 200*time.Millisecond)
	if err == nil {
		t.Fatal("expected timeout")
	}
	if time.Since(start) > 2*time.Second {
		t.Fatal("timeout took too long")
	}
}
