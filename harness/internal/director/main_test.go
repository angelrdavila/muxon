package director

import (
	"testing"

	"github.com/angelrdavila/muxon/harness/internal/testutil"
)

func TestMain(m *testing.M) {
	testutil.RunWithTempHome(m)
}
