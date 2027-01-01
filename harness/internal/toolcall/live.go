package toolcall

import (
	"strings"

	"github.com/angelrdavila/muxon/harness/internal/provider"
)

// liveReply passes on the pieces of a reply without what is not meant to be read:
// thinking tags become reasoning, and a call that the model writes as text becomes
// the name of its tool.
type liveReply struct {
	show func(provider.Delta)
	// text is false when the whole text of the reply is a tool call.
	text bool
	// tool is the tool of that call, once it is known.
	tool string

	thinking bool
	held     string
}

func (l *liveReply) delta(d provider.Delta) {
	if d.Reset {
		l.thinking, l.held = false, ""
		l.show(d)
		if l.tool != "" {
			l.show(provider.Delta{Tool: l.tool})
		}
		return
	}
	text, reasoning := l.split(d.Text)
	d.Reasoning += reasoning
	d.Text = ""
	if l.text {
		d.Text = text
	}
	if d != (provider.Delta{}) {
		l.show(d)
	}
}

// split separates thinking from text. It holds back the end of a piece that may be
// the start of a tag.
func (l *liveReply) split(piece string) (text, reasoning string) {
	rest := l.held + piece
	l.held = ""
	for rest != "" {
		tag, out := thinkOpen, &text
		if l.thinking {
			tag, out = thinkClose, &reasoning
		}
		before, after, found := strings.Cut(rest, tag)
		if !found {
			cut := len(rest) - tagStart(rest, tag)
			*out += rest[:cut]
			l.held = rest[cut:]
			return text, reasoning
		}
		*out += before
		l.thinking = !l.thinking
		rest = after
	}
	return text, reasoning
}

// tagStart is the length of the longest end of s that tag starts with.
func tagStart(s, tag string) int {
	for n := min(len(s), len(tag)-1); n > 0; n-- {
		if strings.HasSuffix(s, tag[:n]) {
			return n
		}
	}
	return 0
}
