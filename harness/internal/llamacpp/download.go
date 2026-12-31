package llamacpp

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/PLACEHOLDER/muxon/harness/internal/config"
)

const releasesAPI = "https://api.github.com/repos/ggml-org/llama.cpp/releases/latest"

// releaseAsset is one file in a GitHub release.
type releaseAsset struct {
	Name string `json:"name"`
	BrowserDownloadURL string `json:"browser_download_url"`
}

type release struct {
	TagName string        `json:"tag_name"`
	Assets  []releaseAsset `json:"assets"`
}

// downloadRelease fetches the latest llama.cpp release binary for this machine.
func downloadRelease(ctx context.Context) (InstallResult, error) {
	rel, err := fetchRelease(ctx)
	if err != nil {
		return InstallResult{}, err
	}
	asset, err := pickAsset(rel.Assets)
	if err != nil {
		return InstallResult{}, err
	}

	dir, err := cacheDir()
	if err != nil {
		return InstallResult{}, err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return InstallResult{}, err
	}

	dest := filepath.Join(dir, asset.Name)
	if _, err := os.Stat(dest); err == nil {
		return InstallResult{Path: dest, Version: rel.TagName}, nil
	}

	tmp := dest + ".part"
	if err := downloadFile(ctx, asset.BrowserDownloadURL, tmp); err != nil {
		return InstallResult{}, err
	}
	if err := os.Rename(tmp, dest); err != nil {
		return InstallResult{}, err
	}
	if err := os.Chmod(dest, 0o755); err != nil {
		return InstallResult{}, err
	}
	return InstallResult{Path: dest, Version: rel.TagName, Downloaded: true}, nil
}

// pickAsset chooses the release binary that matches the current OS and arch.
func pickAsset(assets []releaseAsset) (releaseAsset, error) {
	osName := runtime.GOOS
	arch := runtime.GOARCH

	// Map Go's arch names to the release naming where they differ.
	switch arch {
	case "amd64":
		arch = "x64"
	case "arm64":
		// keep arm64
	}

	for _, a := range assets {
		n := strings.ToLower(a.Name)
		if !strings.Contains(n, osName) {
			continue
		}
		if !strings.Contains(n, arch) {
			continue
		}
		// Prefer the CUDA build on Windows/Linux when present, else the CPU build.
		return a, nil
	}
	return releaseAsset{}, fmt.Errorf("no llama.cpp release binary for %s/%s", osName, arch)
}

func fetchRelease(ctx context.Context) (release, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, releasesAPI, nil)
	if err != nil {
		return release{}, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return release{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return release{}, fmt.Errorf("github releases: status %d", resp.StatusCode)
	}
	var rel release
	if err := json.NewDecoder(resp.Body).Decode(&rel); err != nil {
		return release{}, err
	}
	return rel, nil
}

func downloadFile(ctx context.Context, url string, dest string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("download %s: status %d", url, resp.StatusCode)
	}
	f, err := os.Create(dest)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = io.Copy(f, resp.Body)
	return err
}

func cacheDir() (string, error) {
	home, err := config.MuxonHome()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, "llamacpp"), nil
}