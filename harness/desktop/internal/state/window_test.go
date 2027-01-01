package state

import (
	"fmt"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/angelrdavila/muxon/harness/internal/app"
)

func longChat(total int) *Chat {
	chat := NewChat(app.Snapshot{})
	for i := range total {
		chat.Apply(app.AssistantText{Text: fmt.Sprint(i)})
	}
	return chat
}

// expectRows checks that the rows from first up to, but not including, last are loaded.
func expectRows(t *testing.T, w *Window, first, last int) {
	t.Helper()
	rows := w.Rows()
	before, after := w.Hidden()
	if len(rows) != last-first || rows[0].Text != fmt.Sprint(first) || before != first || after != len(w.chat.rows)-last {
		t.Fatalf("%d rows from %s, %d before and %d after; want %d to %d", len(rows), rows[0].Text, before, after, first, last)
	}
}

func TestWindowMovesThroughALongChat(t *testing.T) {
	const total = 1000
	w := NewWindow(longChat(total))
	expectRows(t, w, total-page, total)
	if rows := w.Earlier(); len(rows) != step || rows[0].Text != fmt.Sprint(total-page-step) || w.Excess() != 0 || w.Trim() {
		t.Errorf("Earlier() = %d rows, %d too many", len(rows), w.Excess())
	}
	for before := total; before > 0; before, _ = w.Hidden() {
		w.Earlier()
		w.Unload(0, w.Excess())
		if n := len(w.Rows()); n > most {
			t.Fatalf("%d rows are loaded", n)
		}
	}
	expectRows(t, w, 0, most)
	if w.Newest() || len(w.Earlier()) != 0 || w.Trim() {
		t.Error("the window is at the end of the chat, or has rows before the first")
	}
	if rows := w.Later(); len(rows) != step || rows[0].Text != fmt.Sprint(most) {
		t.Errorf("Later() = %d rows from %s", len(rows), rows[0].Text)
	}
	for !w.Newest() {
		w.Later()
		w.Unload(w.Excess(), 0)
	}
	if _, after := w.Hidden(); after != 0 || len(w.Later()) != 0 || len(w.Rows()) > most {
		t.Errorf("%d rows at the end, %d after them", len(w.Rows()), after)
	}
}

func TestWindowWhileTheChatGrows(t *testing.T) {
	chat := longChat(most)
	w := NewWindow(chat)
	w.first = 0
	if w.Trim() || w.Hold(most) {
		t.Error("rows were unloaded although there are not too many")
	}
	chat.Apply(app.AssistantText{Text: fmt.Sprint(most)})
	if !w.Hold(most) {
		t.Error("Hold() let the window grow")
	}
	expectRows(t, w, 0, most)
	chat.Apply(app.AssistantText{Text: fmt.Sprint(most + 1)})
	expectRows(t, w, 0, most)
	if !w.ReachNewest() || w.ReachNewest() || !w.Newest() {
		t.Error("ReachNewest() did not go to the end once")
	}
	expectRows(t, w, most+2-page, most+2)
	w.first = 0
	if !w.Trim() {
		t.Error("Trim() kept too many rows")
	}
	expectRows(t, w, most+2-page, most+2)
}

func TestWindowReachesARow(t *testing.T) {
	const total = 500
	chat := longChat(total)
	w := NewWindow(chat)
	for _, at := range []int{0, 200, total - 1, 5, 300} {
		if !w.Reach(chat.rows[at]) || w.Reach(chat.rows[at]) || len(w.Rows()) != page || !slices.Contains(w.Rows(), chat.rows[at]) {
			t.Errorf("Reach() did not load row %d once", at)
		}
		if _, after := w.Hidden(); w.Newest() != (after == 0) {
			t.Errorf("at row %d, Newest() = %v with %d after", at, w.Newest(), after)
		}
	}
	if w.Reach(&Row{}) || NewWindow(NewChat(app.Snapshot{})).ReachNewest() {
		t.Error("a row that is not in the chat was loaded")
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
