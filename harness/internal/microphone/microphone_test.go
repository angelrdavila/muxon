package microphone

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

const howVariable = "MUXON_FAKE_RECORDER"

// TestMain lets this program play one that records, so that no test uses the microphone.
func TestMain(m *testing.M) {
	switch os.Getenv(howVariable) {
	case "":
		os.Exit(m.Run())
	case "records":
		_, _ = os.Stdout.Write(tone(time.Second))
		time.Sleep(time.Minute)
	case "fails":
		fmt.Fprintln(os.Stderr, "the zorp is not plugged in")
		os.Exit(1)
	case "ends":
	}
}

// tone is sound of a length.
func tone(length time.Duration) []byte {
	var out []byte
	for i := range int(length.Seconds() * Rate) {
		out = binary.LittleEndian.AppendUint16(out, uint16(int16(i%200*50)))
	}
	return out
}

// plays is a source that gives samples and then waits for the end, or fails.
func plays(samples []byte, err error) source {
	return func(ctx context.Context, add func([]byte)) error {
		add(samples)
		if err == nil {
			<-ctx.Done()
		}
		return err
	}
}

func TestStop(t *testing.T) {
	broken := errors.New("the zorp broke")
	for name, tt := range map[string]struct {
		from source
		want error
	}{
		"speech":               {from: plays(tone(time.Second), nil)},
		"speech, then failure": {from: plays(tone(time.Second), broken)},
		"odd number of bytes":  {from: plays(append(tone(time.Second), 1), nil)},
		"failure":              {from: plays(nil, broken), want: broken},
		"short":                {from: plays(tone(50*time.Millisecond), nil), want: ErrShort},
		"muted":                {from: plays(make([]byte, Rate*sampleBytes), nil), want: ErrSilent},
	} {
		t.Run(name, func(t *testing.T) {
			ready := make(chan struct{})
			r := record(func(ctx context.Context, add func([]byte)) error {
				return tt.from(ctx, func(samples []byte) {
					add(samples)
					close(ready)
				})
			})
			<-ready
			got, err := r.Stop()
			if !errors.Is(err, tt.want) {
				t.Fatalf("Stop() = %v, want %v", err, tt.want)
			}
			if tt.want == nil && !bytes.Equal(got, wav(tone(time.Second))) {
				t.Errorf("Stop() has %d bytes of other sound", len(got))
			}
		})
	}
}

func TestWAV(t *testing.T) {
	got := wav([]byte{1, 2, 3, 4})
	want := "RIFF\x28\x00\x00\x00WAVEfmt \x10\x00\x00\x00\x01\x00\x01\x00\x80\x3e\x00\x00\x00\x7d\x00\x00\x02\x00\x10\x00data\x04\x00\x00\x00\x01\x02\x03\x04"
	if string(got) != want {
		t.Errorf("wav() = %q, want %q", got, want)
	}
}

func TestLongRecordingEnds(t *testing.T) {
	r := record(func(ctx context.Context, add func([]byte)) error {
		for ctx.Err() == nil {
			add(tone(time.Minute))
		}
		return nil
	})
	<-r.Done()
	if got, err := r.Stop(); err != nil || len(got) != maxBytes+44 {
		t.Errorf("Stop() = %d bytes, %v; want %d", len(got), err, maxBytes+44)
	}
}

func TestOwnProgram(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv(howVariable, "records")
	r, err := Start([]string{self})
	if err != nil {
		t.Fatal(err)
	}
	for end := time.Now().Add(20 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		r.mu.Lock()
		got := len(r.pcm)
		r.mu.Unlock()
		if got == Rate*sampleBytes {
			break
		}
		if time.Now().After(end) {
			t.Fatalf("only %d bytes came", got)
		}
	}
	if got, err := r.Stop(); err != nil || !bytes.Equal(got, wav(tone(time.Second))) {
		t.Errorf("Stop() = %d bytes, %v", len(got), err)
	}
	for how, want := range map[string]string{"fails": "the zorp is not plugged in", "ends": "stopped recording on its own"} {
		t.Setenv(howVariable, how)
		r, err := Start([]string{self})
		if err != nil {
			t.Fatal(err)
		}
		<-r.Done()
		if _, err := r.Stop(); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: Stop() = %v, want %q", how, err, want)
		}
	}
	if _, err := Start([]string{"zorp-that-is-not-installed"}); err == nil {
		t.Error("no error for a program that is not there")
	}
}

func TestOpenFirst(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	local := func(string) string { return "" }
	for system, want := range map[string]string{"linux": "parec, arecord, rec", "darwin": "rec, ffmpeg", "zorpos": "parec, arecord, rec"} {
		_, err := openFirst(system, local)
		if err == nil || !strings.Contains(err.Error(), want) || !strings.Contains(err.Error(), OwnCommand) {
			t.Errorf("%s: %v, want %q", system, err, want)
		}
	}
	overSSH := func(name string) string { return map[string]string{"SSH_TTY": "/dev/zorp"}[name] }
	if _, err := openFirst("linux", overSSH); !errors.Is(err, errRemote) {
		t.Errorf("over SSH: %v", err)
	}
}
