package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/PLACEHOLDER/muxon/harness/internal/config"
)

func TestConnectAndDisconnect(t *testing.T) {
	home := t.TempDir()
	t.Setenv("MUXON_HOME", home)
	config.SetSecretStore(config.NewMemoryKeyring())
	t.Cleanup(func() { config.SetSecretStore(nil) })
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer mxs_secret" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte(`{"data":[{"id":"auto"},{"id":"s"}],"muxon_server":{"test_records":true}}`))
	}))
	defer srv.Close()
	run := func(in string, args ...string) (string, error) {
		var out bytes.Buffer
		rootCmd.SetArgs(args)
		rootCmd.SetIn(strings.NewReader(in))
		rootCmd.SetOut(&out)
		rootCmd.SetErr(&out)
		t.Cleanup(func() {
			rootCmd.SetArgs(nil)
			rootCmd.SetIn(nil)
			rootCmd.SetOut(nil)
			rootCmd.SetErr(nil)
		})
		err := rootCmd.Execute()
		return out.String(), err
	}

	if _, err := run("wrong\n", "connect", srv.URL); err == nil {
		t.Error("a bad key was accepted")
	}
	if cat, _ := config.LoadCatalog(); len(cat.Providers) != 0 {
		t.Errorf("a failed login changed the catalog: %+v", cat)
	}
	out, err := run("mxs_secret\n", "connect", srv.URL)
	if err != nil || !strings.Contains(out, "company/auto  (default)") {
		t.Fatalf("connect = %q, %v", out, err)
	}
	if data, _ := os.ReadFile(filepath.Join(home, "catalog.json")); strings.Contains(string(data), "mxs_secret") {
		t.Error("the key is in the catalog")
	}
	if out, err := run("", "connect"); err != nil {
		t.Errorf("connect without an address = %q, %v; want a refresh", out, err)
	}
	if _, err := run("", "disconnect"); err != nil {
		t.Fatal(err)
	}
	if _, err := config.ResolveProviderKey("", "company"); err == nil {
		t.Error("the key is still saved")
	}
}

func TestSentInClear(t *testing.T) {
	for base, want := range map[string]bool{
		"https://muxon.acme.dev/v1": false, "http://muxon.acme.dev/v1": true, "http://10.0.0.5/v1": true,
		"http://localhost:8080/v1": false, "http://127.0.0.1:8080/v1": false, "http://[::1]/v1": false,
	} {
		if got := sentInClear(base); got != want {
			t.Errorf("sentInClear(%q) = %t, want %t", base, got, want)
		}
	}
}
