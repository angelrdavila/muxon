package subproc

import (
	"os"
	"testing"
	"time"
)

func TestLaunchHelper(t *testing.T) {
	switch os.Getenv("MUXON_LAUNCH_HELPER") {
	case "":
		t.Skip("helper process")
	case "fail":
		os.Exit(3)
	case "key":
		if os.Getenv("ZORP_API_KEY") != "" {
			os.Exit(4)
		}
	case "stay":
		time.Sleep(3 * time.Second)
	}
	os.Exit(0)
}

func TestLaunch(t *testing.T) {
	t.Setenv("ZORP_API_KEY", "zorp")
	self := []string{os.Args[0], "-test.run=^TestLaunchHelper$"}
	for _, tt := range []struct {
		mode string
		wait time.Duration
		want string
	}{
		{"end", time.Minute, ""},
		{"key", time.Minute, ""},
		{"fail", time.Minute, "exit status 3"},
		{"stay", 50 * time.Millisecond, ""},
	} {
		t.Run(tt.mode, func(t *testing.T) {
			t.Setenv("MUXON_LAUNCH_HELPER", tt.mode)
			started := time.Now()
			err := Launch(self, tt.wait)
			if (err == nil) != (tt.want == "") || err != nil && err.Error() != tt.want {
				t.Errorf("Launch() = %v, want %q", err, tt.want)
			}
			if tt.mode == "stay" && time.Since(started) > 2*time.Second {
				t.Error("Launch waited for a program that stays")
			}
		})
	}
	if err := Launch([]string{"zorp-that-is-not-installed"}, time.Minute); err == nil {
		t.Error("no error for a program that is not there")
	}
	if err := Launch(nil, time.Minute); err == nil {
		t.Error("no error without a program")
	}
}
