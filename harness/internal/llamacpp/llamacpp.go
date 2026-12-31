// Package llamacpp sets up and runs a local llama.cpp server and registers it
// with muxon as a provider.
//
// llama.cpp's llama-server exposes an OpenAI-compatible API, so a llama.cpp
// provider is just an openai_chat provider pointing at a local URL. This
// package handles the parts that are not a provider: getting the server binary,
// downloading a model, starting the server, and registering the endpoint.
package llamacpp

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/PLACEHOLDER/muxon/harness/internal/config"
)

// Server is a running llama-server process.
type Server struct {
	// URL is the base URL of the OpenAI-compatible API, e.g. http://127.0.0.1:8080.
	URL string
	// PID is the process id of llama-server.
	PID int
	// Model is the model file the server loaded.
	Model string
}

// Options configures a setup run.
type Options struct {
	// Binary is the path to an existing llama-server. When empty, Install is used.
	Binary string
	// Model is a local GGUF path or a Hugging Face URL to download.
	Model string
	// Port is the port for llama-server. Zero picks a free port.
	Port int
	// ProviderID is the catalog id for the registered provider.
	ProviderID string
	// Title is the display name for the provider.
	Title string
	// Context is the context window size to pass to llama-server.
	Context int
	// Threads is the number of CPU threads. Zero lets llama.cpp decide.
	Threads int
	// GPU says whether to offload layers to the GPU.
	GPU bool
}

// InstallResult describes where the server binary came from.
type InstallResult struct {
	// Path is the location of the llama-server binary.
	Path string
	// Version is the release tag, e.g. b13866.
	Version string
	// Downloaded is true when the binary was fetched, false when one already
	// existed on disk or in PATH.
	Downloaded bool
}

// Install locates or downloads a llama-server binary for this machine.
//
// It prefers a binary already on PATH. Otherwise it downloads the latest GitHub
// release build for the current OS and architecture into the muxon cache and
// returns its path.
func Install(ctx context.Context) (InstallResult, error) {
	if p, err := exec.LookPath("llama-server"); err == nil {
		return InstallResult{Path: p}, nil
	}
	return downloadRelease(ctx)
}

// DownloadModel fetches a GGUF model from a Hugging Face URL or a local path and
// returns the local file path.
func DownloadModel(ctx context.Context, url string, dest string) (string, error) {
	if isLocalFile(url) {
		return url, nil
	}
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return "", err
	}
	tmp := dest + ".part"
	if err := downloadFile(ctx, url, tmp); err != nil {
		return "", err
	}
	if err := os.Rename(tmp, dest); err != nil {
		return "", err
	}
	return dest, nil
}

// Serve starts llama-server with the given model and waits until it answers.
func Serve(ctx context.Context, binary string, model string, opts Options) (*Server, error) {
	args := []string{"--model", model, "--host", "127.0.0.1"}
	if opts.Port > 0 {
		args = append(args, "--port", fmt.Sprint(opts.Port))
	}
	if opts.Context > 0 {
		args = append(args, "--ctx-size", fmt.Sprint(opts.Context))
	}
	if opts.Threads > 0 {
		args = append(args, "--threads", fmt.Sprint(opts.Threads))
	}
	if opts.GPU {
		args = append(args, "--gpu-layers", "999")
	}

	proc, err := startProcess(ctx, binary, args)
	if err != nil {
		return nil, err
	}

	url := fmt.Sprintf("http://127.0.0.1:%d", opts.Port)
	if err := waitForReady(ctx, url, 60*time.Second); err != nil {
		kill(proc)
		return nil, err
	}

	return &Server{URL: url, PID: proc.Pid, Model: model}, nil
}

// RegisterProvider saves a provider entry for a running llama-server into the
// user's catalog.
func RegisterProvider(id string, baseURL string, title string, modelName string) error {
	def := config.ProviderDef{
		API:          "openai_chat",
		BaseURL:      baseURL,
		Title:        title,
		DefaultModel: modelName,
	}
	return config.SaveProvider(id, def)
}

func isLocalFile(p string) bool {
	return !strings.HasPrefix(p, "http://") && !strings.HasPrefix(p, "https://")
}

func waitForReady(ctx context.Context, url string, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		resp, err := http.Get(url + "/health")
		if err == nil {
			resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return nil
			}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(500 * time.Millisecond):
		}
	}
	return fmt.Errorf("llama-server did not become ready at %s within %s", url, timeout)
}