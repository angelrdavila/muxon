package scripted

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"sync"

	"github.com/angelrdavila/muxon/harness/internal/provider"
)

// Provider returns queued responses in order and records every request.
type Provider struct {
	mu       sync.Mutex
	queue    []provider.Response
	idx      int
	requests []provider.Request
}

// New returns a provider that drains responses in order.
func New(responses []provider.Response) *Provider {
	return &Provider{queue: responses}
}

// FromEnv loads responses from MUXON_SCRIPTED_PROVIDER_FILE (JSON array).
func FromEnv() (*Provider, error) {
	path := os.Getenv("MUXON_SCRIPTED_PROVIDER_FILE")
	if path == "" {
		return nil, fmt.Errorf("MUXON_SCRIPTED_PROVIDER_FILE not set")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var responses []provider.Response
	if err := json.Unmarshal(data, &responses); err != nil {
		return nil, err
	}
	return New(responses), nil
}

func (p *Provider) next() (provider.Response, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.idx >= len(p.queue) {
		return provider.Response{}, fmt.Errorf("scripted provider: queue exhausted at %d", p.idx)
	}
	r := p.queue[p.idx]
	p.idx++
	return r, nil
}

// Complete implements provider.Provider. It streams the text word by word.
func (p *Provider) Complete(ctx context.Context, req provider.Request) (provider.Response, error) {
	if err := ctx.Err(); err != nil {
		return provider.Response{}, err
	}
	p.mu.Lock()
	p.requests = append(p.requests, req)
	p.mu.Unlock()
	resp, err := p.next()
	if err == nil && req.OnDelta != nil {
		for _, word := range strings.SplitAfter(resp.Text, " ") {
			req.OnDelta(provider.Delta{Text: word})
		}
		for _, call := range resp.ToolCalls {
			req.OnDelta(provider.Delta{Tool: call.Name})
		}
	}
	return resp, err
}

// Requests returns a copy of the requests seen so far.
func (p *Provider) Requests() []provider.Request {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]provider.Request(nil), p.requests...)
}

// Stream implements provider.Provider by returning the full response as one chunk.
func (p *Provider) Stream(ctx context.Context, req provider.Request) (provider.Stream, error) {
	resp, err := p.Complete(ctx, req)
	if err != nil {
		return nil, err
	}
	return &oneShot{resp: resp}, nil
}

type oneShot struct {
	resp provider.Response
	done bool
}

func (o *oneShot) Next() (provider.Response, error) {
	if o.done {
		return provider.Response{}, fmt.Errorf("stream closed")
	}
	o.done = true
	return o.resp, nil
}

func (o *oneShot) Close() error {
	o.done = true
	return nil
}
