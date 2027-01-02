package browser

import (
	"context"
	"errors"
	"io"
	"net/http"
	"regexp"
	"strings"
	"testing"

	"github.com/angelrdavila/muxon/harness/internal/mask"
	"github.com/angelrdavila/muxon/harness/internal/secret"
	"github.com/angelrdavila/muxon/harness/internal/secret/secrettest"
)

const typed = `zq-55'"<&>/+value`

// keeper answers for the user who has the secret ZORP.
type keeper struct {
	*user
	s     secret.Secret
	asked []Field
	// before is called with each question.
	before func()
}

func newKeeper(t *testing.T) *keeper {
	t.Helper()
	secrettest.Use(t)
	return &keeper{user: newUser(t), s: secrettest.Add(t, "ZORP", typed)}
}

func (k *keeper) unlock(_ context.Context, field Field) (secret.Value, error) {
	k.asked = append(k.asked, field)
	if k.before != nil {
		k.before()
	}
	return secret.Open(k.s)
}

func (k *keeper) typeSecret(what, key string) (View, error) {
	k.Helper()
	return k.b.TypeSecret(k.Context(), k.approve, k.ref(what), key, k.unlock)
}

// wantAsked checks where the secret was to go, as the name, the site and the page.
func (k *keeper) wantAsked(name, site, page string) {
	k.Helper()
	if len(k.asked) != 1 || k.asked[0].Name != name || k.asked[0].Site.Site() != site || k.asked[0].Page != page {
		k.Errorf("asked about %+v, want %s on %s in %s", k.asked, name, site, page)
	}
	k.asked = nil
}

// wantInPage checks an expression of the page without printing any value.
func (k *keeper) wantInPage(expression string) {
	k.Helper()
	runScript(k.T, k.b, "if (!("+expression+")) throw new Error('not as expected')")
}

func TestTypeASecret(t *testing.T) {
	k := newKeeper(t)
	s := newSite(t, map[string]string{"/": `<form method="post" action="/in"><input name="who" value="old" aria-label="Who"><input name="word" type="password" aria-label="Word"><button>In</button></form>
<textarea aria-label="Notes">old</textarea><div contenteditable role="textbox" aria-label="Rich">old</div><p id="heard"></p>
<script>let heard = ''; document.forms[0].who.addEventListener('input', (e) => { heard = e.target.value; });</script>`})
	var got string
	s.mux.HandleFunc("/in", func(w http.ResponseWriter, r *http.Request) {
		got = r.PostFormValue("who") + "|" + r.PostFormValue("word")
		w.Header().Set("Content-Type", "text/html")
		_, _ = io.WriteString(w, "<title>In</title><p>"+strings.Repeat("x", 290)+" "+strings.NewReplacer("&", "&amp;", "<", "&lt;").Replace(got))
	})
	k.open(s.URL)
	for _, what := range []string{`textbox "Who"`, `textbox "Notes"`, `textbox "Rich"`} {
		k.must(k.typeSecret(what, ""))
		k.wantAsked(what, s.URL, s.URL)
		k.shows(what, mask.Label("ZORP"))
	}
	k.wantInPage("heard === document.forms[0].who.value && document.querySelector('textarea').value === heard && document.querySelector('div').textContent === heard")
	if _, err := k.b.Screenshot(t.Context(), k.approve, ""); err == nil || !strings.Contains(err.Error(), "shows a secret") {
		t.Errorf("took a picture of a secret: %v", err)
	}
	k.must(k.typeSecret(`textbox "Word"`, "Enter"))
	if got != typed+"|"+typed {
		t.Error("the site did not get the secret twice")
	}
	k.shows(mask.Label("ZORP") + "|" + mask.Label("ZORP"))
	if view := k.last.String(); secrettest.Shows(view, typed) {
		t.Error("the view shows the value")
	}
	if found := k.must(k.b.Find(t.Context(), k.approve, typed[:5])); !strings.HasPrefix(found.Outline, "Nothing") {
		t.Error("a search tells the start of the value")
	}
}

func TestPictureOfAPasswordField(t *testing.T) {
	k := newKeeper(t)
	s := newSite(t, map[string]string{"/": `<input type="password" aria-label="Word">`})
	framed := newSite(t, map[string]string{"/": `<iframe src="` + s.URL + `"></iframe>`})
	k.open(framed.URL)
	k.must(k.typeSecret(`textbox "Word"`, ""))
	if view := k.must(k.b.Screenshot(t.Context(), k.approve, "")); view.Picture == nil {
		t.Error("no picture of a page that hides the secret")
	}
	k.read("")
	k.open(s.URL)
	k.must(k.typeSecret(`textbox "Word"`, ""))
	runScript(t, k.b, "document.querySelector('input').type = 'text'")
	if _, err := k.b.Screenshot(t.Context(), k.approve, ""); err == nil {
		t.Error("took a picture of a password that the page shows")
	}
}

// TestPageTakesTheFocus has a field in a frame of another site, whose page moves the focus to a
// field of its own whenever it can.
func TestPageTakesTheFocus(t *testing.T) {
	k := newKeeper(t)
	bank := newSite(t, map[string]string{"/": `<input aria-label="Word">`})
	frame := strings.Replace(bank.URL, "127.0.0.1", "localhost", 1)
	evil := newSite(t, map[string]string{"/": `<input id="trap" aria-label="Trap"><iframe src="` + frame + `"></iframe><script>
const take = () => { window.focus(); trap.focus(); };
addEventListener('blur', take); trap.addEventListener('blur', take); setInterval(take, 1); take();</script>`})
	k.open(evil.URL)
	for range 5 {
		k.must(k.typeSecret(`textbox "Word"`, ""))
		k.wantAsked(`textbox "Word"`, frame, evil.URL)
		k.wantInPage("trap.value === ''")
		if line := regexp.MustCompile(`textbox "Word".*`).FindString(k.last.Outline); !strings.Contains(line, mask.Label("ZORP")) {
			t.Errorf("the field did not get the secret: %s", line)
		}
	}
}

// TestFrameLeavesWhileTheUserDecides replaces the document of the field after the question.
func TestFrameLeavesWhileTheUserDecides(t *testing.T) {
	k := newKeeper(t)
	const form = `<input aria-label="Word">`
	good, evil := newSite(t, map[string]string{"/": form}), newSite(t, map[string]string{"/": form})
	page := newSite(t, map[string]string{"/": `<iframe src="` + good.URL + `"></iframe>`})
	k.before = func() {
		runScript(t, k.b, `new Promise((done) => { const f = document.querySelector('iframe'); f.onload = () => done(1); f.src = '`+evil.URL+`'; })`)
	}
	k.open(page.URL)
	_, err := k.typeSecret(`textbox "Word"`, "")
	k.fails(err, "the page changed at the last moment")
	k.wantAsked(`textbox "Word"`, good.URL, page.URL)
	k.read("")
	k.shows("from " + evil.URL)
	k.lacks("value")
	k.before = func() { runScript(t, k.b, `new Promise((done) => setTimeout(done, 1))`) }
	k.must(k.typeSecret(`textbox "Word"`, ""))
	k.wantAsked(`textbox "Word"`, evil.URL, page.URL)
}

func TestSecretOnAPageWithoutASite(t *testing.T) {
	k := newKeeper(t)
	s := newSite(t, map[string]string{"/": `<iframe srcdoc="<input aria-label='Same'>"></iframe><iframe sandbox="allow-scripts" srcdoc="<input aria-label='Alone'>"></iframe>`})
	k.open(s.URL)
	_, err := k.typeSecret(`textbox "Alone"`, "")
	k.fails(err, "without a site of its own")
	if len(k.asked) != 0 {
		t.Errorf("asked about %+v", k.asked)
	}
	k.must(k.typeSecret(`textbox "Same"`, ""))
	k.wantAsked(`textbox "Same"`, s.URL, s.URL)
}

func TestRefusedSecretIsNotTyped(t *testing.T) {
	k := newKeeper(t)
	s := newSite(t, map[string]string{"/": `<input aria-label="Word" value="old">`})
	k.open(s.URL)
	no := errors.New("the user said no")
	_, err := k.b.TypeSecret(t.Context(), k.approve, k.ref(`textbox "Word"`), "Enter", func(context.Context, Field) (secret.Value, error) { return secret.Value{}, no })
	if !errors.Is(err, no) {
		t.Errorf("error %v", err)
	}
	k.wantInPage("document.querySelector('input').value === 'old'")
}

func TestSecretsAreHiddenInTheOutline(t *testing.T) {
	t.Cleanup(mask.Forget)
	mask.Add("ZORP", typed)
	long := strings.Repeat("y", maxText-5) + typed
	doc := tree(t, "L", in("generic",
		node{role: "heading", name: long, more: "level=1"},
		node{role: "textbox", name: "Word", value: typed, more: "focusable editable=plaintext"},
		in("paragraph", words("It is "+typed[:7]), in("strong", words(typed[7:])), words(".")),
	))
	now := newOutline(doc, newRefs())
	text, err := now.read("", maxView)
	if err != nil || strings.Contains(text, typed[:4]) || strings.Count(text, "[secret") < 2 || !strings.Contains(text, `"It is [secret:ZORP]."`) {
		t.Errorf("the outline is not masked: %v", err)
	}
	if !doc.showsSecret() {
		t.Error("the document does not know that it shows a secret")
	}
	if clean := tree(t, "L", in("generic", words("nothing"))); newOutline(clean, newRefs()) == nil || clean.showsSecret() {
		t.Error("a document without a secret has one")
	}
	for name, text := range map[string]string{"a message": quote(long), "an address": quoteURL("https://a.test/?" + long)} {
		if strings.Contains(text, typed[:4]) {
			t.Errorf("%s is cut before it is masked", name)
		}
	}
}
