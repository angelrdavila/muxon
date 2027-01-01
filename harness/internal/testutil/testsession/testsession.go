// Package testsession sets up tests that start sessions. It is not part of testutil, because
// packages that sessions are made of use testutil in their tests.
package testsession

import (
	"testing"

	"github.com/angelrdavila/muxon/harness/internal/checkpoint"
	"github.com/angelrdavila/muxon/harness/internal/testutil"
)

// Run is [testutil.RunWithTempHome] for a package whose tests start many sessions. Few of
// them look at the snapshots of the whole workspace, so the sessions take none. Those that
// do call [WithSnapshots].
func Run(m *testing.M) {
	checkpoint.SkipSnapshots = true
	testutil.RunWithTempHome(m)
}

// WithSnapshots lets the sessions of this test take snapshots. The test can't be parallel.
func WithSnapshots(t *testing.T) {
	t.Helper()
	// Setenv refuses a parallel test, where the switch would reach the others.
	t.Setenv("MUXON_TEST_SNAPSHOTS", "1")
	before := checkpoint.SkipSnapshots
	checkpoint.SkipSnapshots = false
	t.Cleanup(func() { checkpoint.SkipSnapshots = before })
}
