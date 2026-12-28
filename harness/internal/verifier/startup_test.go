package verifier

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestResolveStartup(t *testing.T) {
	tests := []struct {
		script string
		lock   string
		want   string
	}{
		{script: "next dev", want: "npm run dev -- -p 1"},
		{script: "next dev --turbopack", lock: "pnpm-lock.yaml", want: "pnpm run dev -p 1"},
		{script: "cross-env NODE_ENV=development next dev", want: "npm run dev -- -p 1"},
		{script: "vite", lock: "yarn.lock", want: "yarn run dev --port 1 --strictPort"},
		{script: "vite --host", want: "npm run dev -- --port 1 --strictPort"},
		{script: "astro dev", want: "npm run dev -- --port 1"},
		{script: "vite build --watch"},
		{script: "astro"},
		{script: "node server.js"},
		{script: "next dev & node api.js"},
		{script: ""},
	}
	for _, tt := range tests {
		t.Run(tt.script, func(t *testing.T) {
			dir := t.TempDir()
			files := map[string]string{"package.json": fmt.Sprintf(`{"scripts":{"dev":%q}}`, tt.script)}
			if tt.lock != "" {
				files[tt.lock] = ""
			}
			for name, body := range files {
				if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			startup, ok := ResolveStartup(dir)
			got := ""
			if ok {
				got = strings.Join(startup.argv("1"), " ")
			}
			if got != tt.want {
				t.Errorf("ResolveStartup() = %q, want %q", got, tt.want)
			}
		})
	}
	if _, ok := ResolveStartup(t.TempDir()); ok {
		t.Error("ResolveStartup() found a server without package.json")
	}
}

const serverModeKey = "MUXON_TEST_SERVER"

// TestServerProcess is the dev server that startup tests run.
func TestServerProcess(t *testing.T) {
	mode := os.Getenv(serverModeKey)
	switch mode {
	case "":
		t.Skip("only runs as a subprocess")
	case "crash":
		fmt.Println("Error: Cannot find module 'next'")
		os.Exit(1)
	case "second":
		fmt.Println("Another next dev server is already running.")
		os.Exit(1)
	case "silent":
		time.Sleep(time.Minute)
	}
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case mode == "error", r.URL.Path == "/broken":
			fmt.Println("Error: page is broken")
			w.WriteHeader(http.StatusInternalServerError)
		case mode == "redirect":
			http.Redirect(w, r, "/broken", http.StatusFound)
		case mode == "away":
			http.Redirect(w, r, "http://login.invalid/", http.StatusFound)
		case mode == "missing":
			w.WriteHeader(http.StatusNotFound)
		}
	})
	if err := http.ListenAndServe("localhost:"+os.Getenv("PORT"), handler); err != nil { //nolint:gosec // G114: test server
		t.Fatal(err)
	}
}

func checkTestServer(t *testing.T, ctx context.Context, mode string, limit time.Duration) (StartupResult, string, error) {
	t.Helper()
	t.Setenv(serverModeKey, mode)
	port, err := freePort()
	if err != nil {
		t.Fatal(err)
	}
	res, err := checkServer(ctx, t.TempDir(), []string{os.Args[0], "-test.run=^TestServerProcess$"}, port, nil, limit)
	return res, port, err
}

func TestCheckServer(t *testing.T) {
	tests := []struct {
		mode    string
		limit   time.Duration
		passed  bool
		skipped bool
		excerpt string
	}{
		{mode: "ok", passed: true},
		{mode: "missing", passed: true},
		{mode: "away", passed: true},
		{mode: "error", excerpt: "returned 500"},
		{mode: "redirect", excerpt: "page is broken"},
		{mode: "crash", excerpt: "Cannot find module"},
		{mode: "silent", limit: time.Second, excerpt: "did not answer"},
		{mode: "second", skipped: true},
	}
	for _, tt := range tests {
		t.Run(tt.mode, func(t *testing.T) {
			limit := tt.limit
			if limit == 0 {
				limit = 30 * time.Second
			}
			res, port, err := checkTestServer(t, context.Background(), tt.mode, limit)
			if err != nil {
				t.Fatal(err)
			}
			if res.Passed != tt.passed || (res.Skipped != "") != tt.skipped || !strings.Contains(res.Excerpt, tt.excerpt) {
				t.Errorf("checkServer() = %+v", res)
			}
			if _, err := requestStatus(context.Background(), startupClient(), "http://localhost:"+port+"/"); err == nil {
				t.Error("the server still answers after the check")
			}
		})
	}
}

func TestCheckServerCancelled(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	if _, _, err := checkTestServer(t, ctx, "silent", 30*time.Second); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("err = %v, want the context's error", err)
	}
}
