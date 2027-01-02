package browser

import (
	"context"
	"testing"
	"time"

	"github.com/chromedp/cdproto/runtime"
)

// runScript changes the current page from outside, as something that happens by itself.
func runScript(t *testing.T, b *Browser, script string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	tab, _ := b.engine.current()
	answer, err := call(ctx, b.engine.conn, tab.session, runtime.Evaluate, runtime.EvaluateParams{Expression: script, AwaitPromise: yes()})
	if err != nil || answer.ExceptionDetails != nil {
		t.Fatal(err, answer.ExceptionDetails)
	}
}
