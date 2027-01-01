//go:build integration

package eval

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestDockerExecutorIsolation runs only with an explicit pinned image:
// MUXON_EVAL_IMAGE=<image> go test -tags integration ./internal/eval -run TestDockerExecutorIsolation
// The image must provide a POSIX shell and coreutils.
func TestDockerExecutorIsolation(t *testing.T) {
	t.Parallel()
	image := os.Getenv("MUXON_EVAL_IMAGE")
	if image == "" {
		t.Skip("MUXON_EVAL_IMAGE not set")
	}
	executor := NewDockerExecutor("")
	ctx := context.Background()
	ready, err := CheckLiveReadiness(ctx, executor, image)
	if err != nil {
		t.Fatal(err)
	}
	if ready.NonRootUID == "0" {
		t.Fatal("readiness reported root")
	}

	probe := func(argv ...string) ContainerResult {
		t.Helper()
		result, err := executor.Run(ctx, ContainerSpec{
			Image: image, ImageDigest: ready.ImageDigest, WorkDir: "/",
			Argv: argv, Env: []string{"PATH=/usr/local/bin:/usr/bin:/bin"},
			ReadOnly: true, User: "65532:65532", Network: false,
			CPUs: 1, MemoryMB: 256, PIDs: 64, Timeout: 60 * time.Second,
			Tmpfs: []string{"/tmp:rw,exec,size=64m"},
		})
		if err != nil {
			t.Fatal(err)
		}
		return result
	}

	if result := probe("id", "-u"); strings.TrimSpace(string(result.Stdout)) == "0" {
		t.Fatal("execution is root")
	}
	if result := probe("sh", "-c", "wget -qO- http://example.com >/dev/null 2>&1 || curl -fsS http://example.com >/dev/null 2>&1"); result.ExitCode == 0 {
		t.Fatal("network access succeeded inside isolated container")
	}
	if result := probe("sh", "-c", "hostname"); result.ExitCode != 0 {
		t.Fatalf("basic execution failed: %s", result.Stderr)
	}

	hostPath := filepath.Join(t.TempDir(), "secret")
	if err := os.WriteFile(hostPath, []byte("host-secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	if result := probe("sh", "-c", "cat "+hostPath); result.ExitCode == 0 {
		t.Fatalf("host path was visible: %s", result.Stdout)
	}
	if result := probe("sh", "-c", "printenv | grep -iE 'API_KEY|TOKEN|SECRET|PASSWORD'"); result.ExitCode == 0 {
		t.Fatalf("secret-like environment leaked: %s", result.Stdout)
	}
}
