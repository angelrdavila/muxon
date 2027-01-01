package contextengine

import (
	"fmt"
	"strings"
	"testing"

	"github.com/angelrdavila/muxon/harness/internal/provider"
)

func shot(width, height int) []provider.Image {
	return []provider.Image{{Path: "a.png", Width: width, Height: height}}
}

func TestPicturesCountAsTokens(t *testing.T) {
	for _, test := range []struct{ width, height, want int }{{28, 28, 1}, {29, 28, 2}, {1, 1, 1}, {1500, 900, 54 * 33}, {0, 0, 0}} {
		est := NewEstimator()
		text := provider.Message{Role: "tool", Content: strings.Repeat("a", 350)}
		plain := est.EstimateMessages([]provider.Message{text})
		text.Images = shot(test.width, test.height)
		if got := est.EstimateMessages([]provider.Message{text}) - plain; got != test.want {
			t.Errorf("a picture of %d by %d counts %d tokens, want %d", test.width, test.height, got, test.want)
		}
	}
	est := NewEstimator()
	est.ObserveUsage(200, 100)
	if got := est.EstimateMessages([]provider.Message{{Images: shot(280, 280)}}); got != 200 {
		t.Errorf("with the correction it counts %d tokens, want 200", got)
	}
}

// looks is a conversation of n calls that each took a picture.
func looks(n int) []provider.Message {
	msgs := []provider.Message{{Role: "user", Content: "look"}}
	for i := range n {
		id := fmt.Sprint(i)
		msgs = append(msgs, provider.Message{Role: "assistant", ToolCalls: []provider.ToolCall{{ID: id, Name: "look"}}})
		msgs = AppendToolResult(msgs, id, "look", "picture "+id, shot(1400, 1400)...)
	}
	return msgs
}

func pictures(msgs []provider.Message) string {
	var left []string
	for _, msg := range msgs {
		if len(msg.Images) > 0 {
			left = append(left, msg.ToolCallID)
		}
	}
	return strings.Join(left, " ")
}

func TestCompactionDropsPictures(t *testing.T) {
	msgs := looks(4)
	if got := CompactHistory(msgs, 40000, 32768, nil); pictures(got) != "0 1 2 3" {
		t.Errorf("with room for all, the pictures %s are left", pictures(got))
	}
	got := CompactHistory(msgs, 12000, 32768, nil)
	if pictures(got) != "2 3" || !strings.Contains(got[2].Content, "picture 0\n[No picture here: it is an older one") {
		t.Errorf("without room, the pictures %s are left: %+v", pictures(got), got[2])
	}
	if pictures(msgs) != "0 1 2 3" {
		t.Error("the conversation itself changed")
	}
	if got := CompactHistory(msgs, 6000, 32768, nil); pictures(got) != "2 3" || strings.Contains(got[2].Content, "picture 0") {
		t.Errorf("with little room, the result stays: %+v", got[2])
	}

	msgs[8].Content = strings.Repeat("a", 7000)
	got = CompactToFit(msgs, 4600, nil)
	if pictures(got) != "3" || len(got[len(got)-1].Content) != 7000 {
		t.Errorf("to fit, the pictures %q are left and the last text has %d bytes", pictures(got), len(got[len(got)-1].Content))
	}
	got = CompactToFit(msgs, 1000, nil)
	if pictures(got) != "" || len(got[len(got)-1].Content) > 2100 {
		t.Errorf("to fit in less, the pictures %q are left and the last text has %d bytes", pictures(got), len(got[len(got)-1].Content))
	}
}

func TestCompactionKeepsPicturesOfTheUser(t *testing.T) {
	msgs := looks(6)
	msgs[0].Images = shot(1400, 1400)
	for i := range msgs {
		if msgs[i].Role == "assistant" {
			msgs[i].Content = strings.Repeat("a", 3500)
		}
	}
	got := CompactHistory(msgs, 12000, 32768, nil)
	if len(got) >= len(msgs) {
		t.Fatalf("nothing was folded: %d messages", len(got))
	}
	if first := got[1]; first.Content != "look" || len(first.Images) != 1 {
		t.Errorf("the picture of the user is gone: %+v", got[:2])
	}
	got = CompactHistory(msgs, 9000, 32768, nil)
	if first := got[1]; len(first.Images) != 0 || !strings.Contains(first.Content, "the conversation is too long for it") {
		t.Errorf("without room for it, the model is not told that the picture is gone: %+v", first)
	}
	if NewEstimator().EstimateMessages(got) > 9000 {
		t.Errorf("the conversation is still too long: %d", NewEstimator().EstimateMessages(got))
	}
}
