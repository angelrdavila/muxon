package llamacpp

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"

	"github.com/angelrdavila/muxon/harness/internal/provider/openai"
)

// Running returns the models of a server that the user started. base is its address, which
// [Engine.Add] saved.
func Running(ctx context.Context, base string) ([]Model, error) {
	list, err := openai.NewClient(base, "").ListModels(ctx)
	if err != nil {
		return nil, err
	}
	var out []Model
	for _, info := range list {
		if !info.NonChat() {
			out = append(out, Model{Name: info.ID, Vision: info.Vision})
		}
	}
	if len(out) == 1 {
		describe(ctx, base, &out[0])
	}
	return out, nil
}

// describe asks a llama-server that runs one model what that can do. Another kind of server
// does not answer this, and then the model gets the settings that work with every one.
func describe(ctx context.Context, base string, model *Model) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimSuffix(base, "/v1")+"/props", nil)
	if err != nil {
		return
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return
	}
	defer resp.Body.Close()
	var props struct {
		Settings struct {
			Context int `json:"n_ctx"`
		} `json:"default_generation_settings"`
		Template struct {
			Tools bool `json:"supports_tools"`
		} `json:"chat_template_caps"`
		Modalities struct{ Vision bool }
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxList))
	if err != nil || resp.StatusCode != http.StatusOK || json.Unmarshal(body, &props) != nil {
		return
	}
	model.Context, model.Tools = max(props.Settings.Context, 0), props.Template.Tools
	model.Vision = model.Vision || props.Modalities.Vision
}
