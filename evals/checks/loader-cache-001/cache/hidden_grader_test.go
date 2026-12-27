package cache_test

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"example.com/profiles/cache"
)

type hiddenResult struct {
	value int
	err   error
	after time.Duration
}

type hiddenLoader struct {
	calls   int
	started []context.Context
	run     func(ctx context.Context, call int) (int, error)
}

func (l *hiddenLoader) load(ctx context.Context, _ string) (int, error) {
	l.calls++
	l.started = append(l.started, ctx)
	return l.run(ctx, l.calls)
}

func hiddenSlow(d time.Duration) func(context.Context, int) (int, error) {
	return func(ctx context.Context, call int) (int, error) {
		select {
		case <-time.After(d):
			return call, nil
		case <-ctx.Done():
			return 0, ctx.Err()
		}
	}
}

func hiddenGet(ctx context.Context, c *cache.Cache[int], key string) <-chan hiddenResult {
	out := make(chan hiddenResult, 1)
	start := time.Now()
	go func() {
		v, err := c.Get(ctx, key)
		out <- hiddenResult{v, err, time.Since(start)}
	}()
	synctest.Wait()
	return out
}

func hiddenWant(t *testing.T, who string, ch <-chan hiddenResult, want hiddenResult) {
	t.Helper()
	got := <-ch
	if got.value != want.value || !errors.Is(got.err, want.err) || got.after != want.after {
		t.Errorf("%s = %+v, want %+v", who, got, want)
	}
}

func TestHiddenOtherKeysAreNotBlocked(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := cache.New(time.Hour, func(_ context.Context, key string) (int, error) {
			if key == "slow" {
				time.Sleep(10 * time.Second)
			}
			return len(key), nil
		})
		slow := hiddenGet(t.Context(), c, "slow")
		hiddenWant(t, "other key", hiddenGet(t.Context(), c, "k"), hiddenResult{value: 1})
		start := time.Now()
		c.Invalidate("k")
		if n := c.Len(); n != 0 || time.Since(start) != 0 {
			t.Errorf("Len = %d after %s", n, time.Since(start))
		}
		hiddenWant(t, "slow key", slow, hiddenResult{value: 4, after: 10 * time.Second})
	})
}

func TestHiddenStarterLeaves(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := &hiddenLoader{run: hiddenSlow(5 * time.Second)}
		c := cache.New(time.Hour, l.load)
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		first := hiddenGet(ctx, c, "k")
		second := hiddenGet(t.Context(), c, "k")
		hiddenWant(t, "starter", first, hiddenResult{err: context.DeadlineExceeded, after: time.Second})
		hiddenWant(t, "other caller", second, hiddenResult{value: 1, after: 5 * time.Second})
		hiddenWant(t, "later caller", hiddenGet(t.Context(), c, "k"), hiddenResult{value: 1})
		if l.calls != 1 {
			t.Errorf("%d loads, want 1", l.calls)
		}
	})
}

func TestHiddenLeavingIsImmediate(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := cache.New(time.Hour, func(context.Context, string) (int, error) {
			time.Sleep(time.Minute)
			return 1, nil
		})
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		hiddenWant(t, "caller", hiddenGet(ctx, c, "k"), hiddenResult{err: context.DeadlineExceeded, after: time.Second})
		time.Sleep(time.Hour)
	})
}

func TestHiddenEveryoneLeaves(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := &hiddenLoader{run: func(ctx context.Context, call int) (int, error) {
			time.Sleep(10 * time.Second)
			return call, nil
		}}
		c := cache.New(time.Hour, l.load)
		ctx, cancel := context.WithCancel(t.Context())
		a, b := hiddenGet(ctx, c, "k"), hiddenGet(ctx, c, "k")
		if l.started[0].Err() != nil {
			t.Error("load context ended while callers were waiting")
		}
		time.Sleep(time.Second)
		cancel()
		hiddenWant(t, "a", a, hiddenResult{err: context.Canceled, after: time.Second})
		hiddenWant(t, "b", b, hiddenResult{err: context.Canceled, after: time.Second})
		synctest.Wait()
		if l.started[0].Err() == nil {
			t.Error("load context still active after every caller left")
		}
		hiddenWant(t, "new caller", hiddenGet(t.Context(), c, "k"), hiddenResult{value: 2, after: 10 * time.Second})
		hiddenWant(t, "cached", hiddenGet(t.Context(), c, "k"), hiddenResult{value: 2})
	})
}

func TestHiddenInvalidateDuringLoad(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := &hiddenLoader{run: hiddenSlow(10 * time.Second)}
		c := cache.New(time.Hour, l.load)
		old := hiddenGet(t.Context(), c, "k")
		time.Sleep(time.Second)
		c.Invalidate("k")
		fresh := hiddenGet(t.Context(), c, "k")
		hiddenWant(t, "waiting caller", old, hiddenResult{value: 1, after: 10 * time.Second})
		if n := c.Len(); n != 0 {
			t.Errorf("Len = %d after an invalidated load, want 0", n)
		}
		joined := hiddenGet(t.Context(), c, "k")
		hiddenWant(t, "caller after Invalidate", fresh, hiddenResult{value: 2, after: 10 * time.Second})
		hiddenWant(t, "caller that joined", joined, hiddenResult{value: 2, after: time.Second})
		hiddenWant(t, "cached", hiddenGet(t.Context(), c, "k"), hiddenResult{value: 2})
		if l.calls != 2 {
			t.Errorf("%d loads, want 2", l.calls)
		}
	})
}

func TestHiddenErrorsAndPanics(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		errDown := errors.New("down")
		l := &hiddenLoader{run: func(_ context.Context, call int) (int, error) {
			time.Sleep(time.Second)
			switch call {
			case 1:
				return 0, errDown
			case 2:
				panic("boom")
			}
			return call, nil
		}}
		c := cache.New(time.Hour, l.load)
		a, b := hiddenGet(t.Context(), c, "k"), hiddenGet(t.Context(), c, "k")
		hiddenWant(t, "a", a, hiddenResult{err: errDown, after: time.Second})
		hiddenWant(t, "b", b, hiddenResult{err: errDown, after: time.Second})
		a, b = hiddenGet(t.Context(), c, "k"), hiddenGet(t.Context(), c, "k")
		if got := <-a; got.err == nil {
			t.Error("first caller got no error from a panic")
		}
		if got := <-b; got.err == nil {
			t.Error("second caller got no error from a panic")
		}
		hiddenWant(t, "after the panic", hiddenGet(t.Context(), c, "k"), hiddenResult{value: 3, after: time.Second})
	})
}

func TestHiddenExpiryCountsFromTheEndOfTheLoad(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := &hiddenLoader{run: hiddenSlow(30 * time.Second)}
		c := cache.New(time.Minute, l.load)
		<-hiddenGet(t.Context(), c, "k")
		time.Sleep(59 * time.Second)
		hiddenWant(t, "fresh", hiddenGet(t.Context(), c, "k"), hiddenResult{value: 1})
		time.Sleep(time.Second)
		if n := c.Len(); n != 0 {
			t.Errorf("Len = %d at ttl, want 0", n)
		}
		hiddenWant(t, "expired", hiddenGet(t.Context(), c, "k"), hiddenResult{value: 2, after: 30 * time.Second})
	})
}
