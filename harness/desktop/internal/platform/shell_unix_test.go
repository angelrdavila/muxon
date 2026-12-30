//go:build unix

package platform

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

func init() {
	roles["service"] = func() {
		service := exec.Command(self())
		service.Env = append(os.Environ(), role+"=endless")
		service.Stdout = os.Stdout
		service.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
		if err := service.Start(); err != nil {
			fmt.Println(err)
			return
		}
		fmt.Printf("[pid %d]\n", service.Process.Pid)
		os.Exit(5)
	}
}

var hangUps = []os.Signal{syscall.SIGHUP, syscall.SIGTERM, syscall.SIGINT}

func consoleSize() (columns, rows int, err error) {
	size, err := unix.IoctlGetWinsize(int(os.Stdout.Fd()), unix.TIOCGWINSZ)
	if err != nil {
		return 0, 0, err
	}
	return int(size.Col), int(size.Row), nil
}

// alive reports whether a process runs. One that ended counts as gone.
func alive(pid int) bool {
	all, err := processes()
	if err != nil {
		return true
	}
	for _, p := range all {
		if p.pid == pid {
			return true
		}
	}
	return false
}

func TestSignalAsExitCode(t *testing.T) {
	s := start(t, ShellOptions{Program: "/bin/sh"})
	s.send("kill -KILL $$\r")
	if code := s.Wait(); code != 128+int(syscall.SIGKILL) {
		t.Errorf("exit code %d, want 137", code)
	}
}

// A job in the background has a process group of its own, and nohup makes it ignore that
// the terminal closes.
func TestCloseEndsJobsInTheBackground(t *testing.T) {
	s := start(t, ShellOptions{Program: "/bin/sh"})
	s.send("set -m; nohup sleep 71 >/dev/null 2>&1 & (sleep 72 &) ; sleep 73 | cat & echo go-$((1+1))\r")
	s.expect("go-2")
	mine := func() (names []string) {
		all, err := processes()
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range all {
			if p.session == s.term.all.shell {
				names = append(names, p.name)
			}
		}
		return names
	}
	for end := time.Now().Add(10 * time.Second); strings.Count(strings.Join(mine(), " "), "sleep") != 3; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("running before: %v", mine())
		}
	}
	if err := s.Close(); err != nil {
		t.Error(err)
	}
	if after := mine(); len(after) > 0 {
		t.Errorf("running after: %v", after)
	}
}

// A program that detached itself can write to the terminal for longer than the shell runs.
// That must not keep the end of the shell from the user.
func TestAServiceThatWritesForever(t *testing.T) {
	s := play(t, "service")
	pid := s.number()
	if code := s.Wait(); code != 5 {
		t.Errorf("exit code %d, want 5", code)
	}
	select {
	case <-s.done:
	case <-time.After(20 * time.Second):
		t.Error("the output does not end")
	}
	for end := time.Now().Add(10 * time.Second); alive(pid); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the service does not notice that nobody reads its output")
		}
	}
}

func TestShellFromTheEnvironment(t *testing.T) {
	for want, env := range map[string][]string{
		"/opt/zorp/bin/zorpsh": {"SHELL=/bin/sh", "SHELL=/opt/zorp/bin/zorpsh"},
		"/bin/sh":              {"SHELL="},
	} {
		if got := userShell(env); got != want {
			t.Errorf("userShell(%q) = %q, want %q", env, got, want)
		}
	}
}
