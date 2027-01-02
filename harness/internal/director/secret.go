package director

import (
	"context"
	"encoding/json"
	"slices"

	"github.com/angelrdavila/muxon/harness/internal/mask"
	"github.com/angelrdavila/muxon/harness/internal/observability"
	"github.com/angelrdavila/muxon/harness/internal/provider"
	"github.com/angelrdavila/muxon/harness/internal/secret"
	"github.com/angelrdavila/muxon/harness/internal/tools"
)

// usableSecrets returns which of the user's secrets commands and websites can get in a goal.
// Only a user can allow that, so a headless goal gets none, whatever its tier.
func usableSecrets(cfg Config, all []secret.Secret) (commands, sites []secret.Secret) {
	if !cfg.Interactive {
		return nil, nil
	}
	for _, s := range all {
		if s.Commands && commandsOffered(cfg) && cfg.AskCommand != nil {
			commands = append(commands, s)
		}
		if len(s.Sites) > 0 && sitesOffered(cfg) && cfg.AskSite != nil {
			sites = append(sites, s)
		}
	}
	return commands, sites
}

// maskedError is an error without the values of the user's secrets, such as one in which a
// server quotes the conversation.
type maskedError struct{ error }

func (e maskedError) Error() string { return mask.Text(e.error.Error()) }

func (e maskedError) Unwrap() error { return e.error }

// withMasks returns cfg with the values of the user's secrets masked in all that it tells the
// caller. The model never sees a value, but it can guess one or work it out.
func withMasks(cfg Config) Config {
	if show := cfg.OnEvent; show != nil {
		cfg.OnEvent = func(ev observability.Event) { show(maskEvent(ev)) }
	}
	if show := cfg.OnAssistant; show != nil {
		cfg.OnAssistant = func(text string) { show(mask.Text(text)) }
	}
	if show := cfg.OnDelta; show != nil {
		cfg.OnDelta = maskDeltas(show)
	}
	if show := cfg.OnTool; show != nil {
		cfg.OnTool = func(act ToolActivity) {
			act.Args, act.Output = mask.JSON(act.Args), mask.Text(act.Output)
			show(act)
		}
	}
	if ask := cfg.AskUser; ask != nil {
		cfg.AskUser = func(ctx context.Context, question string, choices []string) (string, error) {
			return ask(ctx, mask.Text(question), mask.Texts(choices))
		}
	}
	if ask := cfg.AskCommand; ask != nil {
		cfg.AskCommand = func(ctx context.Context, req tools.CommandRequest) (tools.Answer, error) {
			req.Argv = mask.Texts(req.Argv)
			return ask(ctx, req)
		}
	}
	return cfg
}

func maskEvent(ev observability.Event) observability.Event {
	raw, err := json.Marshal(ev)
	if err != nil {
		return observability.Event{Type: ev.Type}
	}
	masked := mask.JSON(raw)
	if slices.Equal(raw, masked) {
		return ev
	}
	var clean observability.Event
	if err := json.Unmarshal(masked, &clean); err != nil {
		return observability.Event{Type: ev.Type}
	}
	return clean
}

// maskDeltas masks a reply while the model writes it. What it keeps back at the end is not
// lost, because the whole reply follows.
func maskDeltas(show func(provider.Delta)) func(provider.Delta) {
	var text, reasoning mask.Stream
	return func(d provider.Delta) {
		if d.Reset {
			text, reasoning = mask.Stream{}, mask.Stream{}
		}
		sent := d != provider.Delta{}
		d.Text, d.Reasoning = text.Next(d.Text), reasoning.Next(d.Reasoning)
		if sent && d == (provider.Delta{}) {
			return
		}
		show(d)
	}
}

// maskingProvider keeps the values of the user's secrets out of every request.
type maskingProvider struct{ base provider.Provider }

func (p maskingProvider) Complete(ctx context.Context, req provider.Request) (provider.Response, error) {
	return p.base.Complete(ctx, maskRequest(req))
}

func (p maskingProvider) Stream(ctx context.Context, req provider.Request) (provider.Stream, error) {
	return p.base.Stream(ctx, maskRequest(req))
}

func maskRequest(req provider.Request) provider.Request {
	req.Messages = slices.Clone(req.Messages)
	for i := range req.Messages {
		msg := &req.Messages[i]
		msg.Content = mask.Text(msg.Content)
		msg.ToolCalls = slices.Clone(msg.ToolCalls)
		for j := range msg.ToolCalls {
			msg.ToolCalls[j].Arguments = mask.JSON(msg.ToolCalls[j].Arguments)
		}
		msg.Images = slices.Clone(msg.Images)
		for j := range msg.Images {
			msg.Images[j].Name = mask.Text(msg.Images[j].Name)
		}
		// The server would refuse reasoning that it signed and that has changed since.
		if string(mask.JSON(msg.Replay)) != string(msg.Replay) {
			msg.Replay = nil
		}
	}
	req.Tools = slices.Clone(req.Tools)
	for i := range req.Tools {
		req.Tools[i].Description = mask.Text(req.Tools[i].Description)
	}
	return req
}
