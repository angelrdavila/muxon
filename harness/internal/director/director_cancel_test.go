package director

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/angelrdavila/muxon/harness/internal/config"
	"github.com/angelrdavila/muxon/harness/internal/provider"
	"github.com/angelrdavila/muxon/harness/internal/provider/scripted"
	"github.com/angelrdavila/muxon/harness/internal/testutil"
	"github.com/angelrdavila/muxon/harness/internal/tools"
	"github.com/angelrdavila/muxon/harness/internal/tools/impl"
)

type blockingProvider struct{}

func (blockingProvider) Complete(ctx context.Context, req provider.Request) (provider.Response, error) {
	select {
	case <-ctx.Done():
		return provider.Response{}, ctx.Err()
	case <-time.After(5 * time.Second):
		return provider.Response{}, nil
	}
}

func (blockingProvider) Stream(ctx context.Context, req provider.Request) (provider.Stream, error) {
	return nil, context.Canceled
}

func TestDirectorCancelExit130(t *testing.T) {
	t.Setenv("MUXON_HOME", t.TempDir())
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	manifest, _ := config.LoadEmbeddedManifest()
	out, err := Run(ctx, Config{
		Goal:         "fix",
		Workspace:    t.TempDir(),
		Trusted:      true,
		MuxonVersion: "test",
		Provider:     blockingProvider{},
		Manifest:     manifest,
	})
	if err != nil {
		t.Fatal(err)
	}
	if out.ExitCode != 130 || out.State != StateCancelled {
		t.Fatalf("outcome %+v", out)
	}
}

type cancelledModel struct{ cancel context.CancelFunc }

func (p cancelledModel) Complete(ctx context.Context, _ provider.Request) (provider.Response, error) {
	p.cancel()
	return provider.Response{}, ctx.Err()
}

func (p cancelledModel) Stream(ctx context.Context, _ provider.Request) (provider.Stream, error) {
	return nil, ctx.Err()
}

type cancelledTool struct {
	tools.Tool
	cancel context.CancelFunc
}

func (c cancelledTool) Run(ctx context.Context, _ *tools.Env, _ json.RawMessage) (tools.Result, error) {
	c.cancel()
	return tools.Result{}, ctx.Err()
}

func TestCancelIsNotAFailure(t *testing.T) {
	manifest, err := config.LoadEmbeddedManifest()
	if err != nil {
		t.Fatal(err)
	}
	tests := map[string]func(context.CancelFunc) Config{
		"during a model call": func(cancel context.CancelFunc) Config {
			return Config{Provider: cancelledModel{cancel: cancel}}
		},
		"during a tool": func(cancel context.CancelFunc) Config {
			return Config{
				Provider:     scripted.New(scripted.FixtureFix()),
				replaceTools: []tools.Tool{cancelledTool{Tool: impl.NewRead(), cancel: cancel}},
			}
		},
	}
	for name, setup := range tests {
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			cfg := setup(cancel)
			cfg.Goal, cfg.Workspace, cfg.Trusted, cfg.Manifest = "fix the test", testutil.CopyFixture(t, "go-failing-test"), true, manifest
			out, err := Run(ctx, cfg)
			if out.State != StateCancelled || out.ExitCode != 130 || err != nil {
				t.Errorf("Run() = %s/%s exit %d, %v, want cancelled with exit 130 and no error", out.State, out.Reason, out.ExitCode, err)
			}
		})
	}
}
