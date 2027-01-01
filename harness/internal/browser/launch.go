package browser

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/chromedp/cdproto/browser"
	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/chromedp"

	"github.com/angelrdavila/muxon/harness/internal/subproc"
)

const (
	// startLimit leaves time for the first start on a slow or busy computer, which has to load
	// the whole browser from the disk.
	startLimit = time.Minute
	// startTries is how often a browser is started that ends before it answers. An update
	// that replaces its files at that moment makes the system end it.
	startTries = 3
	startPause = time.Second
	// removeLimit bounds how often the profile is deleted again, because a part of the
	// browser that is just ending can still write to it.
	removeLimit = 5 * time.Second
	removePause = 50 * time.Millisecond
	keptOutput  = 8 << 10
	shownOutput = 1000
)

// flags start the browser quietly, without the user's keychain and without anything that
// goes to a site before muxon allowed it.
var flags = []string{
	"--no-first-run",
	"--no-startup-window",
	"--no-default-browser-check",
	"--enable-automation",
	"--use-mock-keychain",
	"--password-store=basic",
	"--deny-permission-prompts",
	"--disable-back-forward-cache",
	"--disable-background-networking",
	"--disable-background-timer-throttling",
	"--disable-backgrounding-occluded-windows",
	"--disable-breakpad",
	"--disable-component-extensions-with-background-pages",
	"--disable-component-update",
	"--disable-default-apps",
	"--disable-extensions",
	"--disable-renderer-backgrounding",
	"--disable-search-engine-choice-screen",
	"--disable-sync",
	"--metrics-recording-only",
	"--window-size=1280,800",
	"--disable-features=" + strings.Join([]string{
		// HTTPS upgrades open another address than the one that was approved.
		"HttpsUpgrades", "HttpsFirstBalancedModeAutoEnable",
		"MediaRouter", "OptimizationHints", "Prerender2", "Translate",
	}, ","),
	// Whatever a page loads, no link-local address is reached by its number.
	"--host-resolver-rules=" + strings.Join([]string{
		"MAP 169.254.* ~NOTFOUND", "MAP ::ffff:a9fe:* ~NOTFOUND",
		"MAP fe8*:* ~NOTFOUND", "MAP fe9*:* ~NOTFOUND", "MAP fea*:* ~NOTFOUND", "MAP feb*:* ~NOTFOUND",
	}, ","),
}

// offline keeps pages away from other computers, by name and by number. A profile with
// noCalls makes no direct connections to other browsers either.
const offline = "--host-resolver-rules=MAP * ~NOTFOUND,EXCLUDE 127.0.0.1"

var noCalls = map[string]any{"ip_handling_policy": "disable_non_proxied_udp"}

// lists are the flags whose values add up. For every other flag the last one counts.
var lists = []string{"--disable-features", "--host-resolver-rules"}

// preferences are the settings of the profile. Number 2 stops the browser from
// connecting to a site in advance, for example when the mouse is on a link. Number 3
// refuses downloads.
var preferences = map[string]any{
	"net":                        map[string]any{"network_prediction_options": 2},
	"download_restrictions":      3,
	"credentials_enable_service": false,
	"profile":                    map[string]any{"password_manager_enabled": false},
}

// browserPreferences are the settings that do not belong to a profile. Without a scheme
// that it knows, the browser never asks for a password in a window of its own, which
// would block the page.
var browserPreferences = map[string]any{"auth": map[string]any{"schemes": "none"}}

// program is a running browser with a profile of its own.
type program struct {
	*conn
	process *subproc.Process
	output  *subproc.Tail
	profile string
	// ended is closed when nothing of the browser is left. removeErr is set before.
	ended     chan struct{}
	removeErr error
}

// errEndedAtOnce says that the browser ended before it answered.
var errEndedAtOnce = errors.New("it ended at once")

// launch starts the browser and returns when it answers. handler gets the events of each
// try. Nothing is left behind when it fails or when ctx ends first.
func launch(ctx context.Context, opt Options, handler func(*program) handler) (*program, error) {
	for try := 1; ; try++ {
		p, err := launchOnce(ctx, opt, handler)
		if try == startTries || !errors.Is(err, errEndedAtOnce) {
			return p, err
		}
		slog.Warn("the browser is started again", "err", err)
		select {
		case <-time.After(startPause):
		case <-ctx.Done():
			return nil, errors.Join(context.Cause(ctx), err)
		}
	}
}

func launchOnce(ctx context.Context, opt Options, handler func(*program) handler) (*program, error) {
	path, err := Find(opt.Path)
	if err != nil {
		return nil, err
	}
	profile, err := newProfile(opt.Offline)
	if err != nil {
		return nil, fmt.Errorf("make a profile for the browser: %w", err)
	}
	p, err := startProgram(path, profile, opt)
	if err != nil {
		return nil, errors.Join(fmt.Errorf("start %s: %w", path, err), removeAll(profile))
	}
	p.serve(handler(p))
	if err := p.greet(ctx); err != nil {
		return nil, fmt.Errorf("start %s: %w", path, err)
	}
	return p, nil
}

// greet waits for the first answer.
func (p *program) greet(ctx context.Context) error {
	limited, cancel := context.WithTimeoutCause(ctx, startLimit, fmt.Errorf("it did not answer in %s", startLimit))
	defer cancel()
	_, err := call(limited, p.conn, "", browser.GetVersion, cdp.Empty{})
	if err == nil {
		return nil
	}
	stopErr := p.stop()
	if ctx.Err() != nil {
		return errors.Join(context.Cause(ctx), stopErr)
	}
	if errors.Is(err, errLost) {
		err = errEndedAtOnce
		if state := p.process.State(); state != nil {
			err = fmt.Errorf("%w (%s)", errEndedAtOnce, state)
		}
	}
	if output := strings.TrimSpace(p.output.String()); output != "" {
		err = fmt.Errorf("%w. Its last output was %s", err, quoteEnd(output, shownOutput))
	}
	return errors.Join(err, stopErr)
}

func startProgram(path, profile string, opt Options) (*program, error) {
	in, commands, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	answers, out, err := os.Pipe()
	if err != nil {
		return nil, errors.Join(err, in.Close(), commands.Close())
	}
	p := &program{
		conn:   newConn(chromedp.NewPipeConn(answers, commands)),
		output: subproc.NewTail(keptOutput), profile: profile, ended: make(chan struct{}),
	}
	argv := slices.Concat([]string{path}, pipeArgs(in, out), arguments(profile, opt))
	p.process, err = subproc.Start(argv, subproc.Options{
		Dir: os.TempDir(), ScrubKeys: opt.ScrubKeys, Output: p.output, Files: []*os.File{in, out},
	})
	if err := errors.Join(err, in.Close(), out.Close()); err != nil {
		if p.process != nil {
			err = errors.Join(err, p.process.Stop())
		}
		return nil, errors.Join(err, p.transport.Close())
	}
	return p, nil
}

// serve reads events until the browser ends, and then clears up.
func (p *program) serve(handle handler) {
	go p.write()
	go p.read(handle)
	go func() {
		defer close(p.ended)
		<-p.process.Done()
		p.removeErr = errors.Join(p.transport.Close(), removeSockets(p.profile), removeAll(p.profile))
	}()
}

// stop ends the browser and returns when nothing of it is left.
func (p *program) stop() error {
	if err := p.process.Stop(); err != nil {
		return fmt.Errorf("stop the browser: %w", err)
	}
	<-p.ended
	<-p.lost
	return p.removeErr
}

func arguments(profile string, opt Options) []string {
	args := slices.Clone(flags)
	if !opt.Visible {
		args = append(args, "--headless", "--hide-scrollbars", "--mute-audio")
	}
	args = append(args, "--user-data-dir="+profile)
	extra := opt.Args
	if opt.Offline {
		extra = append(slices.Clone(extra), offline)
	}
	for _, arg := range extra {
		name, value, _ := strings.Cut(arg, "=")
		i := slices.IndexFunc(args, func(own string) bool { return strings.HasPrefix(own, name+"=") })
		if i >= 0 && slices.Contains(lists, name) {
			args[i] += "," + value
			continue
		}
		args = append(args, arg)
	}
	return args
}

func newProfile(offline bool) (string, error) {
	settings := maps.Clone(preferences)
	if offline {
		settings["webrtc"] = noCalls
	}
	profile, err := os.MkdirTemp("", "muxon-browser-")
	if err != nil {
		return "", err
	}
	err = os.Mkdir(filepath.Join(profile, "Default"), 0o700)
	for name, content := range map[string]any{
		filepath.Join("Default", "Preferences"): settings, "Local State": browserPreferences,
	} {
		if err == nil {
			err = writeJSON(filepath.Join(profile, name), content)
		}
	}
	if err != nil {
		return "", errors.Join(err, os.RemoveAll(profile))
	}
	return profile, nil
}

func writeJSON(path string, content any) error {
	raw, err := json.Marshal(content)
	if err != nil {
		return err
	}
	return os.WriteFile(path, raw, 0o600)
}

// removeSockets removes the folders that the links in the profile lead to. On Linux and macOS
// the browser puts a socket into a temporary folder outside of the profile, because the path
// of a socket has to be short, and leaves it behind when it does not end by itself. A folder
// with anything else than sockets and links stays.
func removeSockets(profile string) error {
	entries, err := os.ReadDir(profile)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	for _, entry := range entries {
		if entry.Type()&os.ModeSymlink == 0 {
			continue
		}
		target, readErr := os.Readlink(filepath.Join(profile, entry.Name()))
		if readErr != nil || !filepath.IsAbs(target) {
			err = errors.Join(err, readErr)
			continue
		}
		folder := filepath.Dir(target)
		found, readErr := os.ReadDir(folder)
		if errors.Is(readErr, os.ErrNotExist) {
			continue
		}
		foreign := slices.ContainsFunc(found, func(e os.DirEntry) bool { return e.Type()&(os.ModeSocket|os.ModeSymlink) == 0 })
		if readErr != nil || foreign {
			err = errors.Join(err, readErr)
			continue
		}
		err = errors.Join(err, removeAll(folder))
	}
	return err
}

func removeAll(folder string) error {
	deadline := time.Now().Add(removeLimit)
	for {
		err := os.RemoveAll(folder)
		if err == nil || time.Now().After(deadline) {
			return err
		}
		time.Sleep(removePause)
	}
}

// quoteEnd returns the last limit bytes of text, quoted.
func quoteEnd(text string, limit int) string {
	if len(text) > limit {
		text = "…" + strings.ToValidUTF8(text[len(text)-limit:], "")
	}
	return strconv.Quote(text)
}
