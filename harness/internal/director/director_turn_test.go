package director

import (
	"context"
	"testing"
	"time"

	"github.com/angelrdavila/muxon/harness/internal/provider"
	"github.com/angelrdavila/muxon/harness/internal/provider/scripted"
	"github.com/angelrdavila/muxon/harness/internal/testutil"
	"github.com/angelrdavila/muxon/harness/internal/verifier"
)

func TestACheckTakesItsTurn(t *testing.T) {
	t.Parallel()
	for _, stop := range []bool{false, true} {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		taken, released, checks := 0, 0, 0
		out, err := Run(ctx, Config{
			Goal: "change it", Workspace: t.TempDir(), Trusted: true, RegisterAllTools: true, Interactive: true,
			Provider:   scripted.New([]provider.Response{writeCall(t, "1", "zorp.txt", "zorp\n"), {Text: "Done."}}),
			VerifyArgv: testutil.Program(t, "say=fine"),
			TakeTurn: func(ctx context.Context, _ []string, limit time.Duration) (func(), error) {
				if taken++; limit != verifier.DefaultTimeout || checks != 0 {
					t.Errorf("the turn is for %s, after %d checks started", limit, checks)
				}
				if stop {
					cancel()
				}
				return func() { released++ }, ctx.Err()
			},
			OnCheckStart: func([]string) { checks++ },
		})
		if err != nil {
			t.Fatal(err)
		}
		if stop && (out.State != StateCancelled || checks != 0) || !stop && (out.Reason != "verified" || taken != 1 || released != 1 || checks != 1) {
			t.Errorf("stopped %t: Run() = %+v with %d turns taken, %d given back and %d checks", stop, out, taken, released, checks)
		}
	}
}
