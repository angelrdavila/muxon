package director

import (
	"strings"
	"testing"

	"github.com/angelrdavila/muxon/harness/internal/provider"
)

func TestLiveReply(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		pieces []string
		want   string
	}{
		{"text", []string{" \n", "Hello", " there"}, "Hello| there|reset"},
		{"a call as text", []string{"\n", "{", `"tool": "read"}`}, ""},
		{"a second try", []string{"[1", "reset", "Fine"}, "reset|Fine|reset"},
		{"nothing", nil, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got []string
			pass, end := liveReply(func(d provider.Delta) {
				if d.Reset {
					d.Text = "reset"
				}
				got = append(got, d.Text)
			})
			for _, piece := range tt.pieces {
				if piece == "reset" {
					pass(provider.Delta{Reset: true})
					continue
				}
				pass(provider.Delta{Text: piece})
			}
			end()
			if joined := strings.Join(got, "|"); joined != tt.want {
				t.Errorf("pieces = %q, want %q", joined, tt.want)
			}
		})
	}
}

func TestLiveReplyWithoutListener(t *testing.T) {
	t.Parallel()
	pass, end := liveReply(nil)
	if end(); pass != nil {
		t.Error("a call nobody watches asks for pieces")
	}
}
