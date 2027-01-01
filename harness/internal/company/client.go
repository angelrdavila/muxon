// Package company talks to a company's muxon-server beyond plain chat: it reads
// the models that IT allows, and sends the results of checks.
package company

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/angelrdavila/muxon/harness/internal/config"
)

const maxReplyBytes = 4 << 20

// Client calls one muxon-server.
type Client struct {
	baseURL string
	key     string
	http    *http.Client
}

// NewClient returns a client for the server at baseURL, which ends in /v1.
func NewClient(baseURL, key string) *Client {
	return &Client{baseURL: baseURL, key: key, http: &http.Client{
		Timeout: 15 * time.Second,
		// A redirect could take the developer's key to another host.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

// BaseURL turns the address that IT gives out into the API's base URL.
func BaseURL(address string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(address))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", errors.New("the address must look like https://muxon.example.com")
	}
	if u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return "", errors.New("the address must not contain a login, a query or a fragment")
	}
	base := strings.TrimRight(u.String(), "/")
	if !strings.HasSuffix(base, "/v1") {
		base += "/v1"
	}
	return base, nil
}

// SentInClear reports whether others on the network can read what is sent to base.
func SentInClear(base string) bool {
	u, err := url.Parse(base)
	if err != nil || u.Scheme != "http" {
		return false
	}
	ip := net.ParseIP(u.Hostname())
	return u.Hostname() != "localhost" && (ip == nil || !ip.IsLoopback())
}

// Models returns the models that the server lets this developer use, in the
// server's order. The first is the one IT wants used by default. provider
// becomes their provider and the start of their ids.
func (c *Client) Models(ctx context.Context, provider string) ([]config.ModelDef, error) {
	var list struct {
		Server *struct {
			TestRecords bool `json:"test_records"`
		} `json:"muxon_server"`
		Data []struct {
			ID           string              `json:"id"`
			Capabilities config.Capabilities `json:"capabilities"`
			Price        struct {
				Input      float64 `json:"input_per_m"`
				Output     float64 `json:"output_per_m"`
				Cached     float64 `json:"cached_input_per_m"`
				CacheWrite float64 `json:"cache_write_per_m"`
			} `json:"price"`
		} `json:"data"`
	}
	if err := c.call(ctx, http.MethodGet, "/models", nil, &list); err != nil {
		return nil, err
	}
	if list.Server == nil {
		return nil, errors.New("that address is not a muxon-server")
	}
	if len(list.Data) == 0 {
		return nil, errors.New("the server allows no models")
	}
	models := make([]config.ModelDef, len(list.Data))
	for i, m := range list.Data {
		config.ApplyDefaults(&m.Capabilities)
		models[i] = config.ModelDef{
			ID: provider + "/" + m.ID, Provider: provider, Model: m.ID, Capabilities: m.Capabilities,
			InputPerM: m.Price.Input, OutputPerM: m.Price.Output,
			CachedInputPerM: m.Price.Cached, CacheWritePerM: m.Price.CacheWrite,
		}
	}
	return models, nil
}

// TestRecord is the result of a check that muxon ran. It holds no output and no
// code.
type TestRecord struct {
	TestedAt     time.Time `json:"tested_at"`
	Passed       bool      `json:"passed"`
	ExitCode     int       `json:"exit_code"`
	DurationMS   int64     `json:"duration_ms"`
	Command      []string  `json:"command"`
	Repository   string    `json:"repository"`
	BaseCommit   string    `json:"base_commit"`
	Tree         string    `json:"tree"`
	SessionID    string    `json:"session_id"`
	MuxonVersion string    `json:"muxon_version"`
}

// SendTest stores a test record on the server.
func (c *Client) SendTest(ctx context.Context, r TestRecord) error {
	return c.call(ctx, http.MethodPost, "/test_records", r, nil)
}

func (c *Client) call(ctx context.Context, method, path string, in, out any) error {
	var body io.Reader
	if in != nil {
		data, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, body)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.key)
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxReplyBytes))
	if err != nil {
		return err
	}
	if resp.StatusCode/100 != 2 {
		var reply struct {
			Error struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if json.Unmarshal(data, &reply) == nil && reply.Error.Message != "" {
			return errors.New(reply.Error.Message)
		}
		return fmt.Errorf("the server answered %s", resp.Status)
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(data, out); err != nil {
		return errors.New("that address is not a muxon-server")
	}
	return nil
}
