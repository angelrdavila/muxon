package director

import (
	"strings"

	"github.com/angelrdavila/muxon/harness/internal/provider"
)

// liveReply passes the pieces of one model call to show. The second function ends
// the reply: what was shown is dropped, because the complete text follows if there
// is one.
func liveReply(show func(provider.Delta)) (func(provider.Delta), func()) {
	if show == nil {
		return nil, func() {}
	}
	var start string
	shown, asText := false, false
	pass := func(d provider.Delta) {
		if d.Reset {
			start, asText = "", false
		}
		if !asText && d.Text != "" {
			start = strings.TrimLeft(start+d.Text, " \t\r\n")
			d.Text = ""
			if start != "" && visibleAssistantText(start) != "" {
				asText, d.Text = true, start
			}
		}
		if d != (provider.Delta{}) {
			shown = !d.Reset
			show(d)
		}
	}
	return pass, func() {
		if shown {
			show(provider.Delta{Reset: true})
		}
	}
}
