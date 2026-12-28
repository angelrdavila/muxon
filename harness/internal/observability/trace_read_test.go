package observability

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestTraceReadersAcceptLongLines(t *testing.T) {
	path := filepath.Join(t.TempDir(), "trace.jsonl")
	w, err := NewWriter(path)
	if err != nil {
		t.Fatal(err)
	}
	call := ToolCallEvent("write", 1)
	call.Arguments = strings.Repeat("x", 200*1024)
	for _, ev := range []Event{call, ToolResultEvent("write", 1, true, "", 5), SessionEndEvent("done", "verified", UsageTotals{InputTokens: 7}, 1, 1, 0, 0, 0)} {
		if err := w.Append(ev); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	events, err := ReadTrace(path)
	if err != nil || len(events) != 3 || len(events[0].Arguments) != 200*1024 {
		t.Fatalf("ReadTrace returned %d events, err %v", len(events), err)
	}
	sum, _, err := ReadSessionCost(path)
	if err != nil || sum.InputTokens != 7 {
		t.Fatalf("ReadSessionCost = %+v, err %v", sum, err)
	}
}
