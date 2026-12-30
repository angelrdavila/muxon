package platform

import "testing"

func TestParseStat(t *testing.T) {
	const rest = " -1 4194304 1 2 3 4 5 6 7 8 20 0 1 0 987654 1 2 3"
	for stat, want := range map[string]process{
		"12 (zorp) S 3 4 5 6" + rest:        {pid: 12, parent: 3, session: 5, started: "987654", name: "zorp"},
		"12 (a) R 9 (b c) S 3 4 5 6" + rest: {pid: 12, parent: 3, session: 5, started: "987654", name: "a) R 9 (b c"},
		"12 (zorp) Z 3 4 5 6" + rest:        {},
		"12 (zorp":                          {},
		"":                                  {},
	} {
		got, ok := parseStat(12, stat)
		if ok != (want != process{}) || ok && got != want {
			t.Errorf("parseStat(%q) = %+v, %t, want %+v", stat, got, ok, want)
		}
	}
}
