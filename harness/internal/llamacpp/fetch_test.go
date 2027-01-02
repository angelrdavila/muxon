package llamacpp

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/angelrdavila/muxon/harness/internal/testutil"
)

// shaky is a site whose connections end after a part of the file.
type shaky struct {
	content []byte
	// chunk is how much each answer has, or 0 for everything.
	chunk    int
	noRanges bool
	asked    []string
}

func (s *shaky) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.asked = append(s.asked, r.Header.Get("Range"))
	from := 0
	if _, err := fmt.Sscanf(r.Header.Get("Range"), "bytes=%d-", &from); err != nil || s.noRanges {
		from = 0
	}
	rest := s.content[from:]
	w.Header().Set("ETag", `"one"`)
	w.Header().Set("Content-Length", fmt.Sprint(len(rest)))
	if from > 0 {
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", from, len(s.content)-1, len(s.content)))
		w.WriteHeader(http.StatusPartialContent)
	}
	if s.chunk > 0 && len(rest) > s.chunk {
		rest = rest[:s.chunk]
	}
	_, _ = w.Write(rest)
}

func testWeb() web {
	w := newWeb()
	w.pause = time.Millisecond
	return w
}

func TestFetch(t *testing.T) {
	content := append(testutil.ModelFile(1, nil), bytes.Repeat([]byte("zorp"), 1000)...)
	sum := sha256.Sum256(content)
	good := hex.EncodeToString(sum[:])
	tests := []struct {
		name   string
		site   shaky
		sha256 string
		// begun is what an earlier call left.
		begun string
		err   string
		first string
	}{
		{name: "at once", site: shaky{content: content}, sha256: good},
		{name: "in pieces", site: shaky{content: content, chunk: 900}, sha256: good},
		{name: "in pieces without a checksum", site: shaky{content: content, chunk: 900}},
		{name: "go on", site: shaky{content: content}, sha256: good, begun: string(content[:100]), first: "bytes=100-"},
		{name: "a site that can't go on", site: shaky{content: content, noRanges: true}, sha256: good, begun: string(content[:100]), first: "bytes=100-"},
		{name: "wrong start", site: shaky{content: content}, sha256: good, begun: "nonsense", first: "bytes=8-", err: "checksum"},
		{name: "damaged", site: shaky{content: content}, sha256: strings.Repeat("0", 64), err: "checksum"},
		{name: "a page", site: shaky{content: []byte("<html>sign in</html>")}, err: "it is not a GGUF model file, but text/html"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := httptest.NewServer(&tt.site)
			defer srv.Close()
			dest := filepath.Join(t.TempDir(), "a", "zorp.gguf")
			if tt.begun != "" {
				writeFiles(t, filepath.Dir(dest), map[string][]byte{"zorp.gguf.part": []byte(tt.begun)})
			}
			var last int64
			_, err := testWeb().fetch(t.Context(), request{link: srv.URL, dest: dest, sha256: tt.sha256, model: true}, func(done, _ int64) { last = done })
			if tt.site.asked[0] != tt.first {
				t.Errorf("the first request asks for %q, want %q", tt.site.asked[0], tt.first)
			}
			left, _ := filepath.Glob(filepath.Join(filepath.Dir(dest), "*.part"))
			if len(left) > 0 {
				t.Errorf("left behind: %q", left)
			}
			got, readErr := os.ReadFile(dest)
			if tt.err != "" {
				if err == nil || !strings.Contains(err.Error(), tt.err) || readErr == nil {
					t.Errorf("fetch = %v, file: %v; want an error with %q and no file", err, readErr, tt.err)
				}
				return
			}
			if err != nil || !bytes.Equal(got, content) || last != int64(len(content)) {
				t.Errorf("fetch = %v with %d bytes, told of %d; want %d", err, len(got), last, len(content))
			}
		})
	}
}

func TestFetchGivesUp(t *testing.T) {
	tests := []struct {
		status, requests int
		want             string
	}{
		{http.StatusNotFound, 1, "404"},
		{http.StatusForbidden, 1, "HF_TOKEN"},
		{http.StatusBadGateway, maxTries, "502"},
	}
	for _, tt := range tests {
		asked := 0
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			asked++
			w.WriteHeader(tt.status)
		}))
		_, err := testWeb().fetch(t.Context(), request{link: srv.URL, dest: filepath.Join(t.TempDir(), "x")}, func(int64, int64) {})
		srv.Close()
		if err == nil || !strings.Contains(err.Error(), tt.want) || asked != tt.requests {
			t.Errorf("status %d: %v after %d requests, want %q after %d", tt.status, err, asked, tt.want, tt.requests)
		}
	}
}

func TestStopAndGoOn(t *testing.T) {
	model := append(testutil.ModelFile(1, nil), make([]byte, 100_000)...)
	hub := testutil.NewModelHub(t, map[string][]byte{"ada/zorp/zorp.gguf": model})
	e := testEngine(t, testutil.LlamaWorks)
	release := hub.Hold()
	defer release()
	ctx, stop := context.WithCancel(t.Context())
	_, err := e.Add(ctx, "ada/zorp", func(p Progress) {
		if p.Total != int64(len(model)) || p.Name != "zorp" {
			t.Errorf("progress = %+v", p)
		}
		// The first news can be about a few bytes only.
		if p.Done > int64(len(model))/3 {
			stop()
		}
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("a stopped download returns %v", err)
	}
	if found, err := e.Inventory(); err != nil || len(found.Entries) != 0 {
		t.Errorf("after stopping there is %+v, %v", found, err)
	}
	release()
	var first int64
	added, err := e.Add(t.Context(), "ada/zorp", func(p Progress) {
		if first == 0 {
			first = p.Done
		}
	})
	if err != nil || len(added.Models) != 1 || added.Models[0] != "zorp" {
		t.Fatalf("Add = %+v, %v", added, err)
	}
	if first <= int64(len(model))/3 {
		t.Errorf("the second download starts again: %d of %d bytes at first", first, len(model))
	}
}
