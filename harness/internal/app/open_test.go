package app

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/angelrdavila/muxon/harness/internal/config"
	"github.com/angelrdavila/muxon/harness/internal/provider"
)

func TestOpenAndReconnect(t *testing.T) {
	url := serve(t, http.StatusOK, `{"choices":[{"message":{"content":"ok"},"finish_reason":"stop"}]}`)
	setupProviders(t, `{"providers":{"zorp":{"base_url":"`+url+`"}},"models":[{"id":"zorp-1","provider":"zorp","model":"zorp-1"}]}`)
	storeKey(t, "zorp")
	remember(t, "zorp", "zorp-1")
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "muxon.toml"), []byte("[security]\npermission = \"read\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	s, start, err := Open(OpenOptions{Workspace: dir, Version: "test"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	if start.Reconnect != "zorp" || s.Permission() != "read" || s.Workspace() != dir || s.Trusted() {
		t.Fatalf("reconnect %q, permission %q, workspace %q, trusted %t", start.Reconnect, s.Permission(), s.Workspace(), s.Trusted())
	}
	if err := s.Reconnect(t.Context(), start.Reconnect); err != nil {
		t.Fatal(err)
	}
	if conn := s.Connection(); conn.Provider == nil || conn.Model != "zorp-1" {
		t.Errorf("connection = %+v", conn)
	}
	if err := s.Reconnect(t.Context(), "gone"); err == nil {
		t.Error("connected to a provider that does not exist")
	}
}

// openSession opens a session and closes it when the test ends.
func openSession(t *testing.T, opt OpenOptions) (*Session, Start) {
	t.Helper()
	opt.Version = "test"
	s, start, err := Open(opt)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	return s, start
}

// answering is a provider with a chat API that records the session header of each
// request.
func answering(t *testing.T) (url string, requests func() []string) {
	t.Helper()
	var (
		mu   sync.Mutex
		seen []string
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		seen = append(seen, r.Header.Get("X-Zorp-Session"))
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"ok"},"finish_reason":"stop"}]}`))
	}))
	t.Cleanup(srv.Close)
	return srv.URL, func() []string {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(seen)
	}
}

func TestOpenKeepsTheConnection(t *testing.T) {
	url, requests := answering(t)
	catalog := func(url string, price int) string {
		return fmt.Sprintf(`{"providers":{"zorp":{"base_url":%q,"session_header":"X-Zorp-Session"}},
			"models":[{"id":"zorp-1","provider":"zorp","model":"one","input_per_m":%d,"output_per_m":1}]}`, url, price)
	}
	setupProviders(t, catalog(url, 1))
	storeKey(t, "zorp")
	remember(t, "zorp", "one")
	dir := t.TempDir()
	first, start := openSession(t, OpenOptions{Workspace: dir})
	if start.Reconnect != "zorp" {
		t.Fatalf("the first session reconnects to %q", start.Reconnect)
	}
	if err := first.Reconnect(t.Context(), start.Reconnect); err != nil {
		t.Fatal(err)
	}
	checks := len(requests())

	home, err := config.MuxonHome()
	if err != nil {
		t.Fatal(err)
	}
	save := func(catalog string) {
		if err := os.WriteFile(filepath.Join(home, "catalog.json"), []byte(catalog), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	save(catalog(url, 7))
	second, start := openSession(t, OpenOptions{Workspace: dir, Connection: first.Connection()})
	conn := second.Connection()
	if start.Reconnect != "" || conn.Provider == nil || conn.Model != "one" || len(requests()) != checks {
		t.Fatalf("the second session reconnects to %q, connection %+v, %d new requests", start.Reconnect, conn, len(requests())-checks)
	}
	if price := conn.ModelPrice("one"); !strings.HasPrefix(price, "$7.00") {
		t.Errorf("the second session has the old settings: price %q", price)
	}
	for _, s := range []*Session{second, first} {
		request := provider.Request{ModelID: "one", Messages: []provider.Message{{Role: "user", Content: "hi"}}}
		if _, err := s.Connection().Provider.Complete(t.Context(), request); err != nil {
			t.Fatal(err)
		}
	}
	if got := requests()[checks:]; !slices.Equal(got, []string{second.ID(), first.ID()}) {
		t.Errorf("the requests are of sessions %q, want %q", got, []string{second.ID(), first.ID()})
	}

	for name, change := range map[string]func(){
		"another address":  func() { save(catalog(url+"/v2", 7)) },
		"another model":    func() { remember(t, "zorp", "two") },
		"another provider": func() { storeKey(t, "openai"); remember(t, "openai", "") },
	} {
		save(catalog(url, 7))
		remember(t, "zorp", "one")
		change()
		if _, start := openSession(t, OpenOptions{Workspace: dir, Connection: second.Connection()}); start.Reconnect == "" {
			t.Errorf("%s: the old connection is still used", name)
		}
	}
	if _, start := openSession(t, OpenOptions{Workspace: dir}); start.Reconnect == "" {
		t.Error("without a connection there is nothing to keep")
	}
}

func TestOpenKeepsALocalConnection(t *testing.T) {
	var asked atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked.Add(1)
		if strings.HasSuffix(r.URL.Path, "/tags") {
			_ = json.NewEncoder(w).Encode(map[string]any{"models": []map[string]any{{"name": "zorp:7b", "model": "zorp:7b"}, {"name": "blip:1b", "model": "blip:1b"}}})
			return
		}
		_, _ = w.Write([]byte(`{"capabilities":["completion","tools"],"model_info":{"zorp.context_length":32768}}`))
	}))
	t.Cleanup(srv.Close)
	setupProviders(t, "")
	t.Setenv("OLLAMA_HOST", srv.URL)
	remember(t, "ollama", "blip:1b")
	first, start := openSession(t, OpenOptions{Workspace: t.TempDir()})
	if err := first.Reconnect(t.Context(), start.Reconnect); err != nil {
		t.Fatal(err)
	}
	before := asked.Load()
	second, start := openSession(t, OpenOptions{Workspace: t.TempDir(), Connection: first.Connection()})
	got, err := second.Connection().ModelDef("blip:1b")
	want, _ := first.Connection().ModelDef("blip:1b")
	if err != nil || start.Reconnect != "" || second.Connection().Model != "blip:1b" || got.Capabilities.ContextWindow != want.Capabilities.ContextWindow || asked.Load() != before {
		t.Errorf("reconnects to %q with model %+v (want %+v), %d new requests, %v", start.Reconnect, got, want, asked.Load()-before, err)
	}
}
