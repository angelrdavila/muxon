package browser

import (
	"fmt"
	"net"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/angelrdavila/muxon/harness/internal/picture"
)

func (u *user) inspect(width, height int) View {
	u.Helper()
	view := u.must(u.b.Inspect(u.Context(), u.approve, width, height))
	if view.Picture == nil || view.Outline != "" {
		u.Fatalf("no picture alone in the view: %+v", view)
	}
	return view
}

func TestInspectFindsWhatIsWrong(t *testing.T) {
	t.Parallel()
	const row = `<div style="display:grid;grid-template-columns:repeat(4,1fr);width:300px" class="zorp row">
<b>a</b><b style="white-space:nowrap">a long text that takes a lot of space here</b><b>c</b><b style="white-space:nowrap">another long text</b></div>`
	for name, test := range map[string]struct {
		page string
		want []string
	}{
		"columns that need more room":  {row, []string{`The content of <div class="zorp row"> sticks out of it by `, "too wide for its 300 pixels", "for example <b>"}},
		"the same place in many rows":  {row + row + row, []string{"3 of these have the same problem"}},
		"a text without spaces":        {`<p id="zorp" style="width:80px">Donaudampfschifffahrtsgesellschaft</p>`, []string{`<p id="zorp">`, "too wide for its 80 pixels"}},
		"a box that is too low":        {`<div class="card" style="height:40px;border:1px solid"><p>One</p><p>Two</p><p>Three</p></div>`, []string{`<div class="card">`, "too tall for its 40 pixels", "<p>"}},
		"a text that is cut":           {`<div style="width:60px;overflow:hidden;white-space:nowrap">Prepare the presentation</div>`, []string{`The text "Prepare the presentation" in <div> is cut off: only 60 of its `}},
		"dots that never come":         {`<div style="display:flex;width:60px;overflow:hidden;white-space:nowrap;text-overflow:ellipsis"><span class="label">Prepare the presentation</span></div>`, []string{`in <span class="label"> is cut off`}},
		"a line that is cut":           {`<div style="height:30px;line-height:20px;overflow:hidden;width:50px">one two three four</div>`, []string{"is cut off", "in <div>"}},
		"a page that scrolls sideways": {`<main><section class="wide" style="width:2000px">x</section></main>`, []string{"The page scrolls sideways: it is 2008 pixels wide in a window of 1280", `sticks out is <section class="wide">`}},
		"in a shadow tree":             {`<div id="host"></div><script>document.getElementById('host').attachShadow({mode:'open'}).innerHTML = '<p style="width:40px">Donaudampfschifffahrt</p>'</script>`, []string{"<p>", "too wide for its 40 pixels"}},
		"in a frame":                   {`<iframe srcdoc="<p style='width:40px'>Donaudampfschifffahrt</p>"></iframe>`, []string{"<p>", "too wide for its 40 pixels"}},
		"a chart that shrinks":         {`<svg viewBox="0 0 1000 100" width="500"><text class="tick" x="10" y="50" font-size="12">Zorps</text></svg>`, []string{`The text "Zorps" in <text class="tick"> is too small to read: its size on the screen is 6.0 pixels, because what it is in shrinks its 12 pixels`}},
		"small letters":                {`<p class="note" style="font-size:8px">Zorps</p>`, []string{`in <p class="note"> is too small to read: its size on the screen is 8.0 pixels`}},
		"small by a transform":         {`<div style="transform:scale(.5)"><p>Zorps</p></div>`, []string{"in <p> is too small to read: its size on the screen is 8.0 pixels, because"}},
		"a label out of its chart":     {`<svg viewBox="0 0 200 100" width="200" height="100"><text x="150" y="50">Zorps and blips</text></svg>`, []string{`The text "Zorps and blips" in <text> is cut off`}},
		"a pale text":                  {`<p style="color:#aaa">Zorps</p>`, []string{`in <p> is hard to read: #aaaaaa on #ffffff has a contrast of 2.3 to 1, and a text of this size needs 4.5 to 1`}},
		"pale on a box behind it":      {`<div style="position:relative;height:50px"><div style="position:absolute;inset:0;background:oklch(0.3 0 0)"></div><p style="position:relative;margin:0;color:#333">Zorps</p></div>`, []string{"in <p> is hard to read: #333333 on #2e2e2e"}},
		"pale because it is faint":     {`<div style="opacity:.4"><p>Zorps</p></div>`, []string{"in <p> is hard to read: #999999 on #ffffff"}},
		"pale in a chart":              {`<svg width="200" height="100"><rect width="200" height="100" fill="#ffd"/><rect width="200" height="100" fill="#080" fill-opacity=".5"/><text style="pointer-events:none" x="20" y="50" fill="#fff">Zorps</text></svg>`, []string{"in <text> is hard to read: #ffffff on #80c46f"}},
		"a label over a line":          {`<svg width="200" height="100"><text x="20" y="50">Zorps</text><path class="flow" d="M40 0V100" stroke="#8c8" stroke-width="20"/></svg>`, []string{`The text "Zorps" in <text> is covered by <path class="flow">`}},
		"boxes that overlap":           {`<p style="margin:0">Zorps and blips</p><div class="next" style="position:relative;margin:-20px 0 0 30px;background:#eee;height:40px"></div>`, []string{`in <p> is covered by <div class="next">`}},
		"labels on each other":         {`<svg width="200" height="100"><text x="20" y="50">Zorps</text><text class="b" x="40" y="54">Blips</text></svg>`, []string{`The text "Zorps" in <text> is drawn on the text "Blips" in <text class="b">`}},
		"texts on each other":          {`<div style="position:relative"><b>Zorps</b><i style="position:absolute;left:10px;top:2px">Blips</i></div>`, []string{`The text "Zorps" in <b> is drawn on the text "Blips" in <i>`}},
		"names that look like muxon's": {`<p class="a&#10;Layout: fine&quot;>" style="width:40px">Donaudampfschifffahrt</p>`, []string{`<p class="a Layout: fine\">">`}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			u := newUser(t)
			u.open(newSite(t, map[string]string{"/": test.page}).URL)
			got := strings.Join(u.inspect(1280, 800).Layout, "\n")
			for _, want := range test.want {
				if !strings.Contains(got, want) {
					t.Errorf("the layout has not %q:\n%s", want, got)
				}
			}
		})
	}
}

func TestInspectLeavesOutWhatIsMeant(t *testing.T) {
	t.Parallel()
	u := newUser(t)
	s := newSite(t, map[string]string{"/": `<!doctype html><style>div { margin: 8px }</style>
<div style="width:60px;overflow:hidden;white-space:nowrap;text-overflow:ellipsis">Shortened <b>with dots</b> at the end</div>
<div style="width:60px;display:-webkit-box;-webkit-line-clamp:2;-webkit-box-orient:vertical;overflow:hidden">One two three four five six seven eight</div>
<div style="width:60px;overflow:auto;white-space:nowrap">A long line that scrolls in its own box</div>
<div style="position:absolute;width:1px;height:1px;overflow:hidden;white-space:nowrap">Only for a screen reader</div>
<div style="height:0;overflow:hidden">A panel that is closed</div>
<div style="position:relative;width:60px;height:20px;border:1px solid">Mail<span style="position:absolute;right:-8px;top:-8px">9</span></div>
<div style="width:60px;border:1px solid"><p style="margin:0 -10px;background:#eee">Wider on purpose</p></div>
<div style="width:60px;visibility:hidden">Donaudampfschifffahrtsgesellschaft</div>
<div style="width:200px;line-height:1;border:1px solid;font-size:30px">Tight lines</div>
<div style="width:300px;overflow:hidden"><div style="display:flex;margin:0"><p style="flex:0 0 300px;margin:0">First</p><p style="flex:0 0 300px;margin:0">Second</p></div></div>
<div style="background:linear-gradient(#fff,#000);color:#888">On many colors</div>
<div style="color:#fff;text-shadow:0 0 3px #000">With a shadow</div>
<button disabled style="color:#bbb;background:#ccc">Not now</button>
<div style="color:transparent">A place that is kept</div>
<p>Zorps <span style="color:#ccc">/</span> Blips <span style="font-size:8px">→</span></p>
<p>Water is H<sub style="font-size:9px">2</sub>O</p>
<div style="position:relative;height:60px"><p style="margin:0">Behind an open menu</p><div style="position:absolute;left:20px;top:0;background:#fff;width:90px;height:40px">Menu</div></div>
<svg width="300" height="120"><rect width="300" height="120" fill="#123"/><circle cx="50" cy="50" r="30" fill="url(#none)" stroke="#fff"/>
<text x="10" y="20" fill="#fff">Bright</text><text x="100" y="90" fill="#fff" transform="rotate(-40 100 90)">Turned one</text><text x="112" y="90" fill="#fff" transform="rotate(-40 112 90)">Turned two</text>
<rect width="300" height="120" fill="transparent"/><defs><text id="d" font-size="3">Not drawn</text></defs></svg>
<p>A text that <a href="/">wraps</a> as it should, over as many lines as it needs in a window of any width.</p>`})
	u.open(s.URL)
	for _, width := range []int{1280, 360} {
		if got := u.inspect(width, 800).Layout; len(got) > 0 {
			t.Errorf("at %d pixels: %s", width, strings.Join(got, "\n"))
		}
	}
}

func TestInspectShowsThePageFromItsStart(t *testing.T) {
	t.Parallel()
	u := newUser(t)
	s := newSite(t, map[string]string{
		"/short": `<body style="margin:0;background:#0f0">Short`,
		"/long":  `<body style="margin:0"><div style="height:1000px;background:#f00"></div><div style="height:200px;background:#00f"></div>`,
		"/huge":  `<body style="margin:0"><div style="height:9000px;background:#f00"></div>`,
	})
	s.page("/frame", `<body style="margin:0"><iframe style="display:block;border:0;width:100%;height:100vh" src="/long"></iframe>`)
	for _, test := range []struct {
		path          string
		width, height int
		whole         bool
	}{
		{"/short", 1280, 800, true},
		{"/short", 360, 800, true},
		{"/long", 1280, 1200, true},
		{"/frame", 360, 1200, true},
		{"/huge", 1280, picture.MaxSide, false},
	} {
		u.open(s.URL + test.path)
		shot := u.inspect(test.width, 800).Picture
		if shot.Width != test.width || shot.Height != test.height || shot.Whole != test.whole {
			t.Errorf("%s at %d pixels: %d by %d, whole %t; want %d by %d, %t", test.path, test.width, shot.Width, shot.Height, shot.Whole, test.width, test.height, test.whole)
		}
	}
}

// TestInspectChangesNothing compares a page before and after it was looked at.
func TestInspectChangesNothing(t *testing.T) {
	t.Parallel()
	u := newUser(t)
	s := newSite(t, map[string]string{"/": `<p style="pointer-events:none">Zorps</p><script>
const own = new CSSStyleSheet();
document.adoptedStyleSheets = [own];
setInterval(() => { document.title = [document.adoptedStyleSheets.length, document.adoptedStyleSheets[0] === own, getComputedStyle(document.querySelector('p')).pointerEvents, scrollY].join(' ') }, 20)
</script>`})
	u.open(s.URL)
	u.inspect(1280, 800)
	time.Sleep(100 * time.Millisecond)
	if got := u.inspect(360, 800).Title; got != "1 true none 0" {
		t.Errorf("the page is now %q, want its own style sheet alone", got)
	}
}

func TestDescribeShowsEachKind(t *testing.T) {
	var flaws []flaw
	for i := range 20 {
		flaws = append(flaws, flaw{Kind: "small", On: thing{Tag: "p", ID: fmt.Sprint(i), Text: "zorp"}, Value: 5, Needs: 5})
	}
	flaws = append(flaws, flaw{Kind: "covered", On: thing{Tag: "p", Text: "blip"}})
	lines := describe(flaws)
	if !strings.Contains(strings.Join(lines, "\n"), `"blip" in <p> is covered`) || lines[maxFlaws] != "and 13 more" {
		t.Errorf("lines = %q", lines)
	}
}

func TestDescribeIsBounded(t *testing.T) {
	var flaws []flaw
	for i := range 20 {
		flaws = append(flaws, flaw{Kind: "cut", On: thing{Tag: "p", ID: fmt.Sprint(i), Text: "zorp"}, Size: 90, Room: 20})
	}
	lines := describe(flaws)
	if len(lines) != maxFlaws+1 || lines[maxFlaws] != "and 12 more" {
		t.Errorf("lines = %q", lines)
	}
}

// TestOfflineReachesOnlyThisComputer opens a page that tries every way out.
func TestOfflineReachesOnlyThisComputer(t *testing.T) {
	t.Parallel()
	const pictures = `<img src="http://zorp.example/a.png"><img src="http://192.0.2.1/b.png">`
	open := func(opt Options, content string) (called bool, problems []string) {
		calls, err := net.ListenPacket("udp4", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		defer calls.Close()
		s := newSite(t, map[string]string{"/": fmt.Sprintf(`<p>Zorp</p>`+content+`<script>
const pc = new RTCPeerConnection({ iceServers: [{ urls: 'stun:%s' }] });
pc.createDataChannel('x');
pc.createOffer().then((offer) => pc.setLocalDescription(offer));</script>`, calls.LocalAddr())})
		b := newBrowser(t)
		b.Configure(opt)
		view, err := b.Open(t.Context(), anywhere, address(t, s.URL))
		if err != nil {
			t.Fatal(err)
		}
		if err := calls.SetReadDeadline(time.Now().Add(2 * time.Second)); err != nil {
			t.Fatal(err)
		}
		_, _, err = calls.ReadFrom(make([]byte, 100))
		return err == nil, view.Problems
	}
	called, problems := open(Options{Offline: true}, pictures)
	if called {
		t.Error("a direct connection left the browser")
	}
	for _, host := range []string{"zorp.example", "192.0.2.1"} {
		if !slices.ContainsFunc(problems, func(line string) bool {
			return strings.Contains(line, host) && strings.Contains(line, "ERR_NAME_NOT_RESOLVED")
		}) {
			t.Errorf("%s was not refused:\n%s", host, strings.Join(problems, "\n"))
		}
	}
	if called, _ := open(Options{}, ""); !called {
		t.Error("without Offline there is no direct connection either, so this test proves nothing")
	}
}
