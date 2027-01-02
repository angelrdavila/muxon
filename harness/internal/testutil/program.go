package testutil

import (
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

const programMark = "muxon-test-program"

// Program returns the arguments of a small program that does steps one after the other
// and then ends. The test binary itself is that program, so that no test needs a tool
// that may be missing. The steps are:
//
//	say=TEXT     print TEXT and a line end
//	raw=TEXT     print TEXT, in which Go escapes such as \x1b work
//	env=NAME     print an environment variable
//	halves=NAME  print the value of an environment variable in two parts, with a pause
//	priority     print whether it has a lower priority than normal, as "low=true"
//	flood        print lines without end
//	file=PATH    write a file
//	files=PATH   write a file again and again, while the next steps run
//	at=ADDRESS   where the next steps serve, or else at a free port
//	serve        answer web requests with "ok", and print the address
//	serve=PATH   the same, and also write the address to a file
//	share=PATH   answer web requests with the files of a folder, and print the address
//	deaf         ignore the request to end
//	sleep=TIME   wait
//	wait         wait without end
//	stdin        wait for the end of the input
//	child        do the next steps in a child, and wait for it
//	orphan       do the next steps in a child, and end shortly after
//	exit=CODE    end
func Program(t testing.TB, steps ...string) []string {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return append([]string{self, programMark}, steps...)
}

func init() {
	if len(os.Args) > 1 && os.Args[1] == programMark {
		if err := runProgram(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		os.Exit(0)
	}
}

func runProgram(steps []string) error {
	at := "127.0.0.1:0"
	for i, step := range steps {
		name, value, _ := strings.Cut(step, "=")
		switch name {
		case "say":
			fmt.Println(value)
		case "raw":
			text, err := strconv.Unquote(`"` + value + `"`)
			if err != nil {
				return err
			}
			fmt.Print(text)
		case "env":
			fmt.Printf("%s=%q\n", value, os.Getenv(value))
		case "halves":
			text := os.Getenv(value)
			fmt.Print(text[:len(text)/2])
			time.Sleep(50 * time.Millisecond)
			fmt.Println(text[len(text)/2:])
		case "priority":
			low, err := LowPriority()
			if err != nil {
				return err
			}
			fmt.Printf("low=%t\n", low)
		case "flood":
			for n := 0; ; n++ {
				if _, err := fmt.Println("line", n); err != nil {
					return err
				}
			}
		case "file":
			if err := os.WriteFile(value, []byte("written by a program"), 0o600); err != nil {
				return err
			}
		case "files":
			go rewrite(value)
		case "at":
			at = value
		case "serve":
			err := serve(at, value, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, "ok") }))
			if err != nil {
				return err
			}
		case "share":
			files := http.FileServer(http.Dir(value))
			err := serve(at, "", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Cache-Control", "no-store")
				files.ServeHTTP(w, r)
			}))
			if err != nil {
				return err
			}
		case "deaf":
			signal.Ignore(syscall.SIGTERM)
		case "sleep":
			pause, err := time.ParseDuration(value)
			if err != nil {
				return err
			}
			time.Sleep(pause)
		case "wait":
			time.Sleep(time.Hour)
		case "stdin":
			if _, err := os.Stdin.Read(make([]byte, 1)); err != nil {
				return err
			}
		case "child", "orphan":
			return runChild(steps[i+1:], name == "child")
		case "exit":
			code, err := strconv.Atoi(value)
			if err != nil {
				return err
			}
			os.Exit(code)
		default:
			return fmt.Errorf("unknown step %q", step)
		}
	}
	return nil
}

func rewrite(path string) {
	for n := 0; ; n++ {
		if err := os.WriteFile(path, []byte(strconv.Itoa(n)), 0o600); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func serve(at, path string, handler http.Handler) error {
	listener, err := net.Listen("tcp", at)
	if err != nil {
		return err
	}
	address := "http://" + listener.Addr().String()
	fmt.Println(address)
	if path != "" {
		if err := os.WriteFile(path, []byte(address), 0o600); err != nil {
			return err
		}
	}
	go func() {
		fmt.Fprintln(os.Stderr, http.Serve(listener, handler))
	}()
	return nil
}

func runChild(steps []string, wait bool) error {
	self, err := os.Executable()
	if err != nil {
		return err
	}
	cmd := exec.Command(self, append([]string{programMark}, steps...)...)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if wait {
		return cmd.Run()
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	time.Sleep(300 * time.Millisecond)
	return nil
}

// Answers reports whether a web server answers at url. Tests use it to see whether a
// [Program] still runs.
func Answers(url string) bool {
	client := http.Client{Timeout: time.Second, Transport: &http.Transport{DisableKeepAlives: true}}
	resp, err := client.Get(url)
	if err != nil {
		return false
	}
	return resp.Body.Close() == nil
}
