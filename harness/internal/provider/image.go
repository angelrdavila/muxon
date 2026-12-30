package provider

import (
	"encoding/base64"
	"slices"
)

// Image is a picture that goes with a message.
type Image struct {
	// Path names the file from the folder of the project, with slashes.
	Path string `json:"path"`
	// Name is what the user calls it. Only a picture of the user has one.
	Name string `json:"name,omitempty"`
	// MediaType is a type such as "image/png".
	MediaType string `json:"media_type"`
	// Width and Height are in pixels.
	Width  int `json:"width"`
	Height int `json:"height"`
	// Data is the content of the file. Only the messages of a [Request] have it, so that
	// no conversation holds or stores pictures. A picture without it is not sent.
	Data []byte `json:"-"`
}

// Base64 returns the content as text.
func (i Image) Base64() string { return base64.StdEncoding.EncodeToString(i.Data) }

// DataURL returns the content as an address that holds it.
func (i Image) DataURL() string { return "data:" + i.MediaType + ";base64," + i.Base64() }

// Sendable returns the pictures of a message that have content.
func (m Message) Sendable() []Image {
	return slices.DeleteFunc(slices.Clone(m.Images), func(i Image) bool { return len(i.Data) == 0 })
}

// ImagesAfterResults returns msgs for a protocol whose tool results hold only text. The
// pictures of a batch of results follow in user messages after the last one, because
// nothing may come between the results.
func ImagesAfterResults(msgs []Message) []Message {
	if !slices.ContainsFunc(msgs, func(m Message) bool { return m.Role == "tool" && len(m.Sendable()) > 0 }) {
		return msgs
	}
	var out, after []Message
	for _, msg := range msgs {
		if msg.Role != "tool" {
			out, after = append(out, after...), nil
		}
		if images := msg.Sendable(); msg.Role == "tool" && len(images) > 0 {
			after = append(after, Message{
				Role: "user", Images: images,
				Content: "The picture for the result of " + msg.Name + " above. It is part of that tool result, not a message from the user.",
			})
			msg.Images = nil
		}
		out = append(out, msg)
	}
	return append(out, after...)
}
