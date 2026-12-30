package platform

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// role is the variable that makes the test program play a program in a terminal.
const role = "MUXON_TEST_ROLE"

func TestMain(m *testing.M) {
	if play, ok := roles[os.Getenv(role)]; ok {
		play()
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// roles are programs that behave the same on every system.
var roles = map[string]func(){
	"talk": func() {
		fmt.Println("ready")
		lines := bufio.NewScanner(os.Stdin)
		for lines.Scan() {
			switch word, rest, _ := strings.Cut(strings.TrimSpace(lines.Text()), " "); word {
			case "size":
				columns, rows, err := consoleSize()
				fmt.Printf("[%dx%d %v]\n", columns, rows, err)
			case "show":
				fmt.Printf("[%s=%s]\n", rest, os.Getenv(rest))
			case "folder":
				dir, err := os.Getwd()
				fmt.Printf("[%s %v]\n", filepath.Base(dir), err)
			case "exit":
				code, _ := strconv.Atoi(rest)
				os.Exit(code)
			}
		}
	},
	"stubborn": func() {
		signal.Ignore(hangUps...)
		fmt.Printf("[pid %d]\n", os.Getpid())
		time.Sleep(time.Minute)
	},
	"parent": func() {
		child := exec.Command(self())
		child.Env = append(os.Environ(), role+"=stubborn")
		child.Stdout = os.Stdout
		if err := child.Start(); err != nil {
			fmt.Println(err)
		}
		_, _ = bufio.NewReader(os.Stdin).ReadString('\n')
		os.Exit(7)
	},
	"endless": func() {
		out := bufio.NewWriter(os.Stdout)
		for i := 0; ; i++ {
			if _, err := fmt.Fprintf(out, "line %d\n", i); err != nil {
				os.Exit(1)
			}
		}
	},
	"last words": func() {
		fmt.Print(strings.Repeat("x", 900) + "the end")
	},
	"silent": func() {
		fmt.Println("ready")
		time.Sleep(time.Minute)
	},
}

// self is the test program. A login shell does not find it in its first argument.
func self() string {
	path, err := os.Executable()
	if err != nil {
		panic(err)
	}
	return path
}

// watched is a shell of which a goroutine reads the output.
type watched struct {
	*Shell
	t    *testing.T
	done chan struct{}
	mu   sync.Mutex
	out  []byte
}

func start(t *testing.T, opt ShellOptions) *watched {
	t.Helper()
	if opt.Dir == "" {
		opt.Dir = t.TempDir()
	}
	if opt.Columns == 0 {
		opt.Columns, opt.Rows = 200, 24
	}
	home := t.TempDir()
	opt.Env = append([]string{"HOME=" + home, "ZDOTDIR=" + home, "HISTFILE="}, opt.Env...)
	shell, err := StartShell(opt)
	if err != nil {
		t.Fatal(err)
	}
	s := &watched{Shell: shell, t: t, done: make(chan struct{})}
	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Errorf("close: %v", err)
		}
		<-s.done
	})
	go func() {
		defer close(s.done)
		p := make([]byte, 4096)
		for {
			n, err := s.Read(p)
			s.mu.Lock()
			s.out = append(s.out, p[:n]...)
			s.mu.Unlock()
			if err != nil {
				return
			}
		}
	}()
	return s
}

func play(t *testing.T, name string) *watched {
	t.Helper()
	return start(t, ShellOptions{Program: self(), Env: []string{role + "=" + name}})
}

func (s *watched) text() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return string(s.out)
}

func (s *watched) expect(want string) {
	s.t.Helper()
	s.expectAfter("", want)
}

// expectAfter waits until want comes after the first before.
func (s *watched) expectAfter(before, want string) {
	s.t.Helper()
	shown := func() bool {
		_, rest, _ := strings.Cut(s.text(), before)
		return strings.Contains(rest, want)
	}
	for end := time.Now().Add(30 * time.Second); !shown(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			s.t.Fatalf("no %q in the output:\n%q", want, s.text())
		}
	}
}

func (s *watched) send(text string) {
	s.t.Helper()
	if err := s.Send(text); err != nil {
		s.t.Fatal(err)
	}
}

// pid is the number of the process that a role printed. It must run.
func (s *watched) pid() int {
	s.t.Helper()
	pid := s.number()
	if !alive(pid) {
		s.t.Fatalf("process %d does not run", pid)
	}
	return pid
}

func (s *watched) number() int {
	s.t.Helper()
	s.expectAfter("[pid ", "]")
	_, rest, _ := strings.Cut(s.text(), "[pid ")
	number, _, _ := strings.Cut(rest, "]")
	pid, err := strconv.Atoi(number)
	if err != nil {
		s.t.Fatalf("no process number in %q", s.text())
	}
	return pid
}

func TestTheShellOfTheUser(t *testing.T) {
	for _, set := range []string{"as set in the system", ""} {
		t.Run("SHELL "+set, func(t *testing.T) {
			if set == "" {
				keep := inherited
				t.Cleanup(func() { inherited = keep })
				inherited = slices.DeleteFunc(slices.Clone(inherited), func(entry string) bool { return strings.HasPrefix(entry, "SHELL=") })
			}
			s := start(t, ShellOptions{})
			s.send("echo zorp-$((40+2))\r")
			s.expect("zorp-42")
			s.send("exit 3\r")
			if code := s.Wait(); code != 3 {
				t.Errorf("%s ended with %d, want 3; output:\n%s", s.Name(), code, s.text())
			}
			if s.Name() == "" || strings.ContainsAny(s.Name(), `/\`) {
				t.Errorf("the name of the shell is %q", s.Name())
			}
		})
	}
}

func TestInputAndOutput(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "füße zorp")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	s := start(t, ShellOptions{Program: self(), Dir: dir, Columns: 91, Rows: 33, Env: []string{role + "=talk", "QUUX=17"}})
	s.expect("ready")
	s.send("size\r")
	s.expect("[91x33 <nil>]")
	if err := s.Resize(120, 40); err != nil {
		t.Fatal(err)
	}
	s.send("size\r")
	s.expect("[120x40 <nil>]")
	s.send("folder\r")
	s.expect("[füße zorp <nil>]")
	s.send("show QUUX\r")
	s.expect("[QUUX=17]")
	s.send("exit 42\r")
	if code := s.Wait(); code != 42 {
		t.Errorf("exit code %d, want 42", code)
	}
	<-s.done
	if err := s.Send("after the end"); err != nil {
		t.Errorf("text after the end: %v", err)
	}
}

func TestEnvironment(t *testing.T) {
	keep := inherited
	t.Cleanup(func() { inherited = keep })
	inherited = append(slices.Clone(inherited), "ZORP=of the user", "COLUMNS=3", "LINES=2")
	t.Setenv("ZORP_API_KEY", "added later")
	t.Setenv("ZORP", "changed later")
	s := play(t, "talk")
	s.expect("ready")
	for key, want := range map[string]string{"ZORP": "of the user", "ZORP_API_KEY": "", "COLUMNS": "", "LINES": ""} {
		s.send("show " + key + "\r")
		s.expect("[" + key + "=" + want + "]")
	}
}

func TestCloseEndsEveryProgram(t *testing.T) {
	for _, name := range []string{"stubborn", "parent", "endless", "silent", "talk"} {
		t.Run(name, func(t *testing.T) {
			s := play(t, name)
			var pid int
			if name == "stubborn" || name == "parent" {
				pid = s.pid()
			} else {
				s.expect("\n")
			}
			begin := time.Now()
			if err := s.Close(); err != nil {
				t.Errorf("close: %v", err)
			}
			if took := time.Since(begin); took > 4*patience {
				t.Errorf("closing took %s", took)
			}
			<-s.done
			if pid != 0 && alive(pid) {
				t.Errorf("process %d is left", pid)
			}
			if err := s.Close(); err != nil {
				t.Errorf("close again: %v", err)
			}
		})
	}
}

func TestAProgramThatOutlivesTheShell(t *testing.T) {
	s := play(t, "parent")
	pid := s.pid()
	s.send("\r")
	if code := s.Wait(); code != 7 {
		t.Errorf("exit code %d, want 7", code)
	}
	if alive(pid) {
		t.Errorf("the shell ended and process %d is left", pid)
	}
	select {
	case <-s.done:
	case <-time.After(10 * time.Second):
		t.Error("the output does not end")
	}
}

func TestAProgramThatDoesNotRead(t *testing.T) {
	s := play(t, "silent")
	s.expect("ready")
	begin, text := time.Now(), strings.Repeat("x", 1<<20)
	var err error
	for range 6 {
		if err = s.Send(text); err != nil {
			break
		}
	}
	if !errors.Is(err, ErrNotReading) || time.Since(begin) > time.Second {
		t.Errorf("sending 6 MB to a program that does not read: %v after %s", err, time.Since(begin))
	}
}

func TestOutputThatIsReadLate(t *testing.T) {
	if runtime.GOOS == "darwin" {
		t.Skip("macOS itself drops what is not read within half a second after a program ended")
	}
	shell, err := StartShell(ShellOptions{Program: self(), Dir: t.TempDir(), Columns: 80, Rows: 24, Env: []string{role + "=last words"}})
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(lastWords + 500*time.Millisecond)
	var out []byte
	for p := make([]byte, 100); err == nil; time.Sleep(lastWords / 10) {
		var n int
		n, err = shell.Read(p)
		out = append(out, p[:n]...)
	}
	if !strings.Contains(string(out), "the end") {
		t.Errorf("only %d bytes are left: %q", len(out), out)
	}
	if err := shell.Close(); err != nil {
		t.Error(err)
	}
}

func TestOutputWaitsForTheReader(t *testing.T) {
	shell, err := StartShell(ShellOptions{Program: self(), Dir: t.TempDir(), Columns: 80, Rows: 24, Env: []string{role + "=endless"}})
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(200 * time.Millisecond)
	if err := shell.Close(); err != nil {
		t.Errorf("close without a reader: %v", err)
	}
	if runtime.GOOS != "windows" {
		if _, err := shell.Read(make([]byte, 10)); err != io.EOF {
			t.Errorf("read after close: %v", err)
		}
		return
	}
	for err == nil {
		_, err = shell.Read(make([]byte, 4096))
	}
}

func TestAShellThatCanNotStart(t *testing.T) {
	text := filepath.Join(t.TempDir(), "zorpsh")
	if err := os.WriteFile(text, []byte("not a program"), 0o644); err != nil {
		t.Fatal(err)
	}
	for name, opt := range map[string]ShellOptions{
		"missing":       {Program: filepath.Join(t.TempDir(), "nosh"), Dir: t.TempDir()},
		"not a program": {Program: text, Dir: t.TempDir()},
		"no folder":     {Program: self(), Dir: filepath.Join(t.TempDir(), "gone")},
	} {
		shell, err := StartShell(opt)
		if err == nil {
			t.Errorf("%s: %s started", name, shell.Name())
			_ = shell.Close()
			continue
		}
		if !strings.Contains(err.Error(), opt.Program) {
			t.Errorf("%s: the error does not name the shell: %v", name, err)
		}
	}
}
