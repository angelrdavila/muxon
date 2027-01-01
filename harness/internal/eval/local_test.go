package eval

import (
	"testing"

	"github.com/angelrdavila/muxon/harness/internal/config"
	"github.com/angelrdavila/muxon/harness/internal/router"
)

func TestSelectLocalModel(t *testing.T) {
	t.Parallel()
	manifest, err := config.LoadEmbeddedManifest()
	if err != nil {
		t.Fatal(err)
	}
	router.InstallLocalModels(manifest, []config.ModelDef{{ID: "tiny:1b", Provider: router.OllamaProvider, Model: "tiny:1b", Free: true}})
	model, err := SelectModel(manifest, ModelChoice{Provider: "ollama", Model: "tiny:1b"})
	if err != nil || !model.Free {
		t.Fatalf("SelectModel = %+v, %v", model, err)
	}
	if name, err := ProviderChoice(manifest, "tiny:1b"); err != nil || name != "ollama" {
		t.Errorf("ProviderChoice = %q, %v", name, err)
	}
}
