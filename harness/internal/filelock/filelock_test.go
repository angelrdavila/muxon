package filelock

import (
	"bufio"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

const holdKey = "MUXON_TEST_HOLD_LOCK"

// TestHoldingProgram is the program that [TestAKilledProgramLeavesNoLock] kills.
func TestHoldingProgram(t *testing.T) {
	name := os.Getenv(holdKey)
	if name == "" {
		t.Skip("only runs as a subprocess")
	}
	if err := Try(open(t, name)); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stdout.WriteString("held\n"); err != nil {
		t.Fatal(err)
	}
	select {}
}

func open(t *testing.T, name string) *os.File {
	t.Helper()
	file, err := os.OpenFile(name, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = file.Close() })
	return file
}

func TestTry(t *testing.T) {
	t.Parallel()
	name := filepath.Join(t.TempDir(), "lock")
	first, second := open(t, name), open(t, name)
	if _, err := first.WriteString("who"); err != nil {
		t.Fatal(err)
	}
	if err := Try(first); err != nil {
		t.Fatal(err)
	}
	if err := Try(second); !errors.Is(err, ErrHeld) {
		t.Errorf("the second lock: %v, want %v", err, ErrHeld)
	}
	if content, err := io.ReadAll(second); err != nil || string(content) != "who" {
		t.Errorf("the locked file has %q, %v", content, err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	if err := Lock(ctx, second); !errors.Is(err, ErrHeld) || !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("Lock() = %v", err)
	}
	time.AfterFunc(20*time.Millisecond, func() { _ = first.Close() })
	if err := Lock(t.Context(), second); err != nil {
		t.Errorf("after the first is closed: %v", err)
	}
}

func TestAKilledProgramLeavesNoLock(t *testing.T) {
	t.Parallel()
	name := filepath.Join(t.TempDir(), "lock")
	cmd := exec.Command(os.Args[0], "-test.run=^TestHoldingProgram$")
	cmd.Env = append(os.Environ(), holdKey+"="+name)
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	if line, err := bufio.NewReader(out).ReadString('\n'); line != "held\n" {
		t.Fatalf("the program said %q, %v", line, err)
	}
	file := open(t, name)
	if err := Try(file); !errors.Is(err, ErrHeld) {
		t.Errorf("while the program runs: %v, want %v", err, ErrHeld)
	}
	if err := cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	_ = cmd.Wait()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	if err := Lock(ctx, file); err != nil {
		t.Errorf("after the program was killed: %v", err)
	}
}
