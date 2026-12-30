package ui

import (
	"fmt"
	"slices"
	"time"

	"github.com/wailsapp/wails/v3/pkg/fluidui"
)

const (
	// blankPage takes the place of a page that has to stop.
	blankPage = `<!doctype html><meta name="color-scheme" content="light dark">`
	// pageGap is how long blankPage stays before the next page. The window hands the content
	// of a view to the system once per frame, so without a gap the system can miss blankPage.
	pageGap = 100 * time.Millisecond
)

// webView is a web view of the system, which draws it above the window. It has the cookies
// of its pages. Its fields belong to the UI thread.
type webView struct {
	w *Window
	// name is the widget around the view.
	name    string
	visible *fluidui.Property[bool]
	// failed is told why a page does not load.
	failed func(error)

	// id is the widget of the view, or "" if there is none, and made counts them. The
	// pages may lead to origins.
	id      string
	made    int
	origins []string
	// loads counts what the view was told to show. resting is set while that is blankPage.
	loads   int
	resting bool
}

func newWebView(w *Window, name string, failed func(error)) *webView {
	return &webView{w: w, name: name, failed: failed, visible: fluidui.NewProperty(false)}
}

func (v *webView) element() fluidui.Element {
	return fluidui.FlexColumn().ID(v.name).Fluid().Grow(1).Basis(fluidui.Px(0)).MinHeight(fluidui.Px(0)).BindVisible(v.visible)
}

// open loads an address, also if it is there already. It keeps the cookies if the pages
// could lead to all of the origins before.
func (v *webView) open(address string, origins []string) {
	v.visible.Set(true)
	isNew := func(origin string) bool { return !slices.Contains(v.origins, origin) }
	if v.id == "" || slices.ContainsFunc(origins, isNew) {
		v.replace(address, origins)
		return
	}
	v.rest()
	load := v.loads
	time.AfterFunc(pageGap, func() {
		v.w.ui.Post(func() {
			if load == v.loads {
				v.resting = false
				v.fill(address, "")
			}
		})
	})
}

// leave ends the page and gives the room to another view.
func (v *webView) leave() {
	v.rest()
	v.visible.Set(false)
}

// rest ends the page, and keeps the view with its cookies for the next one. What the page
// still reports does not count.
func (v *webView) rest() {
	v.loads++
	v.resting = true
	v.fill("", blankPage)
}

func (v *webView) fill(address, html string) {
	if v.id != "" {
		v.w.report("Show the page", v.w.ui.SetSystemWebViewContent(v.id, address, html))
	}
}

// replace makes another view, because the sites that one may lead to can't be changed.
func (v *webView) replace(address string, origins []string) {
	v.remove()
	v.made++
	v.resting = false
	v.origins = origins
	id := fmt.Sprintf("%s-%d", v.name, v.made)
	err := v.w.ui.AddChildTree(v.name, fluidui.NewSystemWebView(fluidui.SystemWebViewProps{
		URL: address, JavaScript: true, AllowedOrigins: origins,
		OnError: func(err error) {
			v.w.ui.Post(func() {
				if id == v.id && !v.resting {
					v.failed(err)
				}
			})
		},
	}).ID(id).AccessibleName("Web page").Fluid().Grow(1).Basis(fluidui.Px(0)).MinHeight(fluidui.Px(0)))
	if err != nil {
		v.w.report("Show the page", err)
		return
	}
	v.id = id
}

// remove closes the view and forgets its cookies.
func (v *webView) remove() {
	v.loads++
	if v.id == "" {
		return
	}
	v.w.report("Close the page", v.w.ui.RemoveTree(v.id))
	forgetRemoved(v.w.ui)
	v.id = ""
}
