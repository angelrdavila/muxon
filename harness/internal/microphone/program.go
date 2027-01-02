package microphone

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/angelrdavila/muxon/harness/internal/subproc"
)

// endWait is how long a program may take to write the last samples and end.
const endWait = time.Second

// OwnCommand says how the user can name a program that records.
const OwnCommand = "name a program that records in ~/.muxon/config.toml: recorder under [dictation]"

var errRemote = errors.New("muxon runs on another computer over SSH and can't hear your microphone")

// writer passes on what a program writes.
type writer func([]byte)

func (w writer) Write(p []byte) (int, error) {
	w(p)
	return len(p), nil
}

// openProgram records with a program that writes samples to its output.
func openProgram(argv []string) (source, error) {
	if _, err := exec.LookPath(argv[0]); err != nil {
		return nil, fmt.Errorf("the program that records can't be used: %w", err)
	}
	return func(ctx context.Context, add func([]byte)) error {
		cmd := subproc.Command(ctx, argv[0], argv[1:]...)
		cmd.Cancel = func() error {
			if cmd.Process.Signal(os.Interrupt) == nil {
				return nil
			}
			return cmd.Process.Kill()
		}
		cmd.WaitDelay = endWait
		said := subproc.NewTail(1 << 10)
		cmd.Stdout, cmd.Stderr = writer(add), said
		err := cmd.Run()
		if ctx.Err() != nil {
			return nil
		}
		problem := strings.TrimSpace(subproc.PlainText(said.String()))
		switch {
		case problem != "":
			return fmt.Errorf("%s could not record: %s", argv[0], problem)
		case err != nil:
			return fmt.Errorf("%s could not record: %w", argv[0], err)
		}
		return fmt.Errorf("%s stopped recording on its own", argv[0])
	}, nil
}

// recorders are the programs that record on a system, the best one first. Each comes with a
// sound system or is a common tool, and writes samples as [source] has them.
func recorders(system string) [][]string {
	sox := []string{"rec", "-q", "--buffer", "1024", "-t", "raw", "-r", "16000", "-e", "signed", "-b", "16", "-L", "-c", "1", "-"}
	if system == "darwin" {
		return [][]string{sox, {
			"ffmpeg", "-nostdin", "-loglevel", "error", "-f", "avfoundation", "-i", ":default",
			"-ac", "1", "-ar", "16000", "-f", "s16le", "-flush_packets", "1", "-",
		}}
	}
	return [][]string{
		{"parec", "--raw", "--format=s16le", "--rate=16000", "--channels=1", "--latency-msec=50"},
		{"arecord", "-q", "-t", "raw", "-f", "S16_LE", "-r", "16000", "-c", "1"},
		sox,
	}
}

// openFirst records with the first program that is installed.
func openFirst(system string, getenv func(string) string) (source, error) {
	if remote(getenv) {
		return nil, errRemote
	}
	var names []string
	for _, argv := range recorders(system) {
		if _, err := exec.LookPath(argv[0]); err == nil {
			return openProgram(argv)
		}
		names = append(names, argv[0])
	}
	return nil, fmt.Errorf("to record, muxon needs one of these programs: %s (rec is part of SoX). Install one, or %s", strings.Join(names, ", "), OwnCommand)
}

func remote(getenv func(string) string) bool {
	return getenv("SSH_CONNECTION") != "" || getenv("SSH_TTY") != ""
}
