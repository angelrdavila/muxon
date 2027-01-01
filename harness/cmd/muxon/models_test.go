package main

import (
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/angelrdavila/muxon/harness/internal/config"
)

func TestModelsList(t *testing.T) {
	t.Setenv("MUXON_HOME", t.TempDir())
	var buf bytes.Buffer
	modelsListCmd.SetOut(&buf)
	modelsListCmd.SetErr(&buf)
	if err := modelsListCmd.RunE(modelsListCmd, nil); err != nil {
		t.Fatal(err)
	}
	m, err := config.LoadMergedManifest()
	if err != nil {
		t.Fatal(err)
	}
	w, err := m.ResolveRole("worker")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), w.ID) {
		t.Fatalf("%s", buf.String())
	}
}

func TestModelsListAll(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `{"data":[{"id":"org/one","pricing":{"prompt":"0.000001","completion":"0.000002"}},{"id":"org/two"},{"id":"org/draw","type":"image"}]}`)
	}))
	t.Cleanup(srv.Close)
	home := t.TempDir()
	t.Setenv("MUXON_HOME", home)
	t.Setenv("ZORP_KEY", "k")
	if err := os.WriteFile(filepath.Join(home, "catalog.json"), fmt.Appendf(nil, `{"providers":{"zorp":{"base_url":%q,"api_key_env":"ZORP_KEY"}}}`, srv.URL), 0o600); err != nil {
		t.Fatal(err)
	}
	list := func(args ...string) (string, error) {
		var buf bytes.Buffer
		modelsListCmd.SetOut(&buf)
		modelsListCmd.SetErr(&buf)
		modelsListCmd.SetContext(t.Context())
		err := modelsListCmd.RunE(modelsListCmd, args)
		return buf.String(), err
	}
	got, err := list("zorp")
	if err != nil {
		t.Fatal(err)
	}
	if want := "zorp/org/one  $1.00 in / $2.00 out per 1M\nzorp/org/two  price unknown\n"; got != want {
		t.Errorf("it prints\n%s\nwant\n%s", got, want)
	}
	if got, err := list("no-such-model"); err == nil {
		t.Errorf("without a match it prints %q and no error", got)
	}
}
