package watchdog

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

// watched is a thread with a watchdog, in the fake time of a test.
type watched struct {
	work    chan func()
	dir     string
	log     bytes.Buffer
	skipped atomic.Int64
	stop    context.CancelFunc
	done    chan struct{}
}

func watch(t *testing.T, dir string) *watched {
	t.Helper()
	w := &watched{work: make(chan func(), 100), dir: dir}
	ctx, cancel := context.WithCancel(t.Context())
	w.stop = cancel
	w.start(ctx, func(fn func()) { w.work <- fn })
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case fn := <-w.work:
				fn()
			}
		}
	}()
	return w
}

func (w *watched) start(ctx context.Context, post func(func())) {
	w.done = make(chan struct{})
	d := &watchdog{
		Options: Options{Post: post, Dir: w.dir, Version: "v1.2.3", Log: slog.New(slog.NewTextHandler(&w.log, nil))},
		now:     func() time.Time { return time.Now().Add(time.Duration(w.skipped.Load())) },
	}
	go func() {
		defer close(w.done)
		d.run(ctx)
	}()
}

func (w *watched) dumps(t *testing.T) []string {
	t.Helper()
	found, err := filepath.Glob(filepath.Join(w.dir, dumpPrefix+"*"))
	if err != nil {
		t.Fatal(err)
	}
	return found
}

func (w *watched) wantDumps(t *testing.T, want int) {
	t.Helper()
	synctest.Wait()
	if got := w.dumps(t); len(got) != want {
		t.Fatalf("%d files after %s, want %d: %v\n%s", len(got), time.Now().Format("04:05.000"), want, got, w.log.String())
	}
}

func (w *watched) wantLog(t *testing.T, text string, times int) {
	t.Helper()
	synctest.Wait()
	if got := strings.Count(w.log.String(), text); got != times {
		t.Errorf("the log has %q %d times, want %d:\n%s", text, got, times, w.log.String())
	}
}

//go:noinline
func holdTheThread(d time.Duration) { time.Sleep(d) }

func TestStuckThreadGivesTwoDumps(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	synctest.Test(t, func(t *testing.T) {
		w := watch(t, dir)
		defer w.stop()
		time.Sleep(5500 * time.Millisecond)
		w.work <- func() { holdTheThread(time.Minute) }
		time.Sleep(1900 * time.Millisecond)
		w.wantDumps(t, 0)
		time.Sleep(1400 * time.Millisecond)
		w.wantDumps(t, 1)
		time.Sleep(6 * time.Second)
		w.wantDumps(t, 1)
		time.Sleep(2 * time.Second)
		w.wantDumps(t, 2)
		time.Sleep(40 * time.Second)
		w.wantDumps(t, 2)
		w.wantLog(t, "responds again", 0)
		time.Sleep(20 * time.Second)
		w.wantDumps(t, 2)
		w.wantLog(t, "the window does not respond", 2)
		w.wantLog(t, "responds again", 1)
		w.wantLog(t, "stuck=59.5s", 1)

		path := w.dumps(t)[0]
		w.wantLog(t, filepath.Base(path), 1)
		text, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{"holdTheThread", "v1.2.3", runtime.GOOS + "/" + runtime.GOARCH, "Time:    ", "Stuck:   2s so far"} {
			if !strings.Contains(string(text), want) {
				t.Errorf("the file has no %q:\n%s", want, text)
			}
		}
		if info, err := os.Stat(path); err != nil || runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
			t.Errorf("mode of the file: %v, %v", info.Mode(), err)
		}
	})
}

func TestResponsiveThreadGivesNone(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	synctest.Test(t, func(t *testing.T) {
		w := watch(t, dir)
		defer w.stop()
		for range 100 {
			w.work <- func() { holdTheThread(1500 * time.Millisecond) }
			time.Sleep(3 * time.Second)
		}
		w.wantDumps(t, 0)
		w.wantLog(t, "window", 0)
	})
}

func TestStutterIsNotWrittenEachTime(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	synctest.Test(t, func(t *testing.T) {
		w := watch(t, dir)
		defer w.stop()
		time.Sleep(5500 * time.Millisecond)
		for range 5 {
			w.work <- func() { holdTheThread(4 * time.Second) }
			time.Sleep(6 * time.Second)
		}
		w.wantDumps(t, 1)
		w.wantLog(t, "responds again", 5)
		w.work <- func() { holdTheThread(15 * time.Second) }
		time.Sleep(17 * time.Second)
		w.wantDumps(t, 2)
		time.Sleep(dumpPause)
		w.work <- func() { holdTheThread(4 * time.Second) }
		time.Sleep(6 * time.Second)
		w.wantDumps(t, 3)
	})
}

func TestSleepIsNotAFreeze(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	synctest.Test(t, func(t *testing.T) {
		w := watch(t, dir)
		defer w.stop()
		time.Sleep(5500 * time.Millisecond)
		w.work <- func() { holdTheThread(2200 * time.Millisecond) }
		time.Sleep(1500 * time.Millisecond)
		w.skipped.Add(int64(8 * time.Hour))
		time.Sleep(5 * time.Second)
		w.wantDumps(t, 0)
		w.wantLog(t, "window", 0)
	})
}

func TestThreadThatHasNotStartedIsNotStuck(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	synctest.Test(t, func(t *testing.T) {
		w := &watched{work: make(chan func(), 1), dir: dir}
		ctx, cancel := context.WithCancel(t.Context())
		w.start(ctx, func(fn func()) { w.work <- fn })
		time.Sleep(time.Minute)
		w.wantDumps(t, 0)
		cancel()
		<-w.done
		w.wantLog(t, "window", 0)
	})
}

func TestStopWhileStuck(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	synctest.Test(t, func(t *testing.T) {
		w := watch(t, dir)
		time.Sleep(5500 * time.Millisecond)
		w.work <- func() { holdTheThread(time.Minute) }
		time.Sleep(1500 * time.Millisecond)
		w.stop()
		<-w.done
		time.Sleep(time.Minute)
		w.wantDumps(t, 0)
		w.wantLog(t, "window", 0)
	})
}

func TestPostThatBlocks(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	synctest.Test(t, func(t *testing.T) {
		w := &watched{dir: dir}
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		var blocked atomic.Bool
		var posts atomic.Int32
		release := make(chan struct{})
		w.start(ctx, func(fn func()) {
			posts.Add(1)
			if blocked.Load() {
				<-release
			}
			fn()
		})
		time.Sleep(5500 * time.Millisecond)
		blocked.Store(true)
		before := posts.Load()
		time.Sleep(20 * time.Second)
		w.wantDumps(t, 2)
		if got := posts.Load() - before; got != 1 {
			t.Errorf("%d pings while one had no answer, want 1", got)
		}
		blocked.Store(false)
		close(release)
		w.wantLog(t, "responds again", 1)
	})
}

func TestUnwritableFolder(t *testing.T) {
	t.Parallel()
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	synctest.Test(t, func(t *testing.T) {
		w := watch(t, file)
		defer w.stop()
		time.Sleep(5500 * time.Millisecond)
		w.work <- func() { holdTheThread(20 * time.Second) }
		time.Sleep(25 * time.Second)
		w.wantLog(t, "could not be written", 2)
		w.wantLog(t, "responds again", 1)
	})
}

func TestPruneRemovesOnlyOldDumps(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	others := []string{
		"desktop.log", "desktop.previous.log", "desktop-freeze-notes.txt", "desktop-freeze-20000101T000000.000Z.txt.bak",
		"copy of desktop-freeze-20000101T000000.000Z.txt", "desktop-freeze-20001301T000000.000Z.txt",
	}
	for _, name := range others {
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(filepath.Join(dir, "desktop-freeze-19990101T000000.000Z.txt"), 0o700); err != nil {
		t.Fatal(err)
	}
	var written []string
	for day := range keepDumps + 3 {
		path, err := writeDump(dir, "test", time.Date(2027, 1, 1+day, 0, 0, 0, 0, time.UTC), firstDump)
		if err != nil {
			t.Fatal(err)
		}
		written = append(written, path)
	}
	if err := prune(dir); err != nil {
		t.Fatal(err)
	}
	for i, path := range written {
		if _, err := os.Stat(path); (err == nil) != (i >= 3) {
			t.Errorf("file %d of %d: %v", i, len(written), err)
		}
	}
	for _, name := range append(others, "desktop-freeze-19990101T000000.000Z.txt") {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Errorf("prune removed a file of someone else: %v", err)
		}
	}
}

func TestStacksGrowUpToALimit(t *testing.T) {
	t.Parallel()
	whole := allStacks(64, maxBuffer)
	if !bytes.Contains(whole, []byte("TestStacksGrowUpToALimit")) || bytes.Contains(whole, []byte("did not fit")) {
		t.Errorf("stacks from a small buffer:\n%s", whole)
	}
	if cut := allStacks(64, 256); !bytes.Contains(cut, []byte("did not fit")) || len(cut) > 400 {
		t.Errorf("stacks over the limit: %s", fmt.Sprintf("%d bytes\n%s", len(cut), cut))
	}
}
