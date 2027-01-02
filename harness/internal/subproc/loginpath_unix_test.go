//go:build unix

package subproc

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/angelrdavila/muxon/harness/internal/testutil"
)

func TestAdoptLoginPath(t *testing.T) {
	tests := []struct {
		name, profile string
		want          string
		err           bool
	}{
		{"longer path", "PATH=/zorp/bin:/usr/bin:/bin; export PATH", "/zorp/bin:/usr/bin:/bin:/only/here", false},
		{"noisy profile", "echo Welcome; echo warning >&2; PATH=/zorp/bin:/usr/bin:/bin; export PATH", "/zorp/bin:/usr/bin:/bin:/only/here", false},
		{"broken profile", "exit 3", "/usr/bin:/bin:/only/here", true},
		{"slow profile", "sleep 30", "/usr/bin:/bin:/only/here", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			shell := filepath.Join(t.TempDir(), "shell")
			script := "#!/bin/sh\n" + tt.profile + "\nwhile [ \"$1\" != -c ]; do shift; done\neval \"$2\"\n"
			testutil.WriteExecutable(t, shell, script)
			t.Setenv("SHELL", shell)
			t.Setenv("PATH", "/usr/bin:/bin:/only/here")
			ctx, cancel := context.WithTimeout(t.Context(), time.Second)
			defer cancel()
			start := time.Now()
			if err := AdoptLoginPath(ctx); (err != nil) != tt.err {
				t.Errorf("AdoptLoginPath() = %v", err)
			}
			if took := time.Since(start); took > 4*time.Second {
				t.Errorf("took %s", took)
			}
			if got := os.Getenv("PATH"); got != tt.want {
				t.Errorf("PATH = %q, want %q", got, tt.want)
			}
		})
	}
}
