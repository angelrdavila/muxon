package verifier

import (
	"context"
	"sync"
	"time"
)

// BaselineCache runs verify once before the first model turn.
type BaselineCache struct {
	mu     sync.Mutex
	result *Result
	done   chan struct{}
}

// StartBaseline kicks off baseline verify when enabled.
func (b *BaselineCache) StartBaseline(ctx context.Context, root string, argv []string, timeout time.Duration, enabled bool) {
	if !enabled || len(argv) == 0 {
		b.done = closedChan()
		return
	}
	b.done = make(chan struct{})
	go func() {
		res, err := Run(ctx, root, argv, timeout)
		if err == nil {
			b.mu.Lock()
			b.result = &res
			b.mu.Unlock()
		}
		close(b.done)
	}()
}

func closedChan() chan struct{} {
	ch := make(chan struct{})
	close(ch)
	return ch
}

// TimedOut reports whether the check already hung before any edit. It waits for
// the baseline to end.
func (b *BaselineCache) TimedOut() bool {
	if b.done != nil {
		<-b.done
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.result != nil && b.result.TimedOut
}

// Compare relates a failed check to the baseline. It waits for the baseline to
// end, and reports nothing the same when there is none.
func (b *BaselineCache) Compare(res Result) Comparison {
	if b.done != nil {
		<-b.done
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.result == nil {
		return Comparison{}
	}
	return Compare(*b.result, res)
}

// Note returns a one-line baseline message for the first turn.
func (b *BaselineCache) Note() string {
	if b.done != nil {
		<-b.done
	}
	b.mu.Lock()
	res := b.result
	b.mu.Unlock()
	if res == nil {
		return ""
	}
	if res.Passed {
		return ""
	}
	if res.TimedOut {
		return "Baseline verify did not finish in time before edits; the check itself may hang.\n"
	}
	return "Baseline verify failed before edits; fix without adding new failures.\n"
}
