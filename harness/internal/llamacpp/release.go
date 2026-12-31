package llamacpp

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path"
	"slices"
	"strings"
)

const (
	releasesURL = "https://api.github.com/repos/ggml-org/llama.cpp/releases"
	// pointerExt and maxPointer describe a file of a release that only names another
	// release, which has the programs.
	pointerExt = "tag.txt"
	maxPointer = 200
)

type asset struct {
	Name   string `json:"name"`
	URL    string `json:"browser_download_url"`
	Digest string `json:"digest"`
	Size   int64  `json:"size"`
}

type release struct {
	Tag    string  `json:"tag_name"`
	Assets []asset `json:"assets"`
}

// errNoBuild says that llama.cpp offers no program for this computer.
var errNoBuild = errors.New("llama.cpp has no ready program for this computer")

// latest returns the newest release that has a program for a system, and its archives, the
// best one first.
func (e *Engine) latest(ctx context.Context, goos, goarch string) (release, []asset, error) {
	var newest release
	err := e.askReleases(ctx, "/latest", &newest)
	if err != nil {
		return release{}, nil, err
	}
	if found := builds(newest.Assets, goos, goarch); len(found) > 0 {
		return newest, found, nil
	}
	for _, a := range newest.Assets {
		if !strings.HasSuffix(a.Name, pointerExt) {
			continue
		}
		tag, err := e.web.text(ctx, a.URL)
		if err != nil {
			return release{}, nil, err
		}
		var named release
		if err := e.askReleases(ctx, "/tags/"+tag, &named); err != nil {
			return release{}, nil, err
		}
		if found := builds(named.Assets, goos, goarch); len(found) > 0 {
			return named, found, nil
		}
	}
	var recent []release
	if err := e.askReleases(ctx, "?per_page=20", &recent); err != nil {
		return release{}, nil, err
	}
	for _, r := range recent {
		if found := builds(r.Assets, goos, goarch); len(found) > 0 {
			return r, found, nil
		}
	}
	return release{}, nil, fmt.Errorf("%w (%s, %s)", errNoBuild, goos, goarch)
}

func (e *Engine) askReleases(ctx context.Context, what string, out any) error {
	if _, err := e.web.getJSON(ctx, e.releases+what, out); err != nil {
		return fmt.Errorf("look for a release of llama.cpp: %w", err)
	}
	return nil
}

// text returns the first word of a small file.
func (w web) text(ctx context.Context, link string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, listLimit)
	defer cancel()
	resp, err := w.get(ctx, link, nil)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", statusError(resp, "")
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxPointer))
	if err != nil {
		return "", err
	}
	words := strings.Fields(string(body))
	if len(words) == 0 {
		return "", fmt.Errorf("%s is empty", link)
	}
	return words[0], nil
}

// How the releases call systems and processors where Go has another name. They call any
// other one the same as Go.
var (
	systemNames    = map[string][]string{"windows": {"win"}, "darwin": {"macos"}, "linux": {"ubuntu"}}
	processorNames = map[string][]string{"amd64": {"x64", "x86_64"}, "386": {"x86"}, "arm64": {"aarch64"}}
	// variants are the builds that run without other software, the best one first. Vulkan
	// uses the graphics cards of every maker, and the processor if there is none.
	variants = []string{"vulkan", "", "cpu"}
)

// builds returns the archives for a system that need no other software, the best one first.
func builds(assets []asset, goos, goarch string) []asset {
	var out []asset
	for _, variant := range variants {
		for _, a := range assets {
			system, of, processor, ok := parseBuild(a.Name)
			if ok && of == variant && isNamed(system, goos, systemNames) && isNamed(processor, goarch, processorNames) {
				out = append(out, a)
			}
		}
	}
	return out
}

func isNamed(name, goName string, others map[string][]string) bool {
	return name == goName || slices.Contains(others[goName], name)
}

// parseBuild reads a name such as llama-b13865-bin-win-vulkan-x64.zip.
func parseBuild(name string) (system, variant, processor string, ok bool) {
	stem, isArchive := cutArchive(name)
	program, rest, found := strings.Cut(stem, "-bin-")
	parts := strings.Split(rest, "-")
	if !isArchive || !found || !strings.HasPrefix(program, "llama-") || len(parts) < 2 {
		return "", "", "", false
	}
	last := len(parts) - 1
	return parts[0], strings.Join(parts[1:last], "-"), parts[last], true
}

func cutArchive(name string) (stem string, ok bool) {
	for _, ext := range []string{".zip", ".tar.gz", ".tgz"} {
		if stem, ok := strings.CutSuffix(name, ext); ok {
			return stem, true
		}
	}
	return name, false
}

func (a asset) request(folder string) request {
	sum, _ := strings.CutPrefix(a.Digest, "sha256:")
	return request{link: a.URL, dest: path.Join(folder, cmp.Or(path.Base(a.Name), "archive")), size: a.Size, sha256: sum}
}
