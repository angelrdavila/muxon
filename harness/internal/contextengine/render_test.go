package contextengine

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/angelrdavila/muxon/harness/internal/tools"
)

func TestCompactSystemGoldenHash(t *testing.T) {
	specs := []tools.Spec{
		{Name: "read", Description: "Read file lines"},
		{Name: "patch", Description: "Apply patch"},
	}
	r, err := RenderVariant(VariantCompact, specs, false)
	if err != nil {
		t.Fatal(err)
	}
	block := SystemBlock(r)
	golden := filepath.Join("..", "..", "testdata", "prompts", "compact_system.golden")
	if os.Getenv("UPDATE_PROMPT_GOLDEN") == "1" {
		if err := os.MkdirAll(filepath.Dir(golden), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(golden, []byte(block), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatalf("missing golden %s (run UPDATE_PROMPT_GOLDEN=1): %v", golden, err)
	}
	if block != string(want) {
		sum := sha256.Sum256([]byte(block))
		t.Fatalf("compact system changed hash=%s", hex.EncodeToString(sum[:8]))
	}
}

func TestStandardSystemGoldenHash(t *testing.T) {
	specs := []tools.Spec{
		{Name: "read", Description: "Read file lines"},
		{Name: "patch", Description: "Apply patch"},
	}
	r, err := RenderVariant(VariantStandard, specs, false)
	if err != nil {
		t.Fatal(err)
	}
	block := SystemBlock(r)
	golden := filepath.Join("..", "..", "testdata", "prompts", "standard_system.golden")
	if os.Getenv("UPDATE_PROMPT_GOLDEN") == "1" {
		if err := os.MkdirAll(filepath.Dir(golden), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(golden, []byte(block), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatalf("missing golden %s (run UPDATE_PROMPT_GOLDEN=1): %v", golden, err)
	}
	if block != string(want) {
		sum := sha256.Sum256([]byte(block))
		t.Fatalf("standard system changed hash=%s", hex.EncodeToString(sum[:8]))
	}
}

func TestRulesAllowTextReply(t *testing.T) {
	for _, variant := range []string{VariantCompact, VariantStandard} {
		t.Run(variant, func(t *testing.T) {
			r, err := RenderVariant(variant, nil, false)
			if err != nil {
				t.Fatalf("RenderVariant(%q) error = %v", variant, err)
			}
			for _, banned := range []string{"nothing else", "not chat"} {
				if strings.Contains(r.SystemRules, banned) {
					t.Errorf("RenderVariant(%q) rules contain %q", variant, banned)
				}
			}
		})
	}
}

func TestStandardRendersWithoutExample(t *testing.T) {
	r, err := RenderVariant(VariantStandard, []tools.Spec{{Name: "read", Description: "read"}}, false)
	if err != nil {
		t.Fatal(err)
	}
	if r.Example != "" {
		t.Fatal("standard should not include example")
	}
	if r.SystemRules == "" || r.ToolCatalog == "" {
		t.Fatal("empty render")
	}
}

func TestRulesFitTheTools(t *testing.T) {
	const check, programs, rule, pages = "check your tools", "any command-line program", "run what you changed", "open them with browser"
	read := tools.Spec{Name: "read"}
	shell := tools.Spec{Name: "shell"}
	process := tools.Spec{Name: "process"}
	browser := tools.Spec{Name: "browser"}
	tests := []struct {
		name         string
		specs        []tools.Spec
		wantPrograms bool
		want         bool
		wantPages    bool
	}{
		{"no command tools", []tools.Spec{read}, false, false, false},
		{"shell only", []tools.Spec{read, shell}, true, false, false},
		{"process only", []tools.Spec{read, process}, false, false, false},
		{"shell and process", []tools.Spec{read, shell, process}, true, true, false},
		{"with a browser", []tools.Spec{read, shell, process, browser}, true, true, true},
	}
	for _, tt := range tests {
		for _, variant := range []string{VariantCompact, VariantStandard} {
			t.Run(tt.name+" "+variant, func(t *testing.T) {
				r, err := RenderVariant(variant, tt.specs, false)
				if err != nil {
					t.Fatal(err)
				}
				if !strings.Contains(r.SystemRules, check) {
					t.Errorf("the rules do not ask to check the tools:\n%s", r.SystemRules)
				}
				if got := strings.Contains(r.SystemRules, programs); got != tt.wantPrograms {
					t.Errorf("the rule about programs is present = %t, want %t", got, tt.wantPrograms)
				}
				if got := strings.Contains(r.SystemRules, rule); got != tt.want {
					t.Errorf("run rules present = %t, want %t", got, tt.want)
				}
				if got := strings.Contains(r.SystemRules, pages); got != tt.wantPages {
					t.Errorf("the rule about pages is present = %t, want %t", got, tt.wantPages)
				}
			})
		}
	}
}
