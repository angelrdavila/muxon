package cron

import (
	"testing"
	"time"
)

func TestNext(t *testing.T) {
	from := time.Date(2026, 3, 4, 10, 17, 30, 0, time.UTC) // a Wednesday
	tests := []struct {
		spec, want string
	}{
		{"* * * * *", "2026-03-04 10:18"},
		{"5 11 * * *", "2026-03-04 11:05"},
		{"0 9 * * *", "2026-03-05 09:00"},
		{"*/15 * * * *", "2026-03-04 10:30"},
		{"0 8-18/5 * * *", "2026-03-04 13:00"},
		{"0 9 * * mon-fri", "2026-03-05 09:00"},
		{"0 9 * * 1,2", "2026-03-09 09:00"},
		{"30 6 1 * *", "2026-04-01 06:30"},
		{"@monthly", "2026-04-01 00:00"},
	}
	for _, tt := range tests {
		t.Run(tt.spec, func(t *testing.T) {
			s, err := Parse(tt.spec)
			if err != nil {
				t.Fatal(err)
			}
			if got := s.Next(from).Format("2006-01-02 15:04"); got != tt.want {
				t.Errorf("Next = %s, want %s", got, tt.want)
			}
		})
	}
}

func TestParseRejects(t *testing.T) {
	for _, spec := range []string{"", "* * * *", "60 * * * *", "x * * * *", "@often"} {
		if _, err := Parse(spec); err == nil {
			t.Errorf("Parse(%q) succeeded", spec)
		}
	}
}
