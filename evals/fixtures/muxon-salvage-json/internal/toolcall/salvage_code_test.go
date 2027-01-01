package toolcall

import (
	"encoding/json"
	"testing"

	"github.com/angelrdavila/muxon/harness/internal/tools"
)

func TestSalvageCodeWithBraces(t *testing.T) {
	spec := tools.Spec{
		Name:       "write",
		Parameters: json.RawMessage(`{"type":"object","properties":{"path":{"type":"string"},"content":{"type":"string"}},"required":["path","content"]}`),
	}
	res, err := SalvageText(`I'll start the file: {"path":"a.go","content":"func main() {"} and then continue.`, "write", spec)
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]string
	if err := json.Unmarshal(res.Call.Arguments, &got); err != nil {
		t.Fatal(err)
	}
	if got["path"] != "a.go" || got["content"] != "func main() {" {
		t.Fatalf("arguments = %v", got)
	}
}
