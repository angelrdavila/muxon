package main

import (
	"testing"

	"github.com/PLACEHOLDER/muxon/harness/internal/testutil"
)

func TestMain(m *testing.M) {
	testutil.RunWithTempHome(m)
}
