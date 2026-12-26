package director

import (
	"testing"

	"github.com/PLACEHOLDER/muxon/harness/internal/config"
)

func TestOutputCapPrefersModel(t *testing.T) {
	caps := SessionCaps{MaxOutputTokens: 4096}
	model := &config.ModelDef{}
	if got := outputCap(caps, model); got != 4096 {
		t.Errorf("outputCap without a model cap = %d, want 4096", got)
	}
	model.Capabilities.MaxOutput = 16000
	if got := outputCap(caps, model); got != 16000 {
		t.Errorf("outputCap with a model cap = %d, want 16000", got)
	}
}
