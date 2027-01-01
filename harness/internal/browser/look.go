package browser

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/chromedp/cdproto/accessibility"
	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/dom"
	"github.com/chromedp/cdproto/domdebugger"
	"github.com/chromedp/cdproto/page"
	"github.com/chromedp/cdproto/runtime"
	"github.com/chromedp/cdproto/target"
)

const (
	// lookLimit bounds reading a page, and frameLimit reading a frame in it.
	lookLimit  = 20 * time.Second
	frameLimit = 8 * time.Second
	// maxPointed is how many elements get a reference only because they show the hand of
	// a link.
	maxPointed = 1000
	// maxTrees is how many shadow trees of a document are searched for listeners.
	maxTrees = 1000
)

var errSlow = fmt.Errorf("the page is too large or too busy to be read within %s", lookLimit)

// acting are the events for which a page listens when an element can be used.
var acting = set("click", "mousedown", "mouseup", "pointerdown", "pointerup", "touchstart", "touchend",
	"keydown", "keyup", "keypress")

// look reads the page of a tab with the frames in it.
func (a *action) look(t sight, r *refs) (*outline, error) {
	if t.coming != "" || !t.ready {
		return nil, errComing
	}
	ctx, cancel := context.WithTimeoutCause(a.ctx, lookLimit, errSlow)
	defer cancel()
	docs, err := a.documents(ctx, t)
	if err != nil {
		return nil, a.explain(err)
	}
	var readers sync.WaitGroup
	for _, d := range docs {
		readers.Go(func() { a.read(ctx, d) })
	}
	readers.Wait()
	main := docs[0]
	if main.err != nil {
		return nil, a.explain(main.err)
	}
	assemble(docs)
	return newOutline(main, r), nil
}

// explain returns why a call failed, without the names of the protocol where it can.
func (a *action) explain(err error) error {
	switch {
	case a.ctx.Err() != nil:
		return context.Cause(a.ctx)
	case a.e.over():
		return errEnded
	case errors.Is(err, errSlow):
		return errSlow
	}
	return fmt.Errorf("the page could not be read: %w", err)
}

// documents returns the document of a tab, and after it the ones of its frames.
func (a *action) documents(ctx context.Context, t sight) ([]*document, error) {
	type asked struct {
		session target.SessionID
		parent  target.SessionID
		worlds  map[cdp.FrameID]runtime.ExecutionContextID
		tree    pending[page.GetFrameTreeResult]
	}
	var sessions []asked
	a.e.mu.Lock()
	for _, s := range a.e.sessions {
		if s.tab == nil || s.tab.id != t.id || s.kind != "page" && s.kind != "iframe" {
			continue
		}
		worlds := map[cdp.FrameID]runtime.ExecutionContextID{}
		for frame, p := range s.worlds {
			worlds[frame] = p.id
		}
		sessions = append(sessions, asked{s.id, s.parent, worlds, send(a.e.conn, s.id, page.GetFrameTree, cdp.Empty{})})
	}
	a.e.mu.Unlock()
	docs := make([]*document, 1, len(sessions))
	framed, cancel := context.WithTimeoutCause(ctx, frameLimit, errSlow)
	defer cancel()
	for _, s := range sessions {
		limited := framed
		if s.session == t.session {
			limited = ctx
		}
		answer, err := s.tree.wait(limited)
		if err != nil {
			if s.session == t.session {
				return nil, err
			}
			// The element that shows the frame says that it can't be read.
			continue
		}
		found := flatten(answer.FrameTree, s.session)
		for _, d := range found {
			d.world, d.holder = s.worlds[d.frame], s.session
		}
		found[0].holder = s.parent
		if s.session == t.session {
			docs[0] = found[0]
			found = found[1:]
		}
		docs = append(docs, found...)
	}
	if docs[0] == nil {
		return nil, errGone
	}
	docs[0].holder = ""
	return docs, nil
}

func flatten(tree *page.FrameTree, session target.SessionID) []*document {
	docs := []*document{{
		frame: tree.Frame.ID, loader: tree.Frame.LoaderID, url: tree.Frame.URL, session: session,
		frames: map[cdp.BackendNodeID]*document{},
	}}
	for _, child := range tree.ChildFrames {
		docs = append(docs, flatten(child, session)...)
	}
	return docs
}

// assemble hangs each document under the element that shows it.
func assemble(docs []*document) {
	type element struct {
		session target.SessionID
		node    cdp.BackendNodeID
	}
	holders := map[element]*document{}
	for _, d := range docs {
		for _, n := range d.nodes {
			holders[element{d.session, n.BackendDOMNodeID}] = d
		}
	}
	for _, d := range docs[1:] {
		if holder := holders[element{d.holder, d.owner}]; holder != nil && d.owner != 0 {
			d.parent = holder
			holder.frames[d.owner] = d
		}
	}
}

// read takes in the content of a document.
func (a *action) read(ctx context.Context, d *document) {
	if d.holder != "" {
		limited, cancel := context.WithTimeoutCause(ctx, frameLimit, errSlow)
		defer cancel()
		ctx = limited
		if owner, err := call(ctx, a.e.conn, d.holder, dom.GetFrameOwner, dom.GetFrameOwnerParams{FrameID: d.frame}); err == nil {
			d.owner = owner.BackendNodeID
		}
	}
	tree := send(a.e.conn, d.session, accessibility.GetFullAXTree, accessibility.GetFullAXTreeParams{FrameID: d.frame})
	if d.world != 0 {
		d.listening = a.listening(ctx, d)
		d.pointed = a.pointed(ctx, d)
		send(a.e.conn, d.session, runtime.ReleaseObjectGroup, runtime.ReleaseObjectGroupParams{ObjectGroup: d.objects()})
	}
	answer, err := tree.wait(ctx)
	d.nodes, d.err = answer.Nodes, err
}

// objects names what is held on to while the document is read.
func (d *document) objects() string { return "muxon " + string(d.frame) }

// evaluate returns an object of the world of page.js.
func (a *action) evaluate(ctx context.Context, d *document, expression string) (runtime.RemoteObjectID, bool) {
	answer, err := call(ctx, a.e.conn, d.session, runtime.Evaluate, runtime.EvaluateParams{
		Expression: expression, ContextID: d.world, ObjectGroup: d.objects(),
	})
	if err != nil || answer.Result == nil || answer.ExceptionDetails != nil {
		return "", false
	}
	return answer.Result.ObjectID, answer.Result.ObjectID != ""
}

// objectsIn returns the things in a list of the world of page.js.
func (a *action) objectsIn(ctx context.Context, d *document, expression string) []runtime.RemoteObjectID {
	object, ok := a.evaluate(ctx, d, expression)
	if !ok {
		return nil
	}
	list, err := call(ctx, a.e.conn, d.session, runtime.GetProperties, runtime.GetPropertiesParams{
		ObjectID: object, OwnProperties: yes(),
	})
	if err != nil {
		return nil
	}
	var found []runtime.RemoteObjectID
	for _, item := range list.Result {
		if item.Enumerable && item.Value != nil && item.Value.ObjectID != "" {
			found = append(found, item.Value.ObjectID)
		}
	}
	return found
}

// listening returns the elements of a document with a listener for a click or a key.
//
// With Pierce, Chrome would find them in one call, but Chrome 159 then crashes the page the
// next time that it frees memory. Without it, Chrome leaves out shadow trees, and listeners of
// another world than the one that the object is from. So each tree is asked for on its own, as
// an object of the page's world.
func (a *action) listening(ctx context.Context, d *document) map[cdp.BackendNodeID]bool {
	var trees []pending[dom.DescribeNodeResult]
	for _, root := range a.objectsIn(ctx, d, fmt.Sprintf("muxon.trees().slice(0, %d)", maxTrees)) {
		trees = append(trees, send(a.e.conn, d.session, dom.DescribeNode, dom.DescribeNodeParams{ObjectID: root}))
	}
	var roots []pending[dom.ResolveNodeResult]
	for _, p := range trees {
		if answer, err := p.wait(ctx); err == nil && answer.Node != nil {
			roots = append(roots, send(a.e.conn, d.session, dom.ResolveNode, dom.ResolveNodeParams{
				BackendNodeID: answer.Node.BackendNodeID, ObjectGroup: d.objects(),
			}))
		}
	}
	whole := int64(-1)
	var asked []pending[domdebugger.GetEventListenersResult]
	for _, p := range roots {
		if answer, err := p.wait(ctx); err == nil && answer.Object != nil {
			asked = append(asked, send(a.e.conn, d.session, domdebugger.GetEventListeners, domdebugger.GetEventListenersParams{
				ObjectID: answer.Object.ObjectID, Depth: &whole,
			}))
		}
	}
	found := map[cdp.BackendNodeID]bool{}
	for _, p := range asked {
		answer, err := p.wait(ctx)
		if err != nil {
			continue
		}
		for _, l := range answer.Listeners {
			if acting[l.Type] {
				found[l.BackendNodeID] = true
			}
		}
	}
	return found
}

// pointed returns the elements that show the hand of a link for no other reason than
// that they can be clicked.
func (a *action) pointed(ctx context.Context, d *document) map[cdp.BackendNodeID]bool {
	var asked []pending[dom.DescribeNodeResult]
	for _, el := range a.objectsIn(ctx, d, fmt.Sprintf("muxon.pointers().slice(0, %d)", maxPointed)) {
		asked = append(asked, send(a.e.conn, d.session, dom.DescribeNode, dom.DescribeNodeParams{ObjectID: el}))
	}
	found := map[cdp.BackendNodeID]bool{}
	for _, p := range asked {
		if answer, err := p.wait(ctx); err == nil && answer.Node != nil {
			found[answer.Node.BackendNodeID] = true
		}
	}
	return found
}
