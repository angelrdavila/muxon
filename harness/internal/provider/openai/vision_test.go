package openai

import (
	"encoding/json"
	"testing"
)

func TestModelEntryVision(t *testing.T) {
	for body, want := range map[string]bool{
		`{"metadata":{"tags":["chat","vision"]}}`:                 true,
		`{"metadata":{"tags":["chat"]}}`:                          false,
		`{"capabilities":["completion","vision"]}`:                true,
		`{"capabilities":{"vision":true}}`:                        true,
		`{"capabilities":{"vision":false}}`:                       false,
		`{"capabilities":{"image_input":{"supported":true}}}`:     true,
		`{"modalities":{"input":["text/plain","image/png"]}}`:     true,
		`{"modalities":{"input":["text"],"output":["image"]}}`:    false,
		`{"architecture":{"input_modalities":["image","text"]}}`:  true,
		`{"input_modalities":["image"]}`:                          true,
		`{"supports_image_input":true}`:                           true,
		`{"zorp_sight":"excellent"}`:                              false,
		`{"capabilities":"vision","modalities":7}`:                false,
		`{"architecture":{"input_modalities":{"image":true}}}`:    false,
		`{"supports_image_input":"yes","input_modalities":[1,2]}`: false,
	} {
		var entry modelEntry
		if err := json.Unmarshal([]byte(body), &entry); err != nil {
			t.Errorf("%s: %v", body, err)
		}
		if got := entry.vision(); got != want {
			t.Errorf("%s: vision() = %t, want %t", body, got, want)
		}
	}
}
