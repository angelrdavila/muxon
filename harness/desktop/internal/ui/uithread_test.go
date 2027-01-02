//go:build uithread

package ui

import (
	"fmt"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	_ "unsafe"

	"github.com/angelrdavila/muxon/harness/internal/config"
)

// With the tag uithread, every test of this package also fails when the window touches a file
// outside muxon's home folder on the UI thread, which is the goroutine of the test. Go tells
// testLogger about each file before it asks the system. So the tests can also let a folder hang like
// one on a drive that is gone. The linker only allows this with -checklinkname=0:
//
//	go test -tags uithread -ldflags=-checklinkname=0 ./internal/ui

//go:linkname testLogger internal/testlog.logger
var testLogger atomic.Pointer[fileLogger]

// fileLogger has the methods of internal/testlog.Interface.
type fileLogger interface {
	Getenv(key string)
	Stat(file string)
	Open(file string)
	Chdir(dir string)
}

// fileWatch sees the files that the tests use, and passes them on to the logger of go test.
type fileWatch struct {
	fileLogger
	mu     sync.Mutex
	wrong  []string
	drives map[*drive]bool
	// held counts the calls that wait for each drive.
	held map[*drive]int
}

var watched = sync.OnceValue(func() *fileWatch {
	f := &fileWatch{fileLogger: silent{}, drives: map[*drive]bool{}, held: map[*drive]int{}}
	var logger fileLogger = f
	if before := testLogger.Swap(&logger); before != nil {
		f.fileLogger = *before
	}
	return f
})

// silent is for when go test has no logger.
type silent struct{}

func (silent) Getenv(string) {}
func (silent) Stat(string)   {}
func (silent) Open(string)   {}
func (silent) Chdir(string)  {}

func (f *fileWatch) Stat(file string) {
	f.fileLogger.Stat(file)
	f.touched(file)
}

func (f *fileWatch) Open(file string) {
	f.fileLogger.Open(file)
	f.touched(file)
}

func (f *fileWatch) touched(file string) {
	if !filepath.IsAbs(file) || inHome(file) {
		return
	}
	if where := onUIThread(); where != "" {
		if inResolvedHome(file) {
			return
		}
		f.mu.Lock()
		f.wrong = append(f.wrong, fmt.Sprintf("%s is touched on the UI thread:\n%s", file, where))
		f.mu.Unlock()
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	for d := range f.drives {
		if answer := d.answer; answer != nil && (within(file, d.root) || within(file, d.other)) {
			f.held[d]++
			f.mu.Unlock()
			<-answer
			f.mu.Lock()
			f.held[d]--
		}
	}
}

func within(file, folder string) bool {
	rest, ok := strings.CutPrefix(strings.ToLower(filepath.Clean(file)), strings.ToLower(filepath.Clean(folder)))
	return ok && (rest == "" || rest[0] == filepath.Separator)
}

// inHome reports whether a file is in muxon's home folder, or one of the folders around it.
func inHome(file string) bool {
	home, err := config.MuxonHome()
	return err == nil && (within(file, home) || within(home, file))
}

// resolvedHomes has the path without links for each home folder of a test.
var resolvedHomes sync.Map

// inResolvedHome is [inHome] for the path of the home folder without links or short names, by which
// muxon's own code also calls it. It finds that path on another goroutine, because the calls for it
// come back to [fileWatch].
func inResolvedHome(file string) bool {
	home, err := config.MuxonHome()
	if err != nil {
		return false
	}
	resolved, known := resolvedHomes.Load(home)
	if !known {
		found := make(chan string)
		go func() {
			path, err := filepath.EvalSymlinks(home)
			if err != nil {
				path = home
			}
			found <- path
		}()
		if resolved = <-found; resolved != home {
			resolvedHomes.Store(home, resolved)
		}
	}
	path := resolved.(string)
	return within(file, path) || within(path, file)
}

// onUIThread returns which code of the window runs on the UI thread, or "". The end of the window is
// left out, because nobody waits for it on the screen.
func onUIThread() string {
	callers := make([]uintptr, 200)
	frames := runtime.CallersFrames(callers[:runtime.Callers(3, callers)])
	var stack []string
	test := false
	for {
		frame, more := frames.Next()
		switch {
		case frame.Function == "testing.tRunner":
			test = true
		case strings.HasSuffix(frame.Function, "ui.(*Window).close"):
			return ""
		case strings.Contains(frame.Function, "/desktop/internal/ui.") && !strings.HasSuffix(frame.File, "_test.go"):
			stack = append(stack, fmt.Sprintf("  %s %s:%d", frame.Function[strings.LastIndex(frame.Function, "/")+1:], filepath.Base(frame.File), frame.Line))
		}
		if !more {
			break
		}
	}
	if !test {
		return ""
	}
	return strings.Join(stack, "\n")
}

// watchUIThread returns what fails the test if the window touched a file where it must not.
func watchUIThread(t *testing.T) (check func()) {
	t.Helper()
	f := watched()
	// A test without a window may have called such code itself.
	f.mu.Lock()
	f.wrong = nil
	f.mu.Unlock()
	return func() {
		t.Helper()
		f.mu.Lock()
		defer f.mu.Unlock()
		for _, wrong := range f.wrong {
			t.Error(wrong)
		}
		f.wrong = nil
	}
}
