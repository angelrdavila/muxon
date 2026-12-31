package browser

import (
	"fmt"
	"html"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"
)

const lateLogin = `<!doctype html><title>Portal</title><div id="app"></div><script>
const app = document.getElementById('app');
const wait = (ms) => new Promise((done) => setTimeout(done, ms));
const add = (parent, tag, set) => parent.appendChild(Object.assign(document.createElement(tag), set));
const login = async () => {
  add(app, 'p', { textContent: 'Starting' });
  await wait(200);
  await fetch('/config');
  app.replaceChildren();
  add(app, 'h1', { textContent: 'Sign in' });
  const form = add(app, 'form', {});
  const state = {};
  for (const [name, type] of [['Email', 'email'], ['Password', 'password']]) {
    const label = add(form, 'label', { textContent: name });
    const field = add(label, 'input', { type });
    field.addEventListener('input', () => { state[name] = field.value; send.disabled = !state.Email || !state.Password; });
  }
  const send = add(form, 'button', { textContent: 'Continue', disabled: true });
  form.addEventListener('submit', async (event) => {
    event.preventDefault();
    send.disabled = true;
    const answer = await fetch('/session', { method: 'POST', body: JSON.stringify(state) });
    if (!answer.ok) { send.disabled = false; add(form, 'p', { role: 'alert', textContent: 'Wrong password' }); return; }
    history.pushState({}, '', '/home');
    app.replaceChildren();
    add(app, 'p', { textContent: 'Loading' });
    await wait(300);
    app.replaceChildren();
    add(app, 'h1', { textContent: 'Welcome ' + state.Email });
    add(app, 'button', { textContent: 'Sign out', onclick: login });
  });
};
login();
</script>`

// TestSignIn signs in on a page that a script builds late, with nothing but what the
// outlines say.
func TestSignIn(t *testing.T) {
	t.Parallel()
	u := newUser(t)
	s := newSite(t, map[string]string{"/": lateLogin})
	s.mux.HandleFunc("/config", func(http.ResponseWriter, *http.Request) { time.Sleep(200 * time.Millisecond) })
	s.mux.HandleFunc("/session", func(w http.ResponseWriter, r *http.Request) {
		body := make([]byte, 200)
		n, _ := r.Body.Read(body)
		if string(body[:n]) != `{"Email":"ada@example.com","Password":"s3cret"}` {
			w.WriteHeader(http.StatusUnauthorized)
		}
	})
	u.open(s.URL)
	u.shows(`Page: "Portal" — `+s.URL+"/", `heading "Sign in" (level 1)`, `button "Continue" [`+u.ref(`button "Continue"`)+"] disabled")
	u.lacks("Starting", "Note:")
	_, err := u.b.Click(t.Context(), anywhere, u.ref(`button "Continue"`))
	u.fails(err, `button "Continue" [`+u.ref(`button "Continue"`)+"] is disabled")
	u.typeIn(`textbox "Email"`, "ada@example.com", "")
	u.shows(`value "ada@example.com"`)
	u.typeIn(`textbox "Password"`, "wrong", "Enter")
	u.shows(`alert "Wrong password"`, "Errors since the last call:\n  request: POST "+s.URL+"/session failed with 401")
	u.typeIn(`textbox "Password"`, "s3cret", "")
	u.lacks("s3cret", "failed with 401")
	u.click(`button "Continue"`)
	u.shows(`heading "Welcome ada@example.com"`, s.URL+"/home")
	u.click(`button "Sign out"`)
	u.shows(`heading "Sign in"`)
}

const plainForm = `<!doctype html><title>Order</title><h1>Order</h1><form method="post" action="/order">
<p><label>Name <input name="name" value="old name"></label>
<p><label>Size <select name="size"><option value="s">Small<option value="l">Large, with <b>handles</b><option disabled>Huge</select></label>
<p><label><input type="checkbox" name="gift"> Gift</label>
<fieldset><legend>Speed</legend><label><input type="radio" name="speed" value="slow" checked> Slow</label><label><input type="radio" name="speed" value="fast"> Fast</label></fieldset>
<p><label>Day <input type="date" name="day"></label>
<p><label>Notes <textarea name="notes"></textarea></label>
<p><label>Photo <input type="file" name="photo"></label>
<p><button>Send</button></form>`

func TestPlainForm(t *testing.T) {
	t.Parallel()
	u := newUser(t)
	s := newSite(t, map[string]string{"/": plainForm})
	s.mux.HandleFunc("/order", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		w.Header().Set("Content-Type", "text/html")
		_, _ = fmt.Fprintf(w, "<title>Done</title><p>%s", html.EscapeString(r.PostForm.Encode()))
	})
	u.open(s.URL)
	u.typeIn(`textbox "Name"`, "Ada", "")
	u.must(u.b.Select(t.Context(), anywhere, u.ref(`combobox "Size"`), "large, with handles"))
	u.shows(`value "Large, with handles"`)
	u.click(`checkbox "Gift"`)
	u.shows(`checkbox "Gift" [` + u.ref(`checkbox "Gift"`) + "] checked")
	u.click(`radio "Fast"`)

	size, day := u.ref(`combobox "Size"`), u.ref(`date "Day"`)
	_, err := u.b.Select(t.Context(), anywhere, size, "Medium")
	u.fails(err, `has no such option. It has 3: "Small", "Large, with handles", "Huge"`)
	_, err = u.b.Select(t.Context(), anywhere, size, "Huge")
	u.fails(err, "it is disabled")
	_, err = u.b.Select(t.Context(), anywhere, u.ref(`textbox "Name"`), "Small")
	u.fails(err, "is not a list")
	_, err = u.b.Type(t.Context(), anywhere, day, "tomorrow", "")
	u.fails(err, "in the form 2026-01-31")
	_, err = u.b.Type(t.Context(), anywhere, u.ref(`button "Photo"`), "/etc/passwd", "")
	u.fails(err, "Choosing files is not possible")
	_, err = u.b.Type(t.Context(), anywhere, u.ref(`button "Send"`), "x", "")
	u.fails(err, "is not a field for text")
	u.must(u.b.Type(t.Context(), anywhere, day, "2026-12-29", ""))
	u.typeIn(`textbox "Notes"`, "one\ntwo", "")
	u.shows(`value "one\ntwo"`)
	u.typeIn(`textbox "Notes"`, "", "")
	u.lacks("one")
	u.typeIn(`textbox "Name"`, "Bea", "Enter")
	u.shows(`text "day=2026-12-29&gift=on&name=Bea&notes=&photo=&size=l&speed=fast"`)

	u.must(u.b.Back(t.Context(), anywhere))
	u.shows(`heading "Order"`)
	_, err = u.b.Back(t.Context(), anywhere)
	u.fails(err, "no page to go back to")
}

func TestKeys(t *testing.T) {
	t.Parallel()
	u := newUser(t)
	s := newSite(t, map[string]string{"/": `<input aria-label="Field"><ul id="log"></ul><script>
addEventListener('keydown', (e) => {
  const held = ['ctrlKey', 'altKey', 'metaKey', 'shiftKey'].filter((k) => e[k]).join(' ');
  log.append(Object.assign(document.createElement('li'), { textContent: [e.key, e.code, held, e.target.localName].join('/') }));
});</script>`})
	u.open(s.URL)
	field := u.ref(`textbox "Field"`)
	for _, press := range []struct{ ref, key, want string }{
		{"", "Escape", "Escape/Escape//body"},
		{field, "ArrowDown", "ArrowDown/ArrowDown//input"},
		{"", "ctrl+k", "k/KeyK/ctrlKey/input"},
		{"", "Control+Shift+K", "K/KeyK/ctrlKey shiftKey/input"},
		{"", "a", "a/KeyA//input"},
		{"", "Space", " /Space//input"},
		{"", "+", "+/Equal/shiftKey/input"},
	} {
		u.must(u.b.Press(t.Context(), anywhere, press.ref, press.key))
		u.shows(strings.TrimSpace(press.want))
	}
	u.shows(`value "a +"`)
	_, err := u.b.Press(t.Context(), anywhere, "", "Hyper+Q")
	u.fails(err, `"Hyper+Q" is not a key`)
}

// TestOldRefs changes a page behind the back of the caller.
func TestOldRefs(t *testing.T) {
	t.Parallel()
	u := newUser(t)
	s := newSite(t, map[string]string{"/": `<table id="list"></table><button id="same">Keep</button><p id="log"></p><script>
let people = ['Ada', 'Bea', 'Cleo'];
const draw = () => {
  while (list.rows.length > people.length) list.deleteRow(-1);
  while (list.rows.length < people.length) {
    const row = list.insertRow();
    row.insertCell();
    row.insertCell().innerHTML = '<button>Delete</button>';
    row.querySelector('button').onclick = () => { log.textContent += 'deleted ' + people[row.rowIndex] + '. '; };
  }
  people.forEach((name, i) => { list.rows[i].cells[0].textContent = name; });
};
draw();
same.onclick = () => { log.textContent += 'kept. '; };
</script>`, "/other": `<button>Other</button>`})
	u.open(s.URL)
	remove, keep := u.ref(`button "Delete"`), u.ref(`button "Keep"`)
	change := func(script string) {
		t.Helper()
		runScript(t, u.b, script)
	}
	change("people.shift(); draw()")
	_, err := u.b.Click(t.Context(), anywhere, remove)
	u.fails(err, "the page changed at "+remove)
	u.must(u.b.Click(t.Context(), anywhere, keep))
	u.shows(`"kept."`)
	u.click(`button "Delete"`)
	u.shows("deleted Bea.")

	change("same.replaceWith(same.cloneNode(true))")
	_, err = u.b.Click(t.Context(), anywhere, keep)
	u.fails(err, keep+" is no longer on the page")
	u.read("")
	keep = u.ref(`button "Keep"`)
	change("document.getElementById('same').textContent = 'Destroy'")
	_, err = u.b.Click(t.Context(), anywhere, keep)
	u.fails(err, "the page changed at "+keep)
	u.read("")
	keep = u.ref(`button "Destroy"`)
	change("document.getElementById('same').hidden = true")
	_, err = u.b.Click(t.Context(), anywhere, keep)
	u.fails(err, keep+" is no longer on the page")

	u.open(s.URL + "/other")
	for _, ref := range []string{keep, "e9999"} {
		_, err = u.b.Click(t.Context(), anywhere, ref)
		u.fails(err, ref+" is not on this page")
	}
	_, err = u.b.Click(t.Context(), anywhere, "#same")
	u.fails(err, `"#same" is not a reference`)
	if err := u.b.Stop(t.Context()); err != nil {
		t.Fatal(err)
	}
	old := u.ref(`button "Other"`)
	u.open(s.URL + "/other")
	_, err = u.b.Click(t.Context(), anywhere, old)
	u.fails(err, old+" is not on this page")
}

func TestClickOnlyWhatCanBeClicked(t *testing.T) {
	t.Parallel()
	u := newUser(t)
	s := newSite(t, map[string]string{"/": `<style>
#cover { position: absolute; left: 0; top: 0; width: 300px; height: 60px; background: #eee }
#under { position: absolute; left: 20px; top: 20px }
#none { position: absolute; top: 250px; display: inline-block; width: 0; height: 0; overflow: hidden }
#far { position: absolute; top: 5000px }
#box { opacity: 0; width: 1px; height: 1px; position: absolute; left: -100px }
#sneaky { position: absolute; top: 200px } #trap { position: absolute; top: 200px; width: 300px; height: 40px; display: none }
#moving { position: absolute; top: 300px; transition: left .4s; left: 0 }
</style><button id="under">Under</button><div id="cover">Cookies?</div><a id="none" href="/x">Nowhere</a>
<fieldset disabled style="margin-top: 100px"><button>Off</button></fieldset>
<button id="far" onclick="log.textContent += 'far '">Far</button>
<input type="checkbox" id="box" onchange="log.textContent += 'box '"><label for="box" style="position: absolute; top: 150px">Box</label>
<button id="sneaky" onmouseover="trap.style.display = 'block'">Sneaky</button><div id="trap" onclick="log.textContent += 'trapped '">Trap</div>
<button id="moving" onclick="log.textContent += 'moving '">Moving</button>
<p id="log" style="position: absolute; top: 400px">log: </p>`})
	u.open(s.URL)
	for what, why := range map[string]string{
		`button "Under"`:  `is covered by another element: div "Cookies?"`,
		`link "Nowhere"`:  "is not visible",
		`button "Off"`:    "is disabled",
		`button "Sneaky"`: "nothing was clicked",
	} {
		_, err := u.b.Click(t.Context(), anywhere, u.ref(what))
		u.fails(err, why)
	}
	u.read("")
	u.lacks("trapped")
	u.click(`button "Far"`)
	u.click(`checkbox "Box"`)
	runScript(t, u.b, "document.getElementById('moving').style.left = '400px'")
	u.click(`button "Moving"`)
	u.shows("log: far box moving")
}

func TestFrames(t *testing.T) {
	t.Parallel()
	u := newUser(t)
	inner := newSite(t, map[string]string{"/": `<title>In</title><p style="height: 900px">Deep</p>
<input aria-label="Card"><button onclick="document.title = 'x'; this.textContent = 'Paid ' + document.querySelector('input').value">Pay</button>`})
	middle := newSite(t, map[string]string{"/": `<p style="height: 700px">Middle</p><iframe title="Bank" src="` + inner.URL + `" style="border: 7px solid; padding: 5px; height: 200px"></iframe>`})
	elsewhere := strings.Replace(middle.URL, "127.0.0.1", "localhost", 1)
	outer := newSite(t, map[string]string{"/": `<h1>Shop</h1><iframe title="Checkout" src="` + elsewhere + `" style="margin: 900px 0 0 30px; height: 300px"></iframe>
<iframe title="Note" srcdoc="<button onclick='this.textContent = &quot;Noted&quot;'>Note</button>"></iframe>`})
	q := &asker{}
	u.approve = q.approve
	u.open(outer.URL)
	u.shows(`frame "Checkout" from `+elsewhere+"/", `  text "Middle"`, `  frame "Bank" from `+inner.URL+"/", `    text "Deep"`)
	u.typeIn(`textbox "Card"`, "4242", "")
	u.shows(`value "4242"`)
	u.click(`button "Pay"`)
	u.shows(`button "Paid 4242"`)
	u.click(`button "Note"`)
	u.shows(`button "Noted"`)
	u.lacks("Note:")
	if asked := q.take(); !slices.Equal(asked, []string{outer.URL}) {
		t.Errorf("asked about %v, want only the page itself", asked)
	}
	runScript(t, u.b, `document.body.insertAdjacentHTML('beforeend', '<div style="position: fixed; inset: 0">Wall</div>')`)
	_, err := u.b.Click(t.Context(), anywhere, u.ref(`button "Paid 4242"`))
	u.fails(err, `is covered by another element: div "Wall"`)
}

// TestSandboxedFrame uses a frame without an origin, which can't take the focus by itself.
func TestSandboxedFrame(t *testing.T) {
	t.Parallel()
	u := newUser(t)
	s := newSite(t, map[string]string{
		"/": `<iframe title="Draft" sandbox="allow-scripts allow-forms" src="/draft"></iframe>`,
		"/draft": `<form onsubmit="log.textContent = 'Sent ' + who.value + ' ' + size.value; return false"><input id="who" aria-label="Name">
<select id="size" aria-label="Size"><option>Small<option>Large</select><button>Send</button></form><p id="log"></p>`,
	})
	u.open(s.URL)
	u.must(u.b.Select(t.Context(), u.approve, u.ref(`combobox "Size"`), "Large"))
	u.typeIn(`textbox "Name"`, "Ada", "Enter")
	u.shows(`text "Sent Ada Large"`)
	u.lacks("Errors since the last call")
}

// TestClickThatThePageKeepsToItself clicks on pages that stop every event before anything
// else gets it, also one that wrote its document anew.
func TestClickThatThePageKeepsToItself(t *testing.T) {
	t.Parallel()
	const greedy = `<button>Take</button><p id="log"></p><script>
for (const kind of ['pointerdown', 'mousedown', 'pointerup', 'mouseup', 'click']) {
  window.addEventListener(kind, (e) => { e.stopImmediatePropagation(); if (kind === 'click') log.textContent = 'taken'; }, true);
}</script>`
	s := newSite(t, map[string]string{
		"/": greedy,
		"/anew": `<script>addEventListener('load', () => {
  document.open(); document.write(` + "`" + strings.ReplaceAll(greedy, "</script>", `<\/script>`) + "`" + `); document.close();
})</script>`,
	})
	for path, note := range map[string]string{"/": "", "/anew": "may not have got the click"} {
		u := newUser(t)
		u.open(s.URL + path)
		u.click(`button "Take"`)
		u.shows(`text "taken"`, note)
		if note == "" {
			u.lacks("Note:")
		}
	}
}

// TestOddPages opens what is not a common page.
func TestOddPages(t *testing.T) {
	t.Parallel()
	u := newUser(t)
	s := newSite(t, map[string]string{"/": `<h1>Home</h1>
<button onclick="fetch('/locked').then((r) => { log.textContent += r.status })">Ask</button><p id="log"></p>
<div contenteditable role="textbox" aria-label="Rich">old <b>bold</b></div>
<a href="/locked">Locked</a><a href="/file.pdf">Paper</a><a href="/text">Text</a><div id="host"></div><script>
host.attachShadow({ mode: 'closed' }).innerHTML = '<button onclick="this.textContent = \'Lit\'">Shadow</button>';</script>`})
	s.mux.HandleFunc("/locked", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("WWW-Authenticate", `Basic realm="x"`)
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte("needs a password"))
	})
	s.mux.HandleFunc("/text", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("just\ntext")) })
	s.mux.HandleFunc("/file.pdf", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/pdf")
		_, _ = w.Write([]byte(`%PDF-1.1
1 0 obj<</Type/Catalog/Pages 2 0 R>>endobj 2 0 obj<</Type/Pages/Kids[3 0 R]/Count 1>>endobj
3 0 obj<</Type/Page/Parent 2 0 R/MediaBox[0 0 200 200]>>endobj
trailer<</Root 1 0 R>>
%%EOF`))
	})
	u.open(s.URL)
	// The browser must not ask for the password in a window of its own.
	u.click(`button "Ask"`)
	u.shows(`text "401"`, "/locked failed with 401")
	u.click(`button "Shadow"`)
	u.shows(`button "Lit"`)
	u.typeIn(`textbox "Rich"`, "new", "")
	u.shows(`value "new"`)
	for link, want := range map[string]string{"Locked": `text "needs a password"`, "Text": `text "just\ntext"`, "Paper": s.URL + "/file.pdf"} {
		u.click(`link "` + link + `"`)
		u.shows(want)
		u.lacks("Note:")
		u.must(u.b.Back(t.Context(), anywhere))
	}
}

// TestListenersAreFoundWithoutACrash uses parts of a page that only a listener tells from
// text, also in shadow trees. The page then makes the browser free memory, which must not end
// it: see [action.listening].
func TestListenersAreFoundWithoutACrash(t *testing.T) {
	t.Parallel()
	u := newUser(t)
	u.open(newSite(t, map[string]string{"/": `<div id="plain">Outside</div><div id="host"></div>
<input aria-label="Name"><select><option>One</option></select><p id="log"></p><script>
const used = (el, name) => el.addEventListener('click', () => {
  for (let i = 0; i < 600000; i++) document.createRange();
  log.textContent += name + ' used. ';
});
used(plain, 'Outside');
const outer = host.attachShadow({ mode: 'open' });
outer.innerHTML = '<div>Within</div><div id="inner"></div>';
used(outer.firstChild, 'Within');
const inner = outer.getElementById('inner').attachShadow({ mode: 'open' });
inner.innerHTML = '<div>Deep</div>';
used(inner.firstChild, 'Deep');</script>`}).URL)
	log := ""
	for _, name := range []string{"Outside", "Within", "Deep"} {
		u.click(`clickable "` + name + `"`)
		log += name + " used. "
		u.shows(strings.TrimSpace(log))
	}
}
