package cache

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

func TestGetCachesUntilExpiry(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		loads := 0
		c := New(time.Minute, func(context.Context, string) (int, error) {
			loads++
			return loads, nil
		})
		for _, step := range []struct {
			wait time.Duration
			want int
		}{{0, 1}, {59 * time.Second, 1}, {time.Second, 2}} {
			time.Sleep(step.wait)
			if got, err := c.Get(t.Context(), "k"); err != nil || got != step.want {
				t.Fatalf("Get = %d, %v, want %d", got, err, step.want)
			}
		}
	})
}

func TestErrorsAreNotCached(t *testing.T) {
	fail := true
	c := New(time.Minute, func(context.Context, string) (int, error) {
		if fail {
			return 0, errors.New("down")
		}
		return 7, nil
	})
	if _, err := c.Get(t.Context(), "k"); err == nil {
		t.Fatal("Get succeeded")
	}
	fail = false
	if got, err := c.Get(t.Context(), "k"); err != nil || got != 7 {
		t.Fatalf("Get = %d, %v", got, err)
	}
}

func TestConcurrentGetsShareOneLoad(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var loads atomic.Int32
		c := New(time.Minute, func(context.Context, string) (int32, error) {
			n := loads.Add(1)
			time.Sleep(time.Second)
			return n, nil
		})
		var wg sync.WaitGroup
		for range 20 {
			wg.Go(func() {
				if got, err := c.Get(t.Context(), "k"); err != nil || got != 1 {
					t.Errorf("Get = %d, %v, want 1", got, err)
				}
			})
		}
		wg.Wait()
		if n := loads.Load(); n != 1 {
			t.Errorf("%d loads, want 1", n)
		}
	})
}
