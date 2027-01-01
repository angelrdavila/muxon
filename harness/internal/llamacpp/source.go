package llamacpp

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/angelrdavila/muxon/harness/internal/provider/openai"
)

const (
	// hubURL is where a model is looked up that the user names without a link. HF_ENDPOINT
	// replaces it, as in the tools of Hugging Face.
	hubURL       = "https://huggingface.co"
	addressLimit = 10 * time.Second
	maxPages     = 20
)

// Choice is one of several models that a link leads to. [Engine.Add] takes its Source.
type Choice struct {
	Name   string
	Size   int64
	Source string
}

// ChoiceError says that a source has several models, the smallest first.
type ChoiceError struct {
	Source  string
	Choices []Choice
}

// Error implements error.
func (e *ChoiceError) Error() string {
	return fmt.Sprintf("%s has %d models; choose one of them", e.Source, len(e.Choices))
}

// source is what the user named. Only one field is set.
type source struct {
	// path is a file or folder on this computer.
	path string
	// address is a server that runs already.
	address  string
	download *download
}

// download is a model that is not on this computer yet.
type download struct {
	bundle
	// folder is where its files belong, below the folder for all models.
	folder string
	// link returns the address of a file.
	link func(path string) string
}

var (
	hostAndPort = regexp.MustCompile(`^(\[[0-9a-fA-F:.]+\]|[\w.-]+):\d{1,5}(/.*)?$`)
	webAddress  = regexp.MustCompile(`^[\w-]+(\.[\w-]+)+/.+$`)
	repoName    = regexp.MustCompile(`^([\w.-]+/[\w.-]+)(?::([\w.-]+))?$`)
)

// resolve finds out what the user means with text.
func (w web) resolve(ctx context.Context, text string) (source, error) {
	text = strings.Trim(strings.TrimSpace(text), `"'`)
	if text == "" {
		return source{}, errors.New("name a link, a file, a folder or the address of a server")
	}
	scheme, _, isLink := strings.Cut(text, "://")
	switch {
	case isLink && (strings.EqualFold(scheme, "http") || strings.EqualFold(scheme, "https")):
		return w.resolveLink(ctx, text)
	case isLink && !strings.EqualFold(scheme, "file"):
		return source{}, fmt.Errorf("muxon can't open %s links; use an http or https link", scheme)
	}
	local, err := localPath(text)
	if err != nil {
		return source{}, err
	}
	if _, err = os.Stat(local); err == nil {
		return source{path: local}, nil
	}
	if isLink || !errors.Is(err, os.ErrNotExist) && filepath.IsAbs(text) {
		return source{}, err
	}
	return w.resolveWords(ctx, text, local)
}

// resolveWords finds out what text means that is neither a link nor on this computer, where
// it would be at local.
func (w web) resolveWords(ctx context.Context, text, local string) (source, error) {
	switch {
	case hostAndPort.MatchString(text):
		return w.resolveLink(ctx, "http://"+text)
	case repoName.MatchString(text) && !strings.EqualFold(path.Ext(text), modelExt) && !strings.HasPrefix(text, "."):
		m := repoName.FindStringSubmatch(text)
		return w.resolveNamed(ctx, m[1], m[2])
	case webAddress.MatchString(text):
		return w.resolveLink(ctx, "https://"+text)
	}
	return source{}, fmt.Errorf("there is no file or folder %s", local)
}

// localPath returns the whole path that text names on this computer.
func localPath(text string) (string, error) {
	if len(text) > 7 && strings.EqualFold(text[:7], "file://") {
		u, err := url.Parse(text)
		if err != nil {
			return "", err
		}
		text = u.Path
		if len(text) > 2 && text[0] == '/' && text[2] == ':' {
			text = text[1:]
		}
	}
	if text == "~" || strings.HasPrefix(text, "~/") || strings.HasPrefix(text, `~\`) {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		text = filepath.Join(home, text[1:])
	}
	return filepath.Abs(text)
}

func (w web) resolveLink(ctx context.Context, link string) (source, error) {
	u, err := url.Parse(link)
	if err != nil || u.Host == "" {
		return source{}, fmt.Errorf("%s is not a link", link)
	}
	if u.User != nil {
		return source{}, errors.New("a link must not contain a login")
	}
	u.Fragment = ""
	if p := strings.TrimRight(u.Path, "/"); p == "" || path.Base(p) == "v1" {
		address, err := w.checkAddress(ctx, u)
		return source{address: address}, err
	}
	repo, wanted, ok := repositoryAt(u)
	if !ok {
		return source{download: plainDownload(u)}, nil
	}
	files, err := w.listFiles(ctx, repo)
	switch {
	case errors.Is(err, errNoRepository):
		return source{download: plainDownload(u)}, nil
	case err != nil:
		return source{}, err
	}
	return pick(link, repo, files, func(b bundle) bool {
		return wanted == "" || strings.HasPrefix(b.files[0].path, wanted+"/") ||
			slices.ContainsFunc(b.files, func(f file) bool { return f.path == wanted })
	})
}

// resolveNamed finds a model by the name of its repository, and optionally by a part of the
// name of a file, such as Q4_K_M.
func (w web) resolveNamed(ctx context.Context, name, part string) (source, error) {
	hub, err := url.Parse(w.hub())
	if err != nil {
		return source{}, fmt.Errorf("HF_ENDPOINT: %w", err)
	}
	repo := repository{hub: hub, name: name, revision: "main"}
	files, err := w.listFiles(ctx, repo)
	if errors.Is(err, errNoRepository) {
		return source{}, fmt.Errorf("there is no file or folder %s on this computer, and no model with that name at %s", name, hub.Host)
	}
	if err != nil {
		return source{}, err
	}
	return pick(name, repo, files, func(b bundle) bool {
		return strings.Contains(strings.ToLower(b.name), strings.ToLower(part))
	})
}

// pick returns the only model that is wanted, or a [*ChoiceError].
func pick(link string, repo repository, files []file, wanted func(bundle) bool) (source, error) {
	all := bundles(files, func(f file) kind { return kindOfName(f.path) })
	if len(all) == 0 {
		return source{}, fmt.Errorf("%s has no %s files, which llama.cpp needs; look for a version of the model with GGUF in its name", link, modelExt)
	}
	found := slices.DeleteFunc(slices.Clone(all), func(b bundle) bool { return !wanted(b) })
	if len(found) == 1 {
		return source{download: &download{bundle: found[0], folder: filepath.FromSlash(repo.name), link: repo.link}}, nil
	}
	if len(found) == 0 {
		found = all
	}
	slices.SortStableFunc(found, func(a, b bundle) int { return cmp.Compare(a.size(), b.size()) })
	choice := &ChoiceError{Source: link}
	for _, b := range found {
		choice.Choices = append(choice.Choices, Choice{Name: b.name, Size: b.size(), Source: repo.link(b.files[0].path)})
	}
	return source{}, choice
}

// repository is a model at a hub that works like Hugging Face.
type repository struct {
	hub            *url.URL
	name, revision string
}

// repositoryAt reads a link to the page of a model, or to one of its files or folders. It
// can't know whether the site is a hub; [web.listFiles] finds that out.
func repositoryAt(u *url.URL) (repo repository, wanted string, ok bool) {
	parts := strings.Split(strings.Trim(u.EscapedPath(), "/"), "/")
	for i, part := range parts {
		plain, err := url.PathUnescape(part)
		if err != nil {
			return repository{}, "", false
		}
		parts[i] = plain
	}
	if len(parts) < 2 || len(parts) == 3 {
		return repository{}, "", false
	}
	repo = repository{hub: &url.URL{Scheme: u.Scheme, Host: u.Host}, name: parts[0] + "/" + parts[1], revision: "main"}
	if len(parts) == 2 {
		return repo, u.Query().Get("show_file_info"), filepath.IsLocal(repo.name)
	}
	if !slices.Contains([]string{"blob", "resolve", "raw", "tree"}, parts[2]) {
		return repository{}, "", false
	}
	repo.revision = parts[3]
	return repo, strings.Join(parts[4:], "/"), filepath.IsLocal(repo.name)
}

func (r repository) link(file string) string {
	return r.hub.String() + "/" + escape(r.name) + "/resolve/" + url.PathEscape(r.revision) + "/" + escape(file)
}

func escape(path string) string {
	parts := strings.Split(path, "/")
	for i, part := range parts {
		parts[i] = url.PathEscape(part)
	}
	return strings.Join(parts, "/")
}

var errNoRepository = errors.New("there is no list of files")

// listFiles returns the model files of a repository, or errNoRepository if the site does
// not answer like a hub.
func (w web) listFiles(ctx context.Context, r repository) ([]file, error) {
	next := r.hub.String() + "/api/models/" + escape(r.name) + "/tree/" + url.PathEscape(r.revision) + "?recursive=true"
	var out []file
	for range maxPages {
		var page []struct {
			Type, Path string
			Size       int64
			LFS        struct{ OID string }
		}
		header, err := w.getJSON(ctx, next, &page)
		if err != nil {
			return nil, err
		}
		for _, f := range page {
			if f.Type == "file" && strings.EqualFold(path.Ext(f.Path), modelExt) && filepath.IsLocal(filepath.FromSlash(f.Path)) {
				out = append(out, file{path: f.Path, size: f.Size, sha256: f.LFS.OID})
			}
		}
		if next = nextPage(header); next == "" || !strings.HasPrefix(next, r.hub.String()+"/") {
			break
		}
	}
	return out, nil
}

var nextLink = regexp.MustCompile(`<([^>]+)>;\s*rel="next"`)

func nextPage(header http.Header) string {
	if m := nextLink.FindStringSubmatch(header.Get("Link")); m != nil {
		return m[1]
	}
	return ""
}

// getJSON reads the answer of a hub. It returns errNoRepository for one that is not JSON.
func (w web) getJSON(ctx context.Context, link string, out any) (http.Header, error) {
	ctx, cancel := context.WithTimeout(ctx, listLimit)
	defer cancel()
	resp, err := w.get(ctx, link, nil)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxList))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode == http.StatusOK && json.Unmarshal(body, out) == nil {
		return resp.Header, nil
	}
	var refused struct{ Error string }
	if resp.StatusCode < 400 || json.Unmarshal(body, &refused) != nil || refused.Error == "" {
		return nil, errNoRepository
	}
	return nil, statusError(resp, refused.Error)
}

// plainDownload is a link to a file on any site.
func plainDownload(u *url.URL) *download {
	link := *u
	link.Path = strings.Replace(u.Path, "/blob/", "/resolve/", 1)
	link.RawPath = strings.Replace(u.RawPath, "/blob/", "/resolve/", 1)
	dir, base := path.Split(link.Path)
	if !strings.EqualFold(path.Ext(base), modelExt) {
		base = cmp.Or(base, "model") + modelExt
	}
	into := append([]string{link.Host}, strings.Split(dir, "/")...)
	if link.RawQuery != "" {
		sum := sha256.Sum256([]byte(link.String()))
		into = append(into, hex.EncodeToString(sum[:4]))
	}
	names := []string{base}
	name, part := splitPart(stem(base))
	if part > 0 {
		names = nil
		var count int
		_, _ = fmt.Sscanf(stem(base)[len(name):], "-%05d-of-%05d", &part, &count)
		for i := 1; i <= min(count, 1000); i++ {
			names = append(names, fmt.Sprintf("%s-%05d-of-%05d%s", name, i, count, path.Ext(base)))
		}
	}
	d := &download{bundle: bundle{name: safeName(name)}, folder: localFolder(into)}
	for _, name := range names {
		d.files = append(d.files, file{path: name})
	}
	d.link = func(file string) string {
		if len(names) == 1 {
			return link.String()
		}
		part := link
		part.Path, part.RawPath = dir+file, ""
		return part.String()
	}
	return d
}

var notInNames = regexp.MustCompile(`[<>:"|?*;#\\\x00-\x1f]+`)

// localFolder makes a path of names that every system takes.
func localFolder(names []string) string {
	var out []string
	for _, name := range names {
		name = strings.Trim(notInNames.ReplaceAllString(name, "_"), ". ")
		if name != "" {
			out = append(out, name)
		}
	}
	return filepath.Join(out...)
}

// checkAddress returns the address of the API of a server that runs at u.
func (w web) checkAddress(ctx context.Context, u *url.URL) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, addressLimit)
	defer cancel()
	base := strings.TrimRight((&url.URL{Scheme: u.Scheme, Host: u.Host, Path: u.Path}).String(), "/")
	bases := []string{base}
	if !strings.HasSuffix(base, "/v1") {
		bases = []string{base + "/v1", base}
	}
	var first error
	for _, base := range bases {
		_, err := openai.NewClient(base, "").ListModels(ctx)
		if err == nil {
			return base, nil
		}
		if first == nil {
			first = err
		}
	}
	return "", fmt.Errorf("no model server answers at %s. If it needs a key, add it as a provider of its own: %w", base, first)
}
