package testutil

import (
	"errors"
	"sync/atomic"
	"testing"
	"time"
)

func TestNeedBrowserSkipsUnlessAskedFor(t *testing.T) {
	t.Setenv(requireBrowser, "")
	t.Run("skipped", func(t *testing.T) {
		t.Cleanup(func() {
			if !t.Skipped() {
				t.Error("the test was not skipped")
			}
		})
		NeedBrowser(t, func(string) (string, error) {
			t.Error("looked for a browser")
			return "", errors.New("no zorp here")
		})
	})
}

func TestNeedBrowserLimitsHowManyRun(t *testing.T) {
	t.Setenv(requireBrowser, "1")
	find := func(string) (string, error) { return "zorp", nil }
	var now, most atomic.Int32
	t.Run("all", func(t *testing.T) {
		for range 3 * mostBrowsers {
			t.Run("one", func(t *testing.T) {
				t.Parallel()
				NeedBrowser(t, find)
				NeedBrowser(t, find)
				running := now.Add(1)
				defer now.Add(-1)
				for seen := most.Load(); running > seen && !most.CompareAndSwap(seen, running); seen = most.Load() {
				}
				time.Sleep(20 * time.Millisecond)
			})
		}
	})
	if got := most.Load(); got < 1 || got > mostBrowsers {
		t.Errorf("%d tests used a browser at the same time, want at most %d", got, mostBrowsers)
	}
	if len(browserSlots) != 0 {
		t.Errorf("%d slots are still taken", len(browserSlots))
	}
}
