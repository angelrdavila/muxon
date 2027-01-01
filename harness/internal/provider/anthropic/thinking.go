package anthropic

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"slices"

	"github.com/angelrdavila/muxon/harness/internal/provider"
)

// carried is what a reply with thinking keeps for the next requests. The API ties each
// thinking block to everything before it, so a block only goes back in front of the same
// prompt. Elsewhere the reply is sent without its thinking.
type carried struct {
	// Prompt identifies the prompt that the reply answers.
	Prompt string `json:"prompt"`
	// Lead is the last text of that prompt. The context engine replaces it on every turn,
	// so it has to come back together with the thinking.
	Lead string `json:"lead,omitempty"`
	// Content has the blocks of the reply as they came.
	Content []json.RawMessage `json:"content"`
}

// carry returns what the next requests need of a reply, or nil if the model did not think.
func carry(prompt, lead string, content []json.RawMessage) json.RawMessage {
	if !slices.ContainsFunc(content, func(raw json.RawMessage) bool { return isThinking(blockType(raw)) }) {
		return nil
	}
	data, err := json.Marshal(carried{Prompt: prompt, Lead: lead, Content: content})
	if err != nil {
		return nil
	}
	return data
}

func isThinking(kind string) bool { return kind == "thinking" || kind == "redacted_thinking" }

func blockType(raw json.RawMessage) string {
	var head struct {
		Type string `json:"type"`
	}
	if json.Unmarshal(raw, &head) != nil {
		return ""
	}
	return head.Type
}

// digest identifies a prompt. Each block changes the digest of the ones before it.
type digest [sha256.Size]byte

func (d digest) add(role string, content any) digest {
	data, err := json.Marshal(content)
	if err != nil {
		return digest{}
	}
	return sha256.Sum256(slices.Concat(d[:], []byte(role+"\n"), data))
}

func (d digest) String() string { return hex.EncodeToString(d[:]) }

// lead is the text at the end of a request that the next one may not have any more.
func lead(msgs []provider.Message) string {
	if len(msgs) == 0 {
		return ""
	}
	last := msgs[len(msgs)-1]
	if last.Role != "user" || len(last.Images) > 0 {
		return ""
	}
	return last.Content
}

// addCarried adds a reply with its thinking. It reports false if the thinking belongs to
// another prompt.
func (e *encoder) addCarried(msg provider.Message) bool {
	data := provider.OpenReplay(msg.Replay, e.origin)
	var reply carried
	if len(data) == 0 || json.Unmarshal(data, &reply) != nil || e.refused[reply.Prompt] {
		return false
	}
	if e.prompt.String() != reply.Prompt {
		note := block{Type: "text", Text: reply.Lead}
		if reply.Lead == "" || e.prompt.add("user", note).String() != reply.Prompt {
			return false
		}
		e.addBlock("user", note)
	}
	for _, raw := range reply.Content {
		e.addBlock("assistant", block{Type: blockType(raw), raw: raw})
	}
	for _, call := range msg.ToolCalls {
		e.ids[call.ID] = call.ID
	}
	e.carried = append(e.carried, reply.Prompt)
	return true
}
