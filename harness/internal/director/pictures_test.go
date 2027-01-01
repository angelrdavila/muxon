package director

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/angelrdavila/muxon/harness/internal/browser"
	"github.com/angelrdavila/muxon/harness/internal/config"
	"github.com/angelrdavila/muxon/harness/internal/observability"
	"github.com/angelrdavila/muxon/harness/internal/preview"
	"github.com/angelrdavila/muxon/harness/internal/provider"
	"github.com/angelrdavila/muxon/harness/internal/router"
	"github.com/angelrdavila/muxon/harness/internal/session"
	"github.com/angelrdavila/muxon/harness/internal/testutil"
	"github.com/angelrdavila/muxon/harness/internal/tools"
)

// camera is a tool that takes a picture with every call.
type camera struct{ tools.Tool }

func (camera) Name() string { return "read" }

func (camera) Spec() tools.Spec {
	return tools.Spec{Name: "read", Description: "Take a picture", Parameters: json.RawMessage(`{"type":"object","properties":{"path":{"type":"string"}}}`)}
}

func (camera) Run(_ context.Context, env *tools.Env, _ json.RawMessage) (tools.Result, error) {
	path, err := env.SavePicture(pngOf(56, 28))
	if err != nil {
		return tools.Result{}, err
	}
	return tools.Result{OK: true, Text: "saved", Live: true, Images: []provider.Image{{Path: path, MediaType: "image/png", Width: 56, Height: 28}}}, nil
}

func pngOf(width, height int) []byte {
	var out bytes.Buffer
	if err := png.Encode(&out, image.NewGray(image.Rect(0, 0, width, height))); err != nil {
		panic(err)
	}
	return out.Bytes()
}

// viewer is a provider that can say whether its models see pictures.
type viewer struct {
	stepProvider
	sees  bool
	err   error
	asked int
}

func (v *viewer) SeesPictures(context.Context, string) (bool, error) {
	v.asked++
	return v.sees, v.err
}

func shots(t *testing.T, n int, last ...step) []step {
	t.Helper()
	var steps []step
	for i := range n {
		steps = append(steps, step{resp: call(t, fmt.Sprint(i), "read", map[string]any{"n": i})})
	}
	return append(steps, last...)
}

var answer = step{resp: provider.Response{Text: "Done."}}

func yes(value bool) *bool { return &value }

func workerOf(t *testing.T, manifest *config.Manifest) *config.ModelDef {
	t.Helper()
	bind, err := router.ResolveWorker(manifest, "")
	if err != nil {
		t.Fatal(err)
	}
	return bind.Model
}

func pictureConfig(t *testing.T, dir string, prov provider.Provider, vision *bool) Config {
	t.Helper()
	cfg := sessionConfig(t, dir, prov)
	cfg.replaceTools = []tools.Tool{camera{}}
	workerOf(t, cfg.Manifest).Capabilities.Vision = vision
	return cfg
}

// seen describes the results in a request: "+" for one with its picture, "-" for one that
// says why there is none.
func seen(t *testing.T, req provider.Request) string {
	t.Helper()
	var out strings.Builder
	for _, msg := range req.Messages {
		switch note := strings.Contains(msg.Content, "[No picture here: "); {
		case len(msg.Sendable()) > 0 && !note:
			out.WriteByte('+')
		case note && len(msg.Images) == 0:
			out.WriteByte('-')
		case msg.Role == "tool" || note || len(msg.Images) > 0:
			t.Errorf("a result has no picture and does not say why: %+v", msg)
		}
	}
	return out.String()
}

func allSeen(t *testing.T, requests []provider.Request) []string {
	t.Helper()
	var all []string
	for _, req := range requests {
		all = append(all, seen(t, req))
	}
	return all
}

func TestPicturesGoToAModelThatSees(t *testing.T) {
	for name, test := range map[string]struct {
		profile *bool
		sees    bool
		err     error
		want    []string
		asked   int
	}{
		"profile says yes":      {profile: yes(true), want: []string{"", "+", "++"}},
		"profile says no":       {profile: yes(false), sees: true, want: []string{"", "-", "--"}},
		"provider says yes":     {sees: true, want: []string{"", "+", "++"}, asked: 1},
		"provider says nothing": {want: []string{"", "-", "--"}, asked: 1},
		"provider fails":        {err: errors.New("no list"), want: []string{"", "-", "--"}, asked: 4},
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("MUXON_HOME", t.TempDir())
			dir := t.TempDir()
			prov := &viewer{stepProvider: stepProvider{steps: shots(t, 2, answer)}, sees: test.sees, err: test.err}
			cfg := pictureConfig(t, dir, prov, test.profile)
			var acts []ToolActivity
			cfg.OnTool = func(act ToolActivity) {
				if act.Done {
					acts = append(acts, act)
				}
			}
			out, err := Run(t.Context(), cfg)
			if err != nil || out.State != StateDone {
				t.Fatalf("Run() = %+v, %v", out, err)
			}
			if got := allSeen(t, prov.requests); !slices.Equal(got, test.want) {
				t.Errorf("the model got %q, want %q", got, test.want)
			}
			if prov.asked != test.asked {
				t.Errorf("the provider was asked %d times, want %d", prov.asked, test.asked)
			}
			blind := test.want[1] == "-"
			if last := prov.requests[2].Messages; blind && !strings.Contains(historyText(last), "saved\n[No picture here: you can't see pictures]") {
				t.Errorf("the model is not told that it sees nothing:\n%s", historyText(last))
			}
			for _, act := range acts {
				if len(act.Images) != 1 || act.Unseen != blind || act.Output != "saved" {
					t.Errorf("the interface gets %+v", act)
				}
			}
			for _, msg := range out.History {
				if slices.ContainsFunc(msg.Images, func(i provider.Image) bool { return len(i.Data) > 0 }) {
					t.Error("the conversation holds a picture")
				}
			}
			stored := openStored(t)
			var request string
			if err := stored.QueryRow(`SELECT request_json FROM turns ORDER BY seq DESC LIMIT 1`).Scan(&request); err != nil {
				t.Fatal(err)
			}
			if strings.Contains(request, "iVBOR") || strings.Contains(request, `.png","media_type"`) == blind {
				t.Errorf("the stored request is wrong:\n%s", request)
			}
		})
	}
}

func TestProviderIsAskedOnlyForPictures(t *testing.T) {
	t.Setenv("MUXON_HOME", t.TempDir())
	prov := &viewer{stepProvider: stepProvider{steps: []step{answer}}}
	if _, err := Run(t.Context(), pictureConfig(t, t.TempDir(), prov, nil)); err != nil || prov.asked != 0 {
		t.Errorf("a goal without a picture asked %d times, %v", prov.asked, err)
	}
	prov = &viewer{stepProvider: stepProvider{steps: shots(t, 1, answer)}, sees: true}
	cfg := pictureConfig(t, t.TempDir(), prov, nil)
	cfg.Vision = NewVision()
	for range 2 {
		prov.requests = nil
		if _, err := Run(t.Context(), cfg); err != nil {
			t.Fatal(err)
		}
	}
	if prov.asked != 1 {
		t.Errorf("two goals of a session asked %d times", prov.asked)
	}
}

func TestOnlyTheLatestPicturesAreSent(t *testing.T) {
	t.Setenv("MUXON_HOME", t.TempDir())
	prov := &stepProvider{steps: shots(t, 8, answer)}
	if _, err := Run(t.Context(), pictureConfig(t, t.TempDir(), prov, yes(true))); err != nil {
		t.Fatal(err)
	}
	want := []string{"", "+", "++", "+++", "++++", "---++", "---+++", "---++++", "------++"}
	if got := allSeen(t, prov.requests); !slices.Equal(got, want) {
		t.Errorf("the model got %q, want %q", got, want)
	}
}

func refusal(code int) error { return &provider.APIError{StatusCode: code, Message: "zorp"} }

func TestServerRefusesAPicture(t *testing.T) {
	for name, err := range map[string]error{
		"bad request": refusal(400), "forbidden": refusal(403), "no such model for it": refusal(404), "too large": &provider.APIError{Kind: provider.APIErrorContextLength, StatusCode: 413, Message: "zorp"},
		"unprocessable": refusal(422), "server error": refusal(500), "bad gateway": refusal(502), "in a reply": errors.New("zorp"), "stopped": refusal(200),
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("MUXON_HOME", t.TempDir())
			steps := shots(t, 1, step{err: err})
			prov := &stepProvider{steps: append(steps, shots(t, 2, answer)...)}
			cfg := pictureConfig(t, t.TempDir(), prov, yes(true))
			cfg.Vision = NewVision()
			var refused []string
			var resets int
			cfg.OnEvent = func(ev observability.Event) {
				if ev.Type == "vision.refused" {
					refused = append(refused, ev.ModelID)
				}
			}
			cfg.OnDelta = func(d provider.Delta) {
				if d.Reset {
					resets++
				}
			}
			out, err := Run(t.Context(), cfg)
			if err != nil || out.State != StateDone {
				t.Fatalf("Run() = %+v, %v", out, err)
			}
			if got, want := allSeen(t, prov.requests), []string{"", "+", "-", "--", "---"}; !slices.Equal(got, want) {
				t.Errorf("the model got %q, want %q", got, want)
			}
			if text := historyText(prov.requests[2].Messages); !strings.Contains(text, "the server takes no pictures") {
				t.Errorf("the model is not told why:\n%s", text)
			}
			if want := []string{workerOf(t, cfg.Manifest).Model}; !slices.Equal(refused, want) {
				t.Errorf("the user hears about %q, want %q once", refused, want)
			}

			next := &stepProvider{steps: shots(t, 1, answer)}
			cfg.Provider, cfg.History, cfg.ChatID = next, out.History, out.ChatID
			if _, err := Run(t.Context(), cfg); err != nil || len(refused) != 1 {
				t.Errorf("the next goal: %v, the user hears %q", err, refused)
			}
			if got, want := allSeen(t, next.requests), []string{"---", "----"}; !slices.Equal(got, want) {
				t.Errorf("in the next goal the model got %q, want %q", got, want)
			}
		})
	}
}

// TestServerThatTookPicturesFails has a server that fails for reasons of its own after it
// answered a request with a picture.
func TestServerThatTookPicturesFails(t *testing.T) {
	look := shots(t, 1)[0]
	for name, test := range map[string]struct {
		steps   []step
		want    []string
		refused int
	}{
		"once":                   {[]step{look, look, {err: refusal(502)}, look, answer}, []string{"", "+", "++", "--", "+++"}, 0},
		"in a reply":             {[]step{look, look, {err: errors.New("zorp")}, look, answer}, []string{"", "+", "++", "--", "+++"}, 0},
		"now and then":           {[]step{look, look, {err: refusal(500)}, look, look, {err: refusal(500)}, look, answer}, []string{"", "+", "++", "--", "+++", "++++", "----", "---++"}, 0},
		"twice in a row":         {[]step{look, look, {err: refusal(500)}, look, {err: refusal(500)}, look, answer}, []string{"", "+", "++", "--", "+++", "---", "----"}, 1},
		"turns the request down": {[]step{look, look, {err: refusal(400)}, look, answer}, []string{"", "+", "++", "--", "---"}, 1},
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("MUXON_HOME", t.TempDir())
			prov := &stepProvider{steps: test.steps}
			cfg := pictureConfig(t, t.TempDir(), prov, yes(true))
			cfg.Vision = NewVision()
			refused := 0
			cfg.OnEvent = func(ev observability.Event) {
				if ev.Type == "vision.refused" {
					refused++
				}
			}
			if out, err := Run(t.Context(), cfg); err != nil || out.State != StateDone {
				t.Fatalf("Run() = %+v, %v", out, err)
			}
			if got := allSeen(t, prov.requests); !slices.Equal(got, test.want) {
				t.Errorf("the model got %q, want %q", got, test.want)
			}
			if refused != test.refused {
				t.Errorf("the user hears %d times that pictures are off, want %d", refused, test.refused)
			}
			if sees := cfg.Vision.of(t.Context(), workerOf(t, cfg.Manifest), prov); sees != (test.refused == 0) {
				t.Errorf("the model gets pictures in the next goal: %t", sees)
			}
			if text := historyText(prov.requests[3].Messages); strings.Contains(text, failedReply) != (name != "turns the request down") {
				t.Errorf("the model is told the wrong reason:\n%s", text)
			}
		})
	}
}

func TestOtherFailuresAreNotAboutPictures(t *testing.T) {
	for name, test := range map[string]struct {
		fails []error
		want  string
	}{
		"wrong key":         {[]error{refusal(401)}, "zorp"},
		"no money":          {[]error{refusal(402)}, "zorp"},
		"too many calls":    {[]error{refusal(429)}, "zorp"},
		"company refuses":   {[]error{&provider.APIError{Kind: provider.APIErrorRefused, StatusCode: 422, Message: "zorp"}}, "zorp"},
		"no connection":     {[]error{&url.Error{Op: "Post", URL: "zorp", Err: io.ErrUnexpectedEOF}}, "zorp"},
		"fails without too": {[]error{refusal(400), &provider.APIError{StatusCode: 400, Message: "no such model"}}, "no such model"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("MUXON_HOME", t.TempDir())
			steps := shots(t, 1)
			for _, err := range test.fails {
				steps = append(steps, step{err: err})
			}
			prov := &stepProvider{steps: steps}
			cfg := pictureConfig(t, t.TempDir(), prov, yes(true))
			cfg.Vision = NewVision()
			out, err := Run(t.Context(), cfg)
			if out.State != StateFailed || err == nil || !strings.Contains(err.Error(), test.want) {
				t.Errorf("Run() = %+v, %v, want %q", out, err, test.want)
			}
			if len(prov.requests) != len(steps) {
				t.Errorf("requests = %d, want %d", len(prov.requests), len(steps))
			}
			if model := workerOf(t, cfg.Manifest); !cfg.Vision.of(t.Context(), model, prov) {
				t.Error("the model gets no pictures any more")
			}
		})
	}
}

func TestLongConversationDropsPicturesFirst(t *testing.T) {
	t.Setenv("MUXON_HOME", t.TempDir())
	prov := &stepProvider{steps: append(shots(t, 2, step{err: overflow()}), answer)}
	cfg := pictureConfig(t, t.TempDir(), prov, yes(true))
	cfg.Vision = NewVision()
	if out, err := Run(t.Context(), cfg); err != nil || out.State != StateDone {
		t.Fatalf("Run() = %+v, %v", out, err)
	}
	if got, want := allSeen(t, prov.requests), []string{"", "+", "++", "--"}; !slices.Equal(got, want) {
		t.Errorf("the model got %q, want %q", got, want)
	}
	if !cfg.Vision.of(t.Context(), workerOf(t, cfg.Manifest), prov) {
		t.Error("a long conversation counts as a refused picture")
	}
}

func TestPicturesAfterResuming(t *testing.T) {
	t.Setenv("MUXON_HOME", t.TempDir())
	dir := t.TempDir()
	if _, err := Run(t.Context(), pictureConfig(t, dir, &stepProvider{steps: shots(t, 4, answer)}, yes(true))); err != nil {
		t.Fatal(err)
	}
	past, err := LoadSession(dir, "s1")
	if err != nil {
		t.Fatal(err)
	}
	var history []provider.Message
	var files []string
	for _, msg := range past.Messages {
		history = append(history, msg.Message)
		for _, saved := range msg.Images {
			files = append(files, filepath.Join(dir, filepath.FromSlash(saved.Path)))
		}
	}
	if len(files) != 4 {
		t.Fatalf("the session has the pictures %q", files)
	}
	for _, change := range []error{
		os.Remove(files[0]), os.WriteFile(files[1], []byte("not a picture"), 0o600), os.WriteFile(files[2], pngOf(99, 28), 0o600),
	} {
		if change != nil {
			t.Fatal(change)
		}
	}
	prov := &stepProvider{steps: []step{answer}}
	cfg := pictureConfig(t, dir, prov, yes(true))
	cfg.History, cfg.ChatID = history, past.ChatID
	if out, err := Run(t.Context(), cfg); err != nil || out.State != StateDone {
		t.Fatalf("Run() = %+v, %v", out, err)
	}
	if got := seen(t, prov.requests[0]); got != "---+" {
		t.Errorf("after resuming the model got %q", got)
	}
	if text := historyText(prov.requests[0].Messages); strings.Count(text, "[No picture here: its file was removed or changed]") != 3 {
		t.Errorf("the model is not told that pictures are gone:\n%s", text)
	}
}

func TestPicturesInTwoSteps(t *testing.T) {
	name, args := step{resp: provider.Response{Text: `{"tool":"read"}`}}, step{resp: provider.Response{Text: `{"path":"a"}`}}
	refused := step{err: refusal(400)}
	last, summary := step{resp: provider.Response{Text: `{"tool":"finish"}`}}, step{resp: provider.Response{Text: `{"summary":"done"}`}}
	for step, test := range map[string]struct {
		steps []step
		want  []string
	}{
		"first":  {[]step{name, args, refused, name, args, last, summary}, []string{"", "", "+", "-", "-", "--", "--"}},
		"second": {[]step{name, args, name, refused, args, last, summary}, []string{"", "", "+", "+", "-", "--", "--"}},
	} {
		t.Setenv("MUXON_HOME", t.TempDir())
		prov := &stepProvider{steps: test.steps}
		cfg := pictureConfig(t, t.TempDir(), prov, yes(true))
		workerOf(t, cfg.Manifest).Capabilities.ToolProtocol = "two_step"
		if out, err := Run(t.Context(), cfg); err != nil || out.State != StateDone {
			t.Fatalf("Run() = %+v, %v", out, err)
		}
		if got := allSeen(t, prov.requests); !slices.Equal(got, test.want) {
			t.Errorf("refused in the %s step, the model got %q, want %q", step, got, test.want)
		}
	}
}

func TestPicturesInTheLastSummary(t *testing.T) {
	t.Setenv("MUXON_HOME", t.TempDir())
	prov := &stepProvider{steps: shots(t, 2, step{err: refusal(400)}, answer)}
	cfg := pictureConfig(t, t.TempDir(), prov, yes(true))
	cfg.MaxRounds = 2
	out, err := Run(t.Context(), cfg)
	if err != nil || out.State != StatePaused || !strings.Contains(historyText(out.History), "Done.") {
		t.Fatalf("Run() = %+v, %v", out, err)
	}
	if got, want := allSeen(t, prov.requests), []string{"", "+", "++", "--"}; !slices.Equal(got, want) {
		t.Errorf("the model got %q, want %q", got, want)
	}
}

// TestStrongerModelHasItsOwnProfile lets a goal go on with another model of the same
// provider. The profile of each says whether it sees.
func TestStrongerModelHasItsOwnProfile(t *testing.T) {
	for _, small := range []bool{true, false} {
		t.Setenv("MUXON_HOME", t.TempDir())
		prov := &stepProvider{steps: shots(t, 1, answer)}
		cfg := pictureConfig(t, t.TempDir(), prov, nil)
		profile := func(sees bool) config.Capabilities {
			return config.Capabilities{ContextWindow: 32768, ToolProtocol: "native", EditFormat: "search_replace", PromptVariant: "compact", Vision: yes(sees)}
		}
		cfg.Manifest = &config.Manifest{
			Providers: map[string]config.ProviderDef{"zorp": {BaseURL: "https://zorp.example", EscalatedModel: "zorp-big"}},
			Models: []config.ModelDef{
				{ID: "zorp-small", Provider: "zorp", Model: "zorp/small", Capabilities: profile(small)},
				{ID: "zorp-big", Provider: "zorp", Model: "zorp/big", Capabilities: profile(!small)},
			},
			Roles: map[string]config.RoleDef{"worker": {ModelID: "zorp-small"}},
		}
		past, err := Run(t.Context(), cfg)
		if err != nil {
			t.Fatal(err)
		}
		saved, err := LoadSession(cfg.Workspace, "s1")
		if err != nil {
			t.Fatal(err)
		}
		next := &stepProvider{steps: []step{answer}}
		cfg.Provider, cfg.ChatID, cfg.ForceEscalate = next, past.ChatID, true
		for _, msg := range saved.Messages {
			cfg.History = append(cfg.History, msg.Message)
		}
		if _, err := Run(t.Context(), cfg); err != nil {
			t.Fatal(err)
		}
		first, second := seen(t, prov.requests[1]), seen(t, next.requests[0])
		if next.requests[0].ModelID != "zorp/big" || (first == "+") != small || (second == "+") == small {
			t.Errorf("small sees: %t. It got %q, and %s got %q", small, first, next.requests[0].ModelID, second)
		}
	}
}

// looker is a model that gets pictures. If refuses is set, its server takes none and quotes
// the request when it says so.
type looker struct {
	follower
	refuses bool
	got     [][]byte
}

func (l *looker) Complete(ctx context.Context, req provider.Request) (provider.Response, error) {
	l.got = nil
	for _, msg := range req.Messages {
		for _, picture := range msg.Images {
			if l.refuses {
				return provider.Response{}, &provider.APIError{StatusCode: 400, Message: "no pictures: " + msg.Content}
			}
			l.got = append(l.got, picture.Data)
		}
	}
	return l.follower.Complete(ctx, req)
}

// middle returns the color in the middle of the newest picture that the model got.
func (l *looker) middle() color.Color {
	l.Helper()
	if len(l.got) == 0 {
		l.Fatal("the model got no picture")
	}
	shot, err := png.Decode(bytes.NewReader(l.got[len(l.got)-1]))
	if err != nil {
		l.Fatal(err)
	}
	size := shot.Bounds()
	return color.RGBAModel.Convert(shot.At(size.Dx()/2, size.Dy()/2))
}

// TestModelLooksAtItsOwnMockup lets the model take pictures of the page that it showed. The
// address has a secret part, which only the conversation may have.
func TestModelLooksAtItsOwnMockup(t *testing.T) {
	testutil.NeedBrowser(t, browser.Find)
	for name, refuses := range map[string]bool{"sees": false, "refused": true} {
		t.Run(name, func(t *testing.T) {
			var logged bytes.Buffer
			old := slog.Default()
			slog.SetDefault(slog.New(slog.NewTextHandler(&logged, &slog.HandlerOptions{Level: slog.LevelDebug})))
			t.Cleanup(func() { slog.SetDefault(old) })
			dir, trace, address := t.TempDir(), filepath.Join(t.TempDir(), "trace.jsonl"), ""
			server := preview.New(dir, nil)
			t.Cleanup(func() { _ = server.Close() })

			model := &looker{refuses: refuses}
			use := func(args map[string]any) (string, map[string]any) { return "browser", args }
			looked := func(last string, want color.RGBA) {
				t.Helper()
				if !strings.Contains(last, "Took a picture of the page") || !strings.Contains(last, address) {
					t.Errorf("the model did not see its page:\n%s", last)
				}
				if refuses != strings.Contains(last, "[No picture here: ") {
					t.Errorf("refused is %t, and the result is:\n%s", refuses, last)
				}
				if !refuses && model.middle() != want {
					t.Errorf("the middle of the picture is %v, want %v", model.middle(), want)
				}
			}
			model.follower = follower{T: t, steps: []followUp{
				func(string) (string, map[string]any) {
					return "write", map[string]any{"path": mockupPage, "content": `<body style="background: #008000"><h1>Green</h1><div style="height: 4000px"></div><button style="width: 100%; height: 2000px; background: #0000ff; border: 0">Blue</button></body>`}
				},
				func(string) (string, map[string]any) { return "preview", map[string]any{"path": mockupPage} },
				func(last string) (string, map[string]any) {
					address = regexp.MustCompile(`http://\S+`).FindString(last)
					return use(map[string]any{"action": "open", "url": address})
				},
				func(string) (string, map[string]any) { return use(map[string]any{"action": "screenshot"}) },
				func(last string) (string, map[string]any) {
					looked(last, color.RGBA{G: 128, A: 255})
					return use(map[string]any{"action": "find", "text": "Blue"})
				},
				func(last string) (string, map[string]any) {
					return use(map[string]any{"action": "screenshot", "ref": testutil.Ref(last, `button "Blue"`)})
				},
				func(last string) (string, map[string]any) {
					looked(last, color.RGBA{B: 255, A: 255})
					return use(map[string]any{"action": "screenshot", "ref": "e999"})
				},
			}}
			goal := runWeb(t, dir, newBrowser(t), nil, func(cfg *Config) {
				cfg.Provider, cfg.DisableEscalation, cfg.MaxRounds, cfg.TracePath = model, true, 20, trace
				cfg.ShowPreview = func(_ context.Context, path string) (string, error) { return server.Open(path) }
				workerOf(t, cfg.Manifest).Capabilities.Vision = yes(true)
			})
			if len(model.steps) > 0 || goal.Reason != "answered" {
				t.Fatalf("%d steps were not reached: %+v", len(model.steps), goal.Outcome)
			}
			parsed, err := url.Parse(address)
			if err != nil {
				t.Fatal(err)
			}
			secret := strings.Trim(parsed.Path, "/")
			written, err := os.ReadFile(trace)
			if err != nil {
				t.Fatal(err)
			}
			logs, want := chatLogs(t), 1
			if refuses {
				want = 2
			}
			if len(logs) != want || strings.Contains(string(written), "vision.refused") != refuses {
				t.Errorf("logs = %+v, want %d, and a refusal in the trace: %t", logs, want, refuses)
			}
			for _, entry := range logs {
				if !strings.Contains(entry.errText, "http://"+parsed.Host) {
					t.Errorf("a log does not name the site: %+v", entry)
				}
			}
			if text := string(written) + logged.String() + fmt.Sprint(logs); len(secret) < 20 || strings.Contains(text, secret) {
				t.Errorf("the secret part %q is in the trace or a log:\n%s", secret, text)
			}
		})
	}
}

// reference saves a picture of the user for a goal in dir.
func reference(t *testing.T, dir, name string) provider.Image {
	t.Helper()
	path, err := session.SavePicture(dir, "s1", pngOf(56, 28))
	if err != nil {
		t.Fatal(err)
	}
	return provider.Image{Path: path, Name: name, MediaType: "image/png", Width: 56, Height: 28}
}

func TestPicturesOfTheUserStay(t *testing.T) {
	t.Setenv("MUXON_HOME", t.TempDir())
	dir := t.TempDir()
	prov := &stepProvider{steps: shots(t, 6, answer)}
	cfg := pictureConfig(t, dir, prov, yes(true))
	cfg.Pictures = []provider.Image{reference(t, dir, "a.jpg"), reference(t, dir, "b\n.jpg")}
	cfg.OnEvent = func(ev observability.Event) {
		if ev.Type == "vision.off" {
			t.Error("the user is told that the model sees nothing")
		}
	}
	out, err := Run(t.Context(), cfg)
	if err != nil || out.State != StateDone {
		t.Fatalf("Run() = %+v, %v", out, err)
	}
	goalOf := func(req provider.Request) provider.Message {
		i := slices.IndexFunc(req.Messages, func(m provider.Message) bool { return m.Role == "user" && len(m.Images) > 0 })
		if i < 0 {
			t.Fatalf("the request has no picture of the user:\n%s", historyText(req.Messages))
		}
		return req.Messages[i]
	}
	for i, req := range prov.requests {
		if msg := goalOf(req); len(msg.Sendable()) != 2 || !strings.HasSuffix(msg.Content, `[Pictures from the user, in this order: "a.jpg", "b\n.jpg"]`) {
			t.Errorf("request %d has %+v", i, msg)
		}
	}
	if strings.Contains(historyText(out.History), "Pictures from the user") {
		t.Error("the names became a part of what the user wrote")
	}

	next := &stepProvider{steps: []step{answer}}
	cfg.Provider, cfg.History, cfg.ChatID = next, out.History, out.ChatID
	cfg.Pictures = nil
	for i := range MaxGoalPictures - 1 {
		cfg.Pictures = append(cfg.Pictures, reference(t, dir, fmt.Sprint(i)))
	}
	if _, err := Run(t.Context(), cfg); err != nil {
		t.Fatal(err)
	}
	if msg := goalOf(next.requests[0]); len(msg.Images) != MaxGoalPictures-1 || !strings.Contains(historyText(next.requests[0].Messages), "it is an older one") {
		t.Errorf("the next goal has %d pictures", len(msg.Images))
	}
}

func TestUserHearsThatTheModelSeesNoPictures(t *testing.T) {
	for name, vision := range map[string]*bool{"off": yes(false), "unknown": nil} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("MUXON_HOME", t.TempDir())
			dir := t.TempDir()
			prov := &stepProvider{steps: []step{answer}}
			cfg := pictureConfig(t, dir, prov, vision)
			cfg.Pictures = []provider.Image{reference(t, dir, "a.jpg")}
			var told []string
			cfg.OnEvent = func(ev observability.Event) {
				if ev.Type == "vision.off" {
					told = append(told, ev.ModelID)
				}
			}
			if _, err := Run(t.Context(), cfg); err != nil {
				t.Fatal(err)
			}
			if want := []string{workerOf(t, cfg.Manifest).Model}; !slices.Equal(told, want) {
				t.Errorf("the user hears about %q, want %q", told, want)
			}
			if text := historyText(prov.requests[0].Messages); !strings.Contains(text, "[No picture here: you can't see pictures]") {
				t.Errorf("the model is not told:\n%s", text)
			}
		})
	}
}
