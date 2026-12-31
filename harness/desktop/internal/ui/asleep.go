package ui

import "github.com/wailsapp/wails/v3/pkg/fluidui"

// awakeNear is how far from what the user sees, in pixels, a message is before it goes to sleep.
const awakeNear = 400

// holderID is the ID of the element that holds a message in the list.
func holderID(id string) string { return id + "-holder" }

// hold puts content in the list as the message id.
func hold(id string, content fluidui.Element) fluidui.Element {
	return fluidui.FlexColumn(content).ID(holderID(id))
}

// rest puts messages to sleep that are far from what the user sees, and wakes those that come
// near. FluidUI measures, animates and describes every message for each frame, also those out of
// view, so scrolling gets slower with each one. A message that sleeps is an empty place of the
// same height. The one with the focus stays awake, because hiding it would take the focus away.
func (c *chatView) rest() {
	focused := c.focusedHolder()
	changed := false
	for _, shown := range c.shown {
		holder, ok := c.w.ui.Lookup(holderID(shown.id))
		if !ok || holder.Bounds.H == 0 {
			continue
		}
		away, ok := c.away(shown.id)
		asleep := ok && away > awakeNear && holder.ID != focused
		if asleep == shown.content.Hidden {
			continue
		}
		height := fluidui.Length{}
		if asleep {
			height = fluidui.Px(holder.Bounds.H)
		}
		holder.Flex.Height, shown.content.Hidden = height, asleep
		changed = true
	}
	if changed {
		c.w.ui.Post(func() {}) // The window lays out its content again after posted work.
	}
}

// focusedHolder is the ID of the element that holds the message with the focus, or empty.
func (c *chatView) focusedHolder() string {
	at, ok := c.w.ui.Lookup(c.w.ui.Focused())
	for ok && at.Parent != "messages::content" {
		at, ok = c.w.ui.Lookup(at.Parent)
	}
	if !ok {
		return ""
	}
	return at.ID
}

// away is how far a message is from what the user sees, in pixels. It is 0 in view, and unknown
// before the message is laid out.
func (c *chatView) away(id string) (float64, bool) {
	holder, ok := c.w.ui.Lookup(holderID(id))
	view, inUse := c.w.ui.Lookup("messages::viewport")
	if !ok || !inUse {
		return 0, false
	}
	at, _ := c.w.ui.PartBounds(holder.ID, fluidui.Rect{H: holder.Bounds.H})
	seen, _ := c.w.ui.PartBounds(view.ID, fluidui.Rect{H: view.Bounds.H})
	return max(0, seen.Y-at.Y-at.H, at.Y-seen.Y-seen.H), true
}
