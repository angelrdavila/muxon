package testutil

import (
	"os/exec"
	"strings"
	"testing"
)

// Script writes a shell script that can be run as a program, for systems that have /bin/sh.
// Another program writes it, because Linux refuses to run a file that is open for writing, and
// a program that a parallel test starts at that moment would keep it open.
func Script(t *testing.T, path, body string) {
	t.Helper()
	cmd := exec.Command("/bin/sh", "-c", `cat > "$1" && chmod 700 "$1"`, "sh", path)
	cmd.Stdin = strings.NewReader("#!/bin/sh\n" + body)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("write a script: %v\n%s", err, out)
	}
}
