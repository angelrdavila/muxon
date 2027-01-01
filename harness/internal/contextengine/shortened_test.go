package contextengine

import (
	"reflect"
	"strings"
	"testing"

	"github.com/angelrdavila/muxon/harness/internal/provider"
)

func TestShortenedConversationComesBackForALargerWindow(t *testing.T) {
	rules := "Zorps are green. " + strings.Repeat("More about zorps. ", 500)
	whole := []provider.Message{{Role: "user", Content: "paint the zorp", Goal: true}}
	whole = append(whole, toolRound("read", rules)...)
	for range 6 {
		whole = append(whole, toolRound("search", strings.Repeat("y", 8000))...)
	}

	var short Shortened
	now := CompactHistory(whole, 4000, 32768, nil)
	short = short.Note(whole, now, 32768)
	if strings.Contains(joinContents(now), rules) {
		t.Fatal("nothing was taken out, so this test proves nothing")
	}
	more := toolRound("read", "NEW")
	now, whole = append(now, more...), append(whole, more...)
	next := CompactHistory(now, 100, 32768, nil)
	short = short.Note(now, next, 32768)
	now = append(next, provider.Message{Role: "user", Content: "go on"})
	whole = append(whole, provider.Message{Role: "user", Content: "go on"})

	for _, window := range []int{0, 16384, 32768} {
		if got, ok := short.Restore(now, window); ok || !reflect.DeepEqual(got, now) {
			t.Errorf("a window of %d gets %d messages, %t, want the short ones", window, len(got), ok)
		}
	}
	got, ok := short.Restore(now, 131072)
	if !ok || !reflect.DeepEqual(got, whole) {
		t.Fatalf("a larger window gets %d messages, %t, want all %d as they were", len(got), ok, len(whole))
	}

	past := short.Past()
	if got, _ := past.Restore(now, 131072); got[0].Goal {
		t.Error("the goal of an earlier turn still counts as the present one")
	}
	if got, _ := short.Restore(now, 131072); !got[0].Goal {
		t.Error("Past() changed what it was called on")
	}
	if got, ok := (Shortened{}).Restore(now, 131072); ok || len(got) != len(now) {
		t.Errorf("a conversation that is whole was changed: %d messages, %t", len(got), ok)
	}
}

func TestCompactSaysWhatIsMissing(t *testing.T) {
	head := strings.Repeat("The same start of every file. ", 10)
	var msgs []provider.Message
	msgs = append(msgs, toolRound("read", head+"first")...)
	msgs = append(msgs, toolRound("read", head+"second")...)
	msgs = append(msgs, toolRound("read", head+"first")...)
	msgs = append(msgs, toolRound("read", "tiny")...)
	msgs = append(msgs, toolRound("read", head+strings.Repeat("z", 6000))...)
	msgs = append(msgs, toolRound("read", "ONE")...)
	msgs = append(msgs, toolRound("read", "TWO")...)

	out := CompactHistory(msgs, 3000, 32768, nil)
	for i, want := range map[int]string{1: head + "first", 3: head + "second", 5: repeated, 7: "tiny"} {
		if out[i].Content != want {
			t.Errorf("result %d = %q, want %q", i/2+1, out[i].Content, want)
		}
	}
	if got := out[9].Content; !strings.HasPrefix(got, head) || !strings.HasSuffix(got, shortened) {
		t.Errorf("the long result is %q, want its start and a note", got)
	}

	out = CompactHistory(msgs, 700, 32768, nil)
	for i, want := range map[int]string{1: takenOut, 7: "tiny", 9: takenOut, 13: "TWO"} {
		if out[i].Content != want {
			t.Errorf("with less room, result %d = %q, want %q", i/2+1, out[i].Content, want)
		}
	}
}
