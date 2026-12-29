package state

import (
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/PLACEHOLDER/muxon/harness/internal/app"
)

func TestWindowOfALongChat(t *testing.T) {
	const total = 5000
	chat := NewChat(app.Snapshot{})
	for i := range total {
		chat.Apply(app.AssistantText{Text: fmt.Sprint(i)})
	}
	w := NewWindow(chat)
	if rows := w.Rows(); len(rows) != page || rows[page-1].Text != "4999" || w.Hidden() != total-page {
		t.Fatalf("%d rows loaded and %d hidden", len(rows), w.Hidden())
	}
	if rows := w.Earlier(); len(rows) != page || rows[0].Text != fmt.Sprint(total-2*page) || len(w.Rows()) != 2*page {
		t.Errorf("Earlier() = %d rows, %d loaded", len(rows), len(w.Rows()))
	}
	if w.Trim() {
		t.Error("Trim() unloaded rows although there are not too many")
	}
	for w.Hidden() > 0 {
		w.Earlier()
	}
	if len(w.Rows()) != total || len(w.Earlier()) != 0 {
		t.Errorf("%d rows after loading all", len(w.Rows()))
	}
	if !w.Trim() || len(w.Rows()) != page {
		t.Errorf("%d rows after Trim()", len(w.Rows()))
	}
}

func TestWindowKeepsRowsWhileTheChatGrows(t *testing.T) {
	chat := NewChat(app.Snapshot{})
	w := NewWindow(chat)
	for i := range most {
		chat.Apply(app.AssistantText{Text: fmt.Sprint(i)})
	}
	if w.Trim() || len(w.Rows()) != most {
		t.Errorf("%d rows, want %d", len(w.Rows()), most)
	}
	chat.Apply(piece("live", ""))
	if !w.Trim() || len(w.Rows()) != page {
		t.Errorf("%d rows after one more, want %d", len(w.Rows()), page)
	}
}

func TestFeedGroupsEvents(t *testing.T) {
	var (
		mu    sync.Mutex
		woken int
		got   []app.Event
		feed  *Feed
	)
	feed = NewFeed(func() {
		mu.Lock()
		defer mu.Unlock()
		woken++
		got = append(got, feed.Take()...)
	})
	const total = 200
	start := time.Now()
	for i := range total {
		feed.Add(app.GoalStarted{Text: fmt.Sprint(i)})
		time.Sleep(time.Millisecond)
	}
	time.Sleep(2 * drawEvery)
	took := time.Since(start)
	mu.Lock()
	defer mu.Unlock()
	if most := int(took/drawEvery) + 1; woken > most || woken < 2 {
		t.Errorf("woken %d times in %s, want at most %d", woken, took, most)
	}
	for i, ev := range got {
		if ev != app.Event(app.GoalStarted{Text: fmt.Sprint(i)}) {
			t.Fatalf("event %d is %v", i, ev)
		}
	}
	if len(got) != total {
		t.Errorf("%d events, want %d", len(got), total)
	}
}
