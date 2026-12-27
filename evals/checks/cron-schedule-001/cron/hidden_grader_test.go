package cron_test

import (
	"strings"
	"testing"
	"time"
	_ "time/tzdata"

	"example.com/scheduler/cron"
)

const hiddenLayout = "2006-01-02 15:04 -0700"

func TestHiddenNext(t *testing.T) {
	tests := []struct {
		name, spec, zone, from string
		want                   []string
	}{
		{"list with ranges", "0,20-22,50 6 * * *", "UTC", "2026-03-04 06:10 +0000",
			[]string{"2026-03-04 06:20 +0000", "2026-03-04 06:21 +0000", "2026-03-04 06:22 +0000", "2026-03-04 06:50 +0000", "2026-03-05 06:00 +0000"}},
		{"open step", "50/4 23 * * *", "UTC", "2026-12-31 23:53 +0000",
			[]string{"2026-12-31 23:54 +0000", "2026-12-31 23:58 +0000", "2027-01-01 23:50 +0000"}},
		{"names in any case", "0 0 * JAN,Jul Sun", "UTC", "2026-01-20 00:00 +0000",
			[]string{"2026-01-25 00:00 +0000", "2026-07-05 00:00 +0000"}},
		{"stepped names", "0 0 * * Mon-Fri/2", "UTC", "2026-03-02 00:00 +0000",
			[]string{"2026-03-04 00:00 +0000", "2026-03-06 00:00 +0000", "2026-03-09 00:00 +0000"}},
		{"seven is sunday", "0 0 * * 6-7", "UTC", "2026-03-06 12:00 +0000",
			[]string{"2026-03-07 00:00 +0000", "2026-03-08 00:00 +0000", "2026-03-14 00:00 +0000"}},
		{"open day of week step", "0 0 * * 5/2", "UTC", "2026-03-06 12:00 +0000",
			[]string{"2026-03-08 00:00 +0000", "2026-03-13 00:00 +0000"}},
		{"either day field", "0 0 13 * fri", "UTC", "2026-10-09 00:00 +0000",
			[]string{"2026-10-13 00:00 +0000", "2026-10-16 00:00 +0000"}},
		{"stepped star isn't restricted", "0 0 */2 * mon", "UTC", "2026-03-02 00:00 +0000",
			[]string{"2026-03-09 00:00 +0000", "2026-03-23 00:00 +0000"}},
		{"short months are skipped", "0 0 31 * *", "UTC", "2026-03-31 00:00 +0000",
			[]string{"2026-05-31 00:00 +0000", "2026-07-31 00:00 +0000"}},
		{"leap day", "0 0 29 2 *", "UTC", "2026-01-01 00:00 +0000",
			[]string{"2028-02-29 00:00 +0000", "2032-02-29 00:00 +0000"}},
		{"weekly macro", "@weekly", "UTC", "2026-03-04 00:00 +0000", []string{"2026-03-08 00:00 +0000"}},
		{"yearly macro", "@annually", "UTC", "2026-01-01 00:00 +0000", []string{"2027-01-01 00:00 +0000"}},
		{"gap is skipped", "30 2 * * *", "America/New_York", "2026-03-07 12:00 -0500",
			[]string{"2026-03-09 02:30 -0400"}},
		{"every half hour across the gap", "*/30 * * * *", "America/New_York", "2026-03-08 01:30 -0500",
			[]string{"2026-03-08 03:00 -0400"}},
		{"repeated hour runs once", "30 1 * * *", "America/New_York", "2026-10-31 12:00 -0400",
			[]string{"2026-11-01 01:30 -0400", "2026-11-02 01:30 -0500"}},
		{"from inside the repeated hour", "*/30 * * * *", "America/New_York", "2026-11-01 01:10 -0500",
			[]string{"2026-11-01 02:00 -0500"}},
		{"zone with a half hour offset", "0 * * * *", "Asia/Kolkata", "2026-03-04 10:17 +0530",
			[]string{"2026-03-04 11:00 +0530"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			loc, err := time.LoadLocation(tt.zone)
			if err != nil {
				t.Fatal(err)
			}
			s, err := cron.Parse(tt.spec)
			if err != nil {
				t.Fatal(err)
			}
			at, err := time.Parse(hiddenLayout, tt.from)
			if err != nil {
				t.Fatal(err)
			}
			at = at.In(loc)
			for _, want := range tt.want {
				at = s.Next(at)
				if got := at.Format(hiddenLayout); got != want {
					t.Fatalf("Next = %s, want %s", got, want)
				}
				if at.Location() != loc {
					t.Fatalf("location = %s, want %s", at.Location(), loc)
				}
			}
		})
	}
}

func TestHiddenNextEdges(t *testing.T) {
	s, err := cron.Parse("0 0 30 2 *")
	if err != nil {
		t.Fatal(err)
	}
	if got := s.Next(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)); !got.IsZero() {
		t.Errorf("Next for Feb 30 = %s, want the zero time", got)
	}
	s, err = cron.Parse("* * * * *")
	if err != nil {
		t.Fatal(err)
	}
	got := s.Next(time.Date(2026, 1, 1, 0, 0, 59, 999, time.UTC))
	if want := time.Date(2026, 1, 1, 0, 1, 0, 0, time.UTC); !got.Equal(want) {
		t.Errorf("Next = %s, want %s", got, want)
	}
}

func TestHiddenParseErrors(t *testing.T) {
	for spec, name := range map[string]string{
		"61 * * * *":      "minute",
		"*/0 * * * *":     "minute",
		"1,,2 * * * *":    "minute",
		"-5 * * * *":      "minute",
		"* 24 * * *":      "hour",
		"* 9-5 * * *":     "hour",
		"* 1-2-3 * * *":   "hour",
		"* * 0 * *":       "day of month",
		"* * 1/x * *":     "day of month",
		"* * * 13 *":      "month",
		"* * * mon *":     "month",
		"* * * * 8":       "day of week",
		"* * * * jan":     "day of week",
		"* * * * *-2":     "day of week",
		"* * * * * *":     "",
		"@reboot":         "",
		"@daily extra":    "",
		"0 0 * * mon tue": "",
	} {
		_, err := cron.Parse(spec)
		if err == nil {
			t.Errorf("Parse(%q) succeeded", spec)
			continue
		}
		if !strings.Contains(err.Error(), name) {
			t.Errorf("Parse(%q) = %q, want it to name %q", spec, err, name)
		}
	}
}
