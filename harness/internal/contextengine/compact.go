package contextengine

import (
	"slices"
	"strings"

	"github.com/angelrdavila/muxon/harness/internal/provider"
)

const verifyFailureMarker = "verify failed"

// What a model reads in place of a tool result, or the end of one, that made room. It has to
// know that it can't rely on having read it.
const (
	takenOut  = "[Taken out to make room. If you still need it, get it again.]"
	repeated  = "[The same result as an earlier one.]"
	shortened = "\n...[The rest was taken out to make room. If you still need it, get it again.]"
)

// OldPicture is why a model no longer gets a picture that it had before.
const OldPicture = "it is an older one, which is not shown any more"

// CompactHistory elides tool results outside the recent tail once history
// passes half of budgetTokens, and folds that older span when the remainder
// is still over the budget. The recent tail, the present goal, verify failures and messages
// with a picture of the user stay verbatim. Pictures of tools outside the tail are dropped,
// and all others, the oldest first, when nothing else makes the conversation short enough.
func CompactHistory(msgs []provider.Message, budgetTokens, contextWindow int, est *Estimator) []provider.Message {
	if budgetTokens <= 0 || len(msgs) == 0 {
		return msgs
	}
	if est == nil {
		est = NewEstimator()
	}
	if est.EstimateMessages(msgs) <= budgetTokens/2 {
		return msgs
	}
	tail := recentTailStart(msgs, recentToolRounds(contextWindow))
	out := append([]provider.Message(nil), msgs...)
	seen := make(map[string]int)
	for i := 0; i < tail && i < len(out); i++ {
		if out[i].Role != "tool" || isVerifyFailure(out[i]) {
			continue
		}
		key := out[i].Name + "|" + out[i].Content
		seen[key]++
		body := out[i].Content
		if seen[key] > 1 && len(body) > len(takenOut) {
			body = repeated
		} else if len(body) > 2000+len(shortened) {
			body = strings.ToValidUTF8(body[:2000], "") + shortened
		}
		out[i].Content = body
		out[i] = WithoutPictures(out[i], OldPicture)
	}
	if est.EstimateMessages(out) > budgetTokens/2 {
		for i := 0; i < tail && i < len(out); i++ {
			if out[i].Role != "tool" || isVerifyFailure(out[i]) {
				continue
			}
			if len(out[i].Content) > len(takenOut) {
				out[i].Content = takenOut
			}
		}
	}
	if est.EstimateMessages(out) > budgetTokens {
		out = foldOlder(out, tail)
		dropPictures(out, budgetTokens, est)
	}
	return out
}

// dropPictures takes the oldest pictures out of msgs until they are at most limit tokens.
func dropPictures(msgs []provider.Message, limit int, est *Estimator) {
	for i := range msgs {
		if est.EstimateMessages(msgs) <= limit {
			return
		}
		msgs[i] = WithoutPictures(msgs[i], "the conversation is too long for it")
	}
}

// CompactToFit shortens msgs until they are at most limit tokens, after a server
// refused them as too long. Unlike [CompactHistory] it also drops recent pictures and
// then cuts recent tool results, oldest first. It returns the shortest it can when
// nothing more helps.
func CompactToFit(msgs []provider.Message, limit int, est *Estimator) []provider.Message {
	if est == nil {
		est = NewEstimator()
	}
	limit = max(limit, 1)
	out := append([]provider.Message(nil), CompactHistory(msgs, limit, limit, est)...)
	dropPictures(out, limit, est)
	for _, keep := range []int{2000, 200} {
		for i := range out {
			if est.EstimateMessages(out) <= limit {
				return out
			}
			if out[i].Role == "tool" && len(out[i].Content) > keep+len(shortened) {
				out[i].Content = strings.ToValidUTF8(out[i].Content[:keep], "") + shortened
			}
		}
	}
	return out
}

func recentToolRounds(contextWindow int) int {
	if contextWindow <= 0 {
		contextWindow = 32768
	}
	switch {
	case contextWindow <= 32768:
		return 2
	case contextWindow <= 65536:
		return 4
	default:
		return 8
	}
}

func toolRoundStarts(msgs []provider.Message) []int {
	var starts []int
	openedByAssistant := false
	for i, m := range msgs {
		if len(m.ToolCalls) > 0 {
			starts = append(starts, i)
			openedByAssistant = true
			continue
		}
		if m.Role == "tool" {
			if !openedByAssistant {
				starts = append(starts, i)
			}
			continue
		}
		openedByAssistant = false
	}
	return starts
}

func recentTailStart(msgs []provider.Message, rounds int) int {
	if rounds < 1 {
		rounds = 1
	}
	starts := toolRoundStarts(msgs)
	if len(starts) <= rounds {
		return 0
	}
	return starts[len(starts)-rounds]
}

func isVerifyFailure(m provider.Message) bool {
	return strings.Contains(m.Content, verifyFailureMarker)
}

// foldOlder folds the messages before tail. What came before the present goal and what was
// done for it are folded apart, with the goal between them, so that the model can tell which
// is which.
func foldOlder(msgs []provider.Message, tail int) []provider.Message {
	if tail <= 0 {
		return msgs
	}
	var out []provider.Message
	older := msgs[:tail]
	if at := slices.IndexFunc(older, isGoal); at >= 0 {
		out = append(fold("Earlier in this session:", older[:at]), older[at])
		out = append(out, fold("Done so far for this request:", older[at+1:])...)
	} else {
		out = fold("Earlier in this session:", older)
	}
	return append(out, msgs[tail:]...)
}

// fold turns msgs into one message with a line for each, after title, and those that stay
// verbatim.
func fold(title string, msgs []provider.Message) []provider.Message {
	var b strings.Builder
	b.WriteString(title)
	wrote := false
	var kept []provider.Message
	for _, m := range msgs {
		if isVerifyFailure(m) || m.Role == "user" && len(m.Images) > 0 {
			kept = append(kept, m)
			continue
		}
		for _, line := range foldLines(m) {
			b.WriteString("\n- ")
			b.WriteString(line)
			wrote = true
		}
	}
	if !wrote {
		return kept
	}
	return append([]provider.Message{{Role: "user", Content: b.String()}}, kept...)
}

func foldLines(m provider.Message) []string {
	var lines []string
	if m.Role == "user" || m.Role == "assistant" {
		if text := firstLine(m.Content); text != "" {
			lines = append(lines, m.Role+": "+text)
		}
	}
	if m.Role == "tool" && m.Name != "" {
		lines = append(lines, "tool "+m.Name)
	}
	for _, call := range m.ToolCalls {
		if call.Name != "" {
			lines = append(lines, "tool "+call.Name)
		}
	}
	return lines
}

func firstLine(text string) string {
	text = strings.TrimSpace(text)
	if text == "" {
		return ""
	}
	if i := strings.IndexByte(text, '\n'); i >= 0 {
		text = text[:i]
	}
	if len(text) > 160 {
		text = text[:160]
	}
	return text
}
