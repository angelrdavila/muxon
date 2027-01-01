package director

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/angelrdavila/muxon/harness/internal/config"
	"github.com/angelrdavila/muxon/harness/internal/provider"
)

const (
	windowLimit = 5 * time.Second

	// maxStatedWindow bounds the window that muxon takes from a server by itself. Every
	// call sends the conversation again, so a window of a million tokens makes a long
	// session slow and expensive. A profile can set more.
	maxStatedWindow = 131072
)

// Windows remembers the context windows that servers stated. It is safe for concurrent use.
type Windows struct {
	mu     sync.Mutex
	stated map[string]provider.Window
}

// NewWindows returns a Windows that knows nothing yet.
func NewWindows() *Windows { return &Windows{stated: map[string]provider.Window{}} }

// apply returns model with the context window that its server states, if no profile gives
// one. A server that only states the most a model can have may have loaded it with less, so
// that can lower the assumed window but not raise it. model itself does not change.
func (w *Windows) apply(ctx context.Context, model *config.ModelDef, p provider.Provider) *config.ModelDef {
	if !model.Capabilities.WindowAssumed {
		return model
	}
	stated := w.of(ctx, model, p)
	window := model.Capabilities.ContextWindow
	switch {
	case stated.Usable > 0:
		window = min(stated.Usable, maxStatedWindow)
	case stated.Max > 0:
		window = min(stated.Max, window)
	}
	applied := *model
	applied.Capabilities.ContextWindow = window
	return &applied
}

// of asks the server of a model, unless it has answered before. A failure and an answer
// without a usable window are not kept, because a server may know more once it has loaded
// the model.
func (w *Windows) of(ctx context.Context, model *config.ModelDef, p provider.Provider) provider.Window {
	key := visionKey(model)
	w.mu.Lock()
	stated, known := w.stated[key]
	w.mu.Unlock()
	if known {
		return stated
	}
	reporter, ok := p.(provider.WindowReporter)
	if !ok {
		return provider.Window{}
	}
	ctx, cancel := context.WithTimeout(ctx, windowLimit)
	defer cancel()
	stated, err := reporter.ContextWindow(ctx, model.Model)
	if err != nil {
		slog.Warn("the provider did not say how large the context window is", "model", model.Model, "err", err)
		return provider.Window{}
	}
	if stated.Usable > 0 {
		w.mu.Lock()
		defer w.mu.Unlock()
		w.stated[key] = stated
	}
	return stated
}
