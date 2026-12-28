package importer

import (
	"strings"
	"testing"
)

const header = "source,event_id,customer,invoice,kind,amount,at\n"

func TestReadCSV(t *testing.T) {
	events, err := ReadCSV(strings.NewReader(header + "stripe,1,c-1,INV-1,charge,12.5,2026-03-01T10:00:00+01:00\n"))
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 1 || events[0].Cents != 1250 || events[0].At.Hour() != 9 {
		t.Fatalf("events = %+v", events)
	}
}

func TestReadCSVNamesTheLine(t *testing.T) {
	for _, line := range []string{
		"stripe,1,c-1,INV-1,charge,1.234,2026-03-01T10:00:00Z",
		"stripe,1,c-1,INV-1,bonus,1.00,2026-03-01T10:00:00Z",
		"stripe,1,c-1,INV-1,charge,1.00,yesterday",
	} {
		_, err := ReadCSV(strings.NewReader(header + line + "\n"))
		if err == nil || !strings.Contains(err.Error(), "line 2") {
			t.Errorf("%s: error = %v", line, err)
		}
	}
}
