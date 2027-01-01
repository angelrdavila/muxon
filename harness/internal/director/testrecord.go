package director

import (
	"context"
	"time"

	"github.com/angelrdavila/muxon/harness/internal/company"
	"github.com/angelrdavila/muxon/harness/internal/config"
	"github.com/angelrdavila/muxon/harness/internal/observability"
	"github.com/angelrdavila/muxon/harness/internal/router"
	"github.com/angelrdavila/muxon/harness/internal/verifier"
	"github.com/angelrdavila/muxon/harness/internal/workspace"
)

const testRecordTimeout = 20 * time.Second

// testRecorder tells the company's muxon-server how each check went. A nil
// recorder does nothing.
type testRecorder struct {
	client  *company.Client
	root    string
	session string
	version string
	emit    func(observability.Event)
}

// newTestRecorder returns nil unless the worker runs on a muxon-server.
func newTestRecorder(b *router.Binding, root, session, version string, emit func(observability.Event)) *testRecorder {
	if !b.Provider.MuxonServer {
		return nil
	}
	key, err := config.ResolveProviderKey(b.Provider.APIKeyEnv, b.ProviderName)
	if err != nil {
		emit(observability.TestRecordEvent(err))
		return nil
	}
	return &testRecorder{client: company.NewClient(b.Provider.BaseURL, key), root: root, session: session, version: version, emit: emit}
}

// identify reads what is about to be tested. Call it before the check, which
// may change files itself.
func (r *testRecorder) identify(ctx context.Context) workspace.Identity {
	if r == nil {
		return workspace.Identity{}
	}
	ctx, cancel := context.WithTimeout(ctx, testRecordTimeout)
	defer cancel()
	id, err := workspace.Identify(ctx, r.root)
	if err != nil {
		r.emit(observability.TestRecordEvent(err))
	}
	return id
}

// send reports a check. A failure is shown to the user but doesn't change the
// outcome of the task.
func (r *testRecorder) send(ctx context.Context, id workspace.Identity, started time.Time, res verifier.Result) {
	if r == nil {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, testRecordTimeout)
	defer cancel()
	r.emit(observability.TestRecordEvent(r.client.SendTest(ctx, company.TestRecord{
		TestedAt: started.UTC(), Passed: res.Passed, ExitCode: res.ExitCode, DurationMS: res.DurationMS, Command: res.Command,
		Repository: id.Repository, BaseCommit: id.BaseCommit, Tree: id.Tree,
		SessionID: r.session, MuxonVersion: r.version,
	})))
}
