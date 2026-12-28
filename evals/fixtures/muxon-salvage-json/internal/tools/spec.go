package tools

import "encoding/json"

// Spec describes a tool to the model.
type Spec struct {
	Name        string
	Description string
	Parameters  json.RawMessage
}
