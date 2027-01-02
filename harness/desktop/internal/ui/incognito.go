package ui

import (
	"errors"
	"slices"
	"strings"

	"github.com/wailsapp/wails/v3/pkg/fluidui"
	"github.com/wailsapp/wails/v3/pkg/fluidui/lucide"

	"github.com/angelrdavila/muxon/harness/desktop/internal/state"
	"github.com/angelrdavila/muxon/harness/internal/app"
)

const (
	// incognitoIcon marks an incognito chat everywhere.
	incognitoIcon = "hat-glasses"
	newIncognito  = "New incognito chat"
)

// newIncognito shows a fresh incognito chat, which is the open one if nothing happened there yet.
func (w *Window) newIncognito() {
	for _, l := range w.incognito() {
		if l.isNew() && (l.view() != nil || l.draft == "" && len(l.pictures) == 0) {
			w.goBack(l)
			return
		}
	}
	w.load(target{incognito: true}, nil)
}

// incognito returns the incognito chats that are open. They stay open until the user closes them,
// because nothing brings them back.
func (w *Window) incognito() []*liveSession {
	return slices.DeleteFunc(slices.Clone(w.live), func(l *liveSession) bool { return !l.session.Incognito() })
}

// incognitoRows are the lines of the open incognito chats, at the top of the list.
func (v *projectsView) incognitoRows() []fluidui.Element {
	var rows []fluidui.Element
	for _, chat := range v.shown.incognito {
		rows = append(rows, v.incognitoRow(chat))
	}
	return rows
}

func (v *projectsView) incognitoRow(chat state.LiveSession) fluidui.Element {
	title := chat.Title
	if title == "" {
		title = newIncognito
	}
	name, variant := "Show the incognito chat: "+title, fluidui.Ghost
	if chat.Open {
		name, variant = "The open incognito chat: "+title, fluidui.Secondary
	}
	after := []float64{menuWidth}
	look, active := activityLooks[chat.Activity]
	if active {
		name += ", which " + look.says
		after = append(after, dotWidth)
	}
	on := target{folder: chat.Folder, session: chat.ID}
	withChat := func(do func(*liveSession)) func() {
		return func() {
			if l := v.w.find(on); l != nil {
				do(l)
			}
		}
	}
	open := fluidui.Button(title).Icon(incognitoIcon).ID("incognito-chat-" + chat.ID).AccessibleName(name).
		WithTooltip("Incognito: " + title).WithTooltipOptions(besideRow(after...)).
		Variant(variant).Small().Weight(400).Grow(1).Basis(fluidui.Px(0)).OnClick(withChat(v.w.goBack))
	open.Widget.LabelStart = true
	row := fluidui.FlexRow(open)
	if active {
		row = row.WithChildren(look.dot("incognito-activity-" + chat.ID))
	}
	return row.WithChildren(
		fluidui.Button("").Icon("x").ID("incognito-close-" + chat.ID).AccessibleName("Close the incognito chat: " + title).
			WithTooltip("Close and delete").WithTooltipOptions(besideRow()).Variant(fluidui.Ghost).Small().Width(fluidui.Px(menuWidth)).NoShrink().
			OnClick(withChat(v.w.closeIncognito)),
	).Align(fluidui.AlignCenter).Gap(rowGap).NoShrink()
}

// incognitoNote marks an incognito chat above its conversation, for as long as it is open.
func (c *chatView) incognitoNote() fluidui.Element {
	return fluidui.FlexRow(
		fluidui.NewIcon(lucide.HatGlasses, fluidui.IconOptions{}).Width(fluidui.Px(18)).Height(fluidui.Px(18)).NoShrink(),
		fluidui.Text("Incognito").FontSize(13).Weight(600).NoShrink(),
		fluidui.Text("muxon deletes this chat and its files when you close it.").FontSize(13).Muted().Grow(1).Basis(fluidui.Px(0)),
		fluidui.Button("Close").Icon("x").ID("incognito-close").AccessibleName("Close this incognito chat").Variant(fluidui.Outline).Small().NoShrink().
			OnClick(func() { c.w.closeIncognito(c.liveSession) }),
	).ID("incognito-note").NoShrink().Gap(12).Align(fluidui.AlignCenter).Padding(8, 16, 8, 16).
		Background(fluidui.Paint{Theme: fluidui.ColorMuted})
}

// closeIncognito closes an incognito chat. It asks first if that deletes files or stops something.
func (w *Window) closeIncognito(l *liveSession) {
	w.closing.Go(func() {
		lost := l.session.Closing(w.ctx)
		w.ui.Post(func() {
			if l.over {
				return
			}
			text, agree := []string{}, "Delete and close"
			if lost != "" {
				text = append(text, lost)
			}
			if l.session.Running() {
				text, agree = append(text, "muxon still works on a goal in this chat. Closing it stops the goal."), "Stop and close"
			}
			if processes := l.processNames(); len(processes) > 0 {
				text, agree = append(text, "Closing it stops what runs in the background: "+strings.Join(processes, ", ")), "Stop and close"
			}
			if len(text) == 0 {
				w.endIncognito(l)
				return
			}
			w.ask("Close this incognito chat?", strings.Join(text, "\n\n"),
				choice{label: "Keep it open"}, choice{label: agree, variant: fluidui.Destructive, do: func() { w.endIncognito(l) }})
		})
	})
}

// endIncognito deletes an incognito chat. If it is on the screen, the session that was there
// before takes its place.
func (w *Window) endIncognito(l *liveSession) {
	if l.over {
		return
	}
	l.ending = true
	if l.view() == nil {
		w.end(l, nil)
		w.ui.Post(w.projects.refresh)
		return
	}
	others := slices.DeleteFunc(slices.Clone(w.live), func(other *liveSession) bool { return other == l })
	if len(others) > 0 {
		w.goBack(others[len(others)-1])
		return
	}
	w.closeChat()
}

// reportLeft tells the user what is left of an incognito chat that was closed. It does not go to
// the log, because the names of files can say what the chat was about.
func (w *Window) reportLeft(l *liveSession) {
	if left := l.session.Left(); left != nil {
		w.ui.ReportError("Delete the incognito chat", errors.Join(errors.New("muxon tries again when it starts the next time"), left))
	}
}

// mayClose reports whether the app can close at once. If an incognito chat is open, the answer is
// no, and [Window.askToQuit] looks for what the user would lose. It is safe on any goroutine.
func (w *Window) mayClose() bool {
	return w.agreed.Load() || !app.IncognitoOpen() || !w.ui.Post(w.askToQuit)
}

// askToQuit ends the app, or asks first when that deletes files of an incognito chat.
func (w *Window) askToQuit() {
	chats := w.incognito()
	w.closing.Go(func() {
		var lost []string
		for _, l := range chats {
			if text := l.session.Closing(w.ctx); text != "" {
				lost = append(lost, text)
			}
		}
		quit := func() {
			w.agreed.Store(true)
			go w.quit()
		}
		w.ui.Post(func() {
			if len(lost) == 0 {
				quit()
				return
			}
			w.ask("Close muxon?", strings.Join(lost, "\n\n"),
				choice{label: "Keep muxon open"}, choice{label: "Delete and close", variant: fluidui.Destructive, do: quit})
		})
	})
}
