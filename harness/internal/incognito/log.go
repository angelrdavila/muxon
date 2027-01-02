package incognito

import (
	"context"
	"log/slog"
	"sync"
	"sync/atomic"
)

// open counts the incognito chats of this program.
var open atomic.Int64

// watchers are told one change after the other. They may log, so open is not under the lock.
var watchers struct {
	sync.Mutex
	notify []func(active bool)
}

func change(by int64) {
	watchers.Lock()
	defer watchers.Unlock()
	now := open.Add(by)
	if active := now > 0; active != (now-by > 0) {
		for _, fn := range watchers.notify {
			fn(active)
		}
	}
}

// Active reports whether this program has an incognito chat open.
func Active() bool { return open.Load() > 0 }

// OnChange calls fn when the first incognito chat of this program opens and when the last one is
// closed. It is for what writes down things about the whole program.
func OnChange(fn func(active bool)) {
	watchers.Lock()
	defer watchers.Unlock()
	watchers.notify = append(watchers.notify, fn)
}

// LogHandler passes log lines on to next, which keeps them. While an incognito chat is open, only
// their messages go there. Those are fixed texts, and the details can have words of the chat. A
// line does not say which session it is about, so this holds for all of them.
func LogHandler(next slog.Handler) slog.Handler { return &logHandler{plain: next, full: next} }

type logHandler struct {
	// plain is without the attributes that full has.
	plain, full slog.Handler
}

func (h *logHandler) Enabled(ctx context.Context, level slog.Level) bool {
	return h.full.Enabled(ctx, level)
}

func (h *logHandler) Handle(ctx context.Context, line slog.Record) error {
	if !Active() {
		return h.full.Handle(ctx, line)
	}
	short := slog.NewRecord(line.Time, line.Level, line.Message, line.PC)
	short.AddAttrs(slog.String("details", "left out while an incognito chat is open"))
	return h.plain.Handle(ctx, short)
}

func (h *logHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return &logHandler{plain: h.plain, full: h.full.WithAttrs(attrs)}
}

func (h *logHandler) WithGroup(name string) slog.Handler {
	return &logHandler{plain: h.plain, full: h.full.WithGroup(name)}
}
