package provider

import "encoding/json"

// Origin names who can read what a reply carries for the next request: a model at an
// endpoint, through one API.
type Origin struct {
	API      string `json:"api"`
	Endpoint string `json:"endpoint"`
	Model    string `json:"model"`
}

type sealedReplay struct {
	Origin
	Data json.RawMessage `json:"data"`
}

// SealReplay returns data as a [Message] Replay that only its origin opens. Without data it
// returns nil.
func SealReplay(from Origin, data json.RawMessage) json.RawMessage {
	if len(data) == 0 {
		return nil
	}
	sealed, err := json.Marshal(sealedReplay{Origin: from, Data: data})
	if err != nil {
		return nil
	}
	return sealed
}

// OpenReplay returns what a Replay has for that origin. It is nil if the reply came from
// another model, endpoint or API, whose form of it means nothing here. The message then has
// to be sent from its other fields.
func OpenReplay(replay json.RawMessage, to Origin) json.RawMessage {
	var sealed sealedReplay
	if len(replay) == 0 || json.Unmarshal(replay, &sealed) != nil || sealed.Origin != to {
		return nil
	}
	return sealed.Data
}
