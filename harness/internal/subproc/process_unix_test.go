//go:build unix

package subproc

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func script(t *testing.T, body string) []string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "run.sh")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body), 0o755); err != nil { //nolint:gosec // G306: it is run
		t.Fatal(err)
	}
	return []string{path}
}

func waitOutput(t *testing.T, out *Tail, want string) string {
	t.Helper()
	for end := time.Now().Add(20 * time.Second); !strings.Contains(out.String(), want); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("output = %q, want %q", out, want)
		}
	}
	return out.String()
}

func TestStopAsksFirst(t *testing.T) {
	out := NewTail(1000)
	p, err := Start(script(t, "trap 'echo bye; exit 0' TERM\necho up\nwhile :; do sleep 0.05; done\n"), Options{Output: out})
	if err != nil {
		t.Fatal(err)
	}
	waitOutput(t, out, "up")
	p.Stop()
	if code, exited := p.Exited(); code != 0 || !exited || !strings.Contains(out.String(), "bye") {
		t.Errorf("Exited() = %d, %t with %q, want the program to clean up", code, exited, out)
	}
}

func TestStopEndsAProgramThatRefuses(t *testing.T) {
	out := NewTail(1000)
	p, err := Start(script(t, "trap '' TERM\necho up\nwhile :; do sleep 0.05; done\n"), Options{Output: out})
	if err != nil {
		t.Fatal(err)
	}
	waitOutput(t, out, "up")
	p.Stop()
	if _, exited := p.Exited(); !exited {
		t.Error("the program still runs")
	}
}

func TestProgramsLeftBehindEnd(t *testing.T) {
	out := NewTail(1000)
	p, err := Start(script(t, "sleep 60 &\necho pid $! .\n"), Options{Output: out})
	if err != nil {
		t.Fatal(err)
	}
	fields := strings.Fields(waitOutput(t, out, "."))
	pid, err := strconv.Atoi(fields[1])
	if err != nil {
		t.Fatal(err)
	}
	<-p.Done()
	for end := time.Now().Add(10 * time.Second); syscall.Kill(pid, 0) == nil; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the program that was left behind still runs")
		}
	}
}
