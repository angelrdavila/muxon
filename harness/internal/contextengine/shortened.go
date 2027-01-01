package contextengine

import (
	"slices"

	"github.com/angelrdavila/muxon/harness/internal/provider"
)

// Shortened is what compaction took out of a conversation, so that a model with a larger
// context window can have it back. The zero value belongs to a conversation that is whole.
type Shortened struct {
	// full is what the first kept messages of the conversation were made from.
	full []provider.Message
	kept int
	// window is the context window that the conversation was shortened for last.
	window int
}

// Note records that compaction turned the conversation before into after, for a model with a
// context window of that size.
func (s Shortened) Note(before, after []provider.Message, window int) Shortened {
	return Shortened{full: s.whole(before), kept: len(after), window: window}
}

// Restore returns the whole conversation if the model has a larger context window than the one
// that msgs was shortened for, and reports whether it did. Messages may have been added to
// msgs since then.
func (s Shortened) Restore(msgs []provider.Message, window int) ([]provider.Message, bool) {
	if s.kept == 0 || window <= s.window || s.kept > len(msgs) {
		return msgs, false
	}
	return s.whole(msgs), true
}

// Past returns s for the next goal, in which no message is the present goal any more.
func (s Shortened) Past() Shortened {
	s.full = slices.Clone(s.full)
	for i := range s.full {
		s.full[i].Goal = false
	}
	return s
}

func (s Shortened) whole(msgs []provider.Message) []provider.Message {
	return slices.Concat(s.full, msgs[min(s.kept, len(msgs)):])
}
