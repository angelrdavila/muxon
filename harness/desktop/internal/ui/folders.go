package ui

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"time"

	"github.com/wailsapp/wails/v3/pkg/fluidui"

	"github.com/angelrdavila/muxon/harness/desktop/internal/recent"
	"github.com/angelrdavila/muxon/harness/internal/app"
	"github.com/angelrdavila/muxon/harness/internal/reach"
)

// Nothing on the UI thread may touch the folder of a project, because that can take a minute when
// its drive does not answer. What the window shows comes from what [reach] remembers, and
// [projectsView.look] brings that up to date. The tests with the tag uithread check this.

// closePatience is how long the window waits at the end for work in a folder that can't be reached.
const closePatience = 2 * reach.Patience

// lookAgain is how long after an answer the window looks again at folders that can't be reached,
// so that they work again by themselves.
const lookAgain = 10 * time.Second

// folderNote says why a project can't be used now, or is empty.
func folderNote(folder string) string {
	switch known, _ := reach.Last(folder); {
	case known.Usable():
		return ""
	case known.Missing && !known.Late:
		return "The folder is not there"
	default:
		return "Can't be reached now"
	}
}

// folderRow is the line with the [folderNote] of a project.
func folderRow(i int, note string) fluidui.Element {
	return fluidui.Text(note).ID(fmt.Sprintf("folder-note-%d", i)).FontSize(13).Muted().Fluid().Padding(4, 0, 4, 34)
}

// folderNotes are the notes of all projects that have one.
func (v *projectsView) folderNotes() map[string]string {
	notes := map[string]string{}
	for _, folder := range v.folders {
		if note := folderNote(folder); note != "" {
			notes[folder] = note
		}
	}
	return notes
}

// canRead reports whether the sessions of a project can be listed. They are stored under the path
// without links, so the first look at the folder comes before.
func canRead(folder string) bool {
	_, known := reach.Last(folder)
	return known || folderNote(folder) != ""
}

// used are the folders of the projects and of the open sessions. Those of chats without a project are
// in muxon's own folder.
func (v *projectsView) used() []string {
	folders := slices.Clone(v.folders)
	for _, l := range v.w.live {
		if l.session.NoProject() {
			continue
		}
		for _, folder := range []string{l.session.Project(), l.session.Workspace()} {
			if !slices.Contains(folders, folder) {
				folders = append(folders, folder)
			}
		}
	}
	return folders
}

// look finds out away from the UI thread what there is to know about folders, and then shows it.
// A folder at which somebody already looks gets no second look.
func (v *projectsView) look(folders ...string) {
	for _, folder := range folders {
		if v.looking[folder] || v.ctx.Err() != nil {
			continue
		}
		v.looking[folder] = true
		v.work.Go(func() {
			late := time.AfterFunc(reach.Patience+50*time.Millisecond, func() { v.w.ui.Post(v.learn) })
			defer late.Stop()
			if found, _ := reach.Look(v.ctx, folder); found.Usable() {
				if err := recent.Learn(); err != nil {
					slog.Error("remember the paths of the projects", "err", err)
				}
			}
			v.w.ui.Post(func() {
				delete(v.looking, folder)
				v.learn()
			})
		})
	}
}

// learn shows what is new about the folders, and looks later at those that can't be reached.
func (v *projectsView) learn() {
	if v.ctx.Err() != nil {
		return
	}
	now := map[string]string{}
	var away []string
	for _, folder := range v.used() {
		known, ok := reach.Last(folder)
		note := folderNote(folder)
		now[folder] = fmt.Sprint(ok, known.Repository, note, reach.Resolved(folder))
		if note != "" {
			away = append(away, folder)
		}
	}
	if len(away) > 0 && !v.waits {
		v.waits = true
		time.AfterFunc(v.recheck, func() {
			v.w.ui.Post(func() {
				v.waits = false
				v.look(slices.DeleteFunc(v.used(), func(folder string) bool { return folderNote(folder) == "" })...)
			})
		})
	}
	for folder, known := range now {
		if v.learned[folder] != known {
			v.learned = now
			v.list()
			if c := v.w.chat; c != nil {
				c.place.draw()
			}
			return
		}
	}
}

// knowing calls do once muxon knows which folder that is, by whatever name. It does not wait long
// for one that does not answer, and does nothing if the user opens something else by then.
func (w *Window) knowing(folder string, do func()) {
	if _, known := reach.Last(folder); known || len(w.live) == 0 || app.KnownNoProject(folder) || len(w.liveIn(folder)) > 0 {
		do()
		return
	}
	w.opening++
	number := w.opening
	w.closing.Go(func() {
		lookBriefly(w.ctx, folder)
		w.ui.Post(func() {
			if w.opening == number {
				do()
			}
		})
	})
}

// lookBriefly looks at a folder, but goes on without an answer after [reach.Patience].
func lookBriefly(ctx context.Context, folder string) {
	ctx, cancel := context.WithTimeout(ctx, reach.Patience)
	defer cancel()
	_, _ = reach.Look(ctx, folder)
}
