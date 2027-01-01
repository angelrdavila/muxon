package anthropic

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/angelrdavila/muxon/harness/internal/provider"
)

// maxModelPages bounds the pages of a model list.
const maxModelPages = 50

type modelInfo struct {
	ID             string `json:"id"`
	MaxInputTokens int    `json:"max_input_tokens"`
	Capabilities   struct {
		ImageInput struct {
			Supported bool `json:"supported"`
		} `json:"image_input"`
	} `json:"capabilities"`
}

func (i modelInfo) window() provider.Window {
	return provider.Window{Usable: max(0, i.MaxInputTokens)}
}

// ListModels returns the models that the key can use, sorted by id. The list has no prices.
func (c *Client) ListModels(ctx context.Context) ([]provider.ModelInfo, error) {
	var models []provider.ModelInfo
	query := url.Values{"limit": {"1000"}}
	for range maxModelPages {
		var page struct {
			Data    []modelInfo `json:"data"`
			HasMore bool        `json:"has_more"`
			LastID  string      `json:"last_id"`
		}
		if err := c.get(ctx, "/v1/models?"+query.Encode(), &page); err != nil {
			return nil, err
		}
		for _, info := range page.Data {
			if info.ID == "" {
				continue
			}
			models = append(models, provider.ModelInfo{
				ID: info.ID, Kind: provider.KindChat, Vision: info.Capabilities.ImageInput.Supported, Window: info.window(), Position: len(models),
			})
		}
		if !page.HasMore || page.LastID == "" || page.LastID == query.Get("after_id") {
			break
		}
		query.Set("after_id", page.LastID)
	}
	if len(models) == 0 {
		return nil, errors.New("anthropic models: the list is empty")
	}
	slices.SortFunc(models, func(a, b provider.ModelInfo) int { return strings.Compare(a.ID, b.ID) })
	return models, nil
}

// SeesPictures implements [provider.VisionReporter].
func (c *Client) SeesPictures(ctx context.Context, model string) (bool, error) {
	info, err := c.model(ctx, model)
	return info.Capabilities.ImageInput.Supported, err
}

// ContextWindow implements [provider.WindowReporter].
func (c *Client) ContextWindow(ctx context.Context, model string) (provider.Window, error) {
	info, err := c.model(ctx, model)
	return info.window(), err
}

// model asks the server what it says about a model.
func (c *Client) model(ctx context.Context, model string) (modelInfo, error) {
	var info modelInfo
	err := c.get(ctx, "/v1/models/"+url.PathEscape(model), &info)
	return info, err
}

// get reads the JSON at path into out.
func (c *Client) get(ctx context.Context, path string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.BaseURL+path, nil)
	if err != nil {
		return err
	}
	c.authorize(req)
	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		return fmt.Errorf("anthropic models: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxBodyBytes))
	if err != nil {
		return fmt.Errorf("anthropic models: %w", err)
	}
	if resp.StatusCode >= http.StatusBadRequest {
		return httpError(resp.StatusCode, data)
	}
	if err := json.Unmarshal(data, out); err != nil {
		return fmt.Errorf("decode anthropic models: %w", err)
	}
	return nil
}
