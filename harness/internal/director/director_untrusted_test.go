package director

import (
	"context"
	"testing"

	"github.com/angelrdavila/muxon/harness/internal/config"
	"github.com/angelrdavila/muxon/harness/internal/provider/scripted"
	"github.com/angelrdavila/muxon/harness/internal/testutil"
)

func TestUntrustedHeadlessExit3(t *testing.T) {
	t.Setenv("MUXON_HOME", t.TempDir())
	dir := testutil.CopyFixture(t, "go-failing-test")
	manifest, _ := config.LoadEmbeddedManifest()
	out, err := Run(context.Background(), Config{
		Goal: "fix", Workspace: dir, Trusted: false, Provider: scripted.New(scripted.FixtureFix()), Manifest: manifest,
	})
	if err != nil {
		t.Fatal(err)
	}
	if out.ExitCode != 3 || out.Reason != "workspace_untrusted" {
		t.Fatalf("%+v", out)
	}
}
