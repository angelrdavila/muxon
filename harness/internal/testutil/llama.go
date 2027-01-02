package testutil

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

const llamaMark = "MUXON_TEST_LLAMA_SERVER"

// The ways in which the program of [LlamaServer] works.
const (
	LlamaWorks = "works"
	// LlamaOld is a version that can't run several models.
	LlamaOld = "old"
	// LlamaEnds is one that ends at once with an error.
	LlamaEnds = "ends"
)

// LlamaServer makes muxon run a stand-in for llama-server, which is the test binary itself.
// It answers with the name of the model, after "heard by" if it got sound, and can't load a model with "broken" in its name.
// The caller must stop the servers of muxon at the end of the test.
func LlamaServer(t testing.TB, how string) {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv(llamaMark, how)
	settings := fmt.Sprintf("[llamacpp]\npath = %q\n", filepath.ToSlash(self))
	if err := os.WriteFile(filepath.Join(os.Getenv("MUXON_HOME"), "config.toml"), []byte(settings), 0o600); err != nil {
		t.Fatal(err)
	}
}

// MarkLlamaServer is [LlamaServer] for a test that installs a copy of the test binary.
func MarkLlamaServer(t testing.TB, how string) { t.Setenv(llamaMark, how) }

func init() {
	how := os.Getenv(llamaMark)
	switch {
	case how == "" || len(os.Args) < 2:
		return
	case os.Args[1] == "--help" && how == LlamaOld:
		fmt.Println("usage: llama-server --model FILE")
	case os.Args[1] == "--help":
		fmt.Println("usage: llama-server --models-preset FILE")
	case !slices.Contains(os.Args, "--models-preset"):
		return
	case how == LlamaEnds:
		fmt.Println("0.01.000 I it starts\n0.02.000 E the zorp is missing")
		os.Exit(3)
	default:
		llama := &llamaServer{preset: argAfter("--models-preset"), failed: map[string]bool{}}
		fmt.Println(http.ListenAndServe(argAfter("--host")+":"+argAfter("--port"), llama))
		os.Exit(1)
	}
	os.Exit(0)
}

func argAfter(flag string) string {
	if at := slices.Index(os.Args, flag); at >= 0 && at+1 < len(os.Args) {
		return os.Args[at+1]
	}
	return ""
}

type llamaServer struct {
	preset string
	mu     sync.Mutex
	models []string
	failed map[string]bool
}

func (l *llamaServer) read() {
	text, _ := os.ReadFile(l.preset) // No file is the same as no models.
	l.models = nil
	for line := range strings.Lines(string(text)) {
		name, isTitle := strings.CutPrefix(strings.TrimSpace(line), "[")
		if name = strings.TrimSuffix(name, "]"); isTitle && name != "*" {
			l.models = append(l.models, name)
		}
	}
}

func (l *llamaServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if r.Header.Get("Authorization") != "Bearer "+os.Getenv("LLAMA_API_KEY") {
		http.Error(w, `{"error":{"message":"wrong key"}}`, http.StatusUnauthorized)
		return
	}
	if l.models == nil || r.URL.Query().Get("reload") == "1" {
		l.read()
	}
	if strings.HasSuffix(r.URL.Path, "/models") {
		var list []map[string]any
		for _, name := range l.models {
			list = append(list, map[string]any{"id": name, "status": map[string]any{"failed": l.failed[name]}})
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": list})
		return
	}
	var ask struct {
		Model    string
		Stream   bool
		Messages json.RawMessage
	}
	_ = json.NewDecoder(r.Body).Decode(&ask)
	answer := ask.Model
	if bytes.Contains(ask.Messages, []byte(`"input_audio"`)) {
		answer = "heard by " + ask.Model
	}
	switch {
	case ask.Model == "end":
		os.Exit(1)
	case !slices.Contains(l.models, ask.Model):
		http.Error(w, `{"error":{"message":"model not found"}}`, http.StatusNotFound)
	case strings.Contains(ask.Model, "broken"):
		l.failed[ask.Model] = true
		fmt.Println("1.02.003 E the file is damaged")
		http.Error(w, `{"error":{"message":"model failed to load"}}`, http.StatusInternalServerError)
	case ask.Stream:
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":%q}}]}\n\ndata: {\"choices\":[{\"delta\":{},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n", ask.Model)
	default:
		_, _ = fmt.Fprintf(w, `{"choices":[{"message":{"content":%q},"finish_reason":"stop"}]}`, answer)
	}
}

// ModelFile returns a small file that starts like a model for llama.cpp. more are further
// facts that it states about itself.
func ModelFile(context int, more map[string]string) []byte {
	var out bytes.Buffer
	number := func(n any) { _ = binary.Write(&out, binary.LittleEndian, n) }
	text := func(s string) {
		number(uint64(len(s)))
		out.WriteString(s)
	}
	facts := map[string]string{"general.architecture": "zorp"}
	maps.Copy(facts, more)
	out.WriteString("GGUF")
	number(uint32(3))
	number(uint64(0))
	number(uint64(len(facts) + 2))
	text("tokenizer.ggml.tokens")
	number(uint32(9))
	number(uint32(8))
	number(uint64(2))
	text("a")
	text("b")
	for _, key := range slices.Sorted(maps.Keys(facts)) {
		text(key)
		number(uint32(8))
		text(facts[key])
	}
	text(facts["general.architecture"] + ".context_length")
	number(uint32(4))
	number(uint32(context))
	return out.Bytes()
}

// ModelHub is a site like Hugging Face.
type ModelHub struct {
	URL string
	// Files are the contents by the path owner/model/file.
	Files map[string][]byte

	mu   sync.Mutex
	keys []string
	hold chan struct{}
}

// NewModelHub starts a hub, where muxon then looks for models that have no link.
func NewModelHub(t testing.TB, files map[string][]byte) *ModelHub {
	t.Helper()
	hub := &ModelHub{Files: files}
	srv := httptest.NewServer(hub)
	t.Cleanup(srv.Close)
	hub.URL = srv.URL
	t.Setenv("HF_ENDPOINT", srv.URL)
	return hub
}

// Hold makes the hub send only a part of each file until the caller calls release.
func (h *ModelHub) Hold() (release func()) {
	h.mu.Lock()
	defer h.mu.Unlock()
	hold := make(chan struct{})
	h.hold = hold
	return sync.OnceFunc(func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		close(hold)
		h.hold = nil
	})
}

// Keys returns the keys that requests had since the last call.
func (h *ModelHub) Keys() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	keys := h.keys
	h.keys = nil
	return keys
}

func (h *ModelHub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h.mu.Lock()
	h.keys = append(h.keys, r.Header.Get("Authorization"))
	hold := h.hold
	h.mu.Unlock()
	path := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	if len(path) == 6 && path[0] == "api" && path[4] == "tree" {
		h.list(w, path[2]+"/"+path[3]+"/")
		return
	}
	if len(path) < 5 || path[2] != "resolve" {
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, "<html>a page</html>")
		return
	}
	content, ok := h.Files[path[0]+"/"+path[1]+"/"+strings.Join(path[4:], "/")]
	if !ok {
		w.Header().Set("X-Error-Message", "Entry not found")
		w.WriteHeader(http.StatusNotFound)
		return
	}
	if hold != nil {
		w.Header().Set("Content-Length", fmt.Sprint(len(content)))
		_, _ = w.Write(content[:len(content)/2])
		w.(http.Flusher).Flush()
		select {
		case <-hold:
			_, _ = w.Write(content[len(content)/2:])
		case <-r.Context().Done():
		}
		return
	}
	http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(content))
}

func (h *ModelHub) list(w http.ResponseWriter, repo string) {
	var out []map[string]any
	for _, name := range slices.Sorted(maps.Keys(h.Files)) {
		if path, ok := strings.CutPrefix(name, repo); ok {
			sum := sha256.Sum256(h.Files[name])
			out = append(out, map[string]any{
				"type": "file", "path": path, "size": len(h.Files[name]), "lfs": map[string]string{"oid": hex.EncodeToString(sum[:])},
			})
		}
	}
	w.Header().Set("Content-Type", "application/json")
	if out == nil {
		w.WriteHeader(http.StatusNotFound)
		fmt.Fprint(w, `{"error":"Repository not found."}`)
		return
	}
	_ = json.NewEncoder(w).Encode(out)
}
