// Package testspeech plays a microphone and a speech model for tests.
package testspeech

import (
	"context"
	"sync"

	"github.com/angelrdavila/muxon/harness/internal/llamacpp"
)

// Fake is a speech model that is not installed yet, and a microphone for it. It is safe for
// concurrent use.
type Fake struct {
	mu        sync.Mutex
	installed bool
	listening int
	said      string
	failed    error
}

// New returns a Fake that hears "make it blue".
func New() *Fake { return &Fake{said: "make it blue"} }

// Say sets what the model hears from now on.
func (f *Fake) Say(said string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.said = said
}

// Fail lets every later recording end at once with err.
func (f *Fake) Fail(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.failed = err
}

// Listening reports whether a recording runs.
func (f *Fake) Listening() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.listening > 0
}

// Record starts a recording.
func (f *Fake) Record() (*Recording, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.listening++
	r := &Recording{fake: f, done: make(chan struct{}), failed: f.failed}
	if r.failed != nil {
		close(r.done)
	}
	return r, nil
}

// Recording is what [Fake.Record] returns.
type Recording struct {
	fake   *Fake
	done   chan struct{}
	failed error
}

// Done is closed when the recording failed.
func (r *Recording) Done() <-chan struct{} { return r.done }

// Stop ends the recording.
func (r *Recording) Stop() ([]byte, error) {
	r.fake.mu.Lock()
	defer r.fake.mu.Unlock()
	r.fake.listening--
	return []byte("RIFF"), r.failed
}

// Ready reports whether Install was called.
func (f *Fake) Ready() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.installed
}

// Needs names a model of 2 MB.
func (f *Fake) Needs(context.Context) (string, int64, error) { return "zorp-hears", 2_000_000, nil }

// Install makes the model ready.
func (f *Fake) Install(_ context.Context, report func(llamacpp.Progress)) error {
	report(llamacpp.Progress{Name: "zorp-hears", Done: 1, Total: 1})
	f.mu.Lock()
	defer f.mu.Unlock()
	f.installed = true
	return nil
}

// Start does nothing.
func (f *Fake) Start(context.Context) error { return nil }

// Text returns what [Fake.Say] set.
func (f *Fake) Text(context.Context, []byte) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.said, nil
}
